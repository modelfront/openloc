package translationmemory

import (
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"net/http"
	"os"
	"time"

	"openloc/internal/limiter"
	"openloc/internal/logging"
	"openloc/internal/tempfile"
)

// importSpoolBytes is how much disk the uploads of arriving, waiting and
// running imports take in a server process, and importSpoolShare how much of it
// one tenant holds; a tenant that holds nothing may still import one larger
// file. Downloads and MadCap Flare packages share the process's temporary disk
// and their limits together can already fill it, so do not raise
// importSpoolBytes without raising that disk.
const (
	importSpoolBytes = 1536 << 20
	importSpoolShare = 1 << 30
)

// maxFileRoom is the most room one file takes, however large it is. The rest
// stays for the smaller files of other tenants, which go in beside it. A
// variable so a test can lower it.
var maxFileRoom int64 = importSpoolBytes - 256<<20

// maxUnfinishedImports is how many imports of one tenant a server process
// keeps at once, arriving, waiting and running ones together. Each costs a
// goroutine and a regular database write however small its file is.
const maxUnfinishedImports = 20

// An upload of unknown length takes room in steps of importRoomStep as it
// arrives, up to maxUnsizedUpload. Variables so a test can lower them.
var (
	importRoomStep   int64 = 64 << 20
	maxUnsizedUpload int64 = importSpoolShare
)

// spoolFullError is ErrImportSpoolFull. It carries its HTTP status and code,
// so a handler's error writer answers 503 with the message.
type spoolFullError struct{}

func (spoolFullError) Error() string {
	return "The server is busy with other imports. Try again later."
}
func (spoolFullError) StatusCode() int   { return http.StatusServiceUnavailable }
func (spoolFullError) ErrorCode() string { return "imports_busy" }

// ErrImportSpoolFull is an upload refused because the files of other imports
// take the room it needs, or its tenant has maxUnfinishedImports already. The
// same upload can work later.
var ErrImportSpoolFull error = spoolFullError{}

// importSpoolRoom hands out the bytes of the spool.
var importSpoolRoom = limiter.New(importSpoolBytes, importSpoolShare, 5*time.Second, ErrImportSpoolFull)

// unfinishedImports holds one place per unfinished import. Only a tenant's
// share is limited, and an upload past it does not wait.
var unfinishedImports = limiter.New(math.MaxInt32, maxUnfinishedImports, 0, ErrImportSpoolFull)

// importSpool is an upload on disk, with its place among the tenant's imports
// and the room it takes.
type importSpool struct {
	tenantID int64
	path     string // "" until the file exists
	room     int64
	releases []func()
}

// spoolUpload copies the upload r to a file in the spool directory. The place
// and the room come first: size is the upload's announced length, or at most 0
// when it is unknown. ErrImportSpoolFull means there is none; an error reading
// r wraps tempfile.ErrSourceRead.
func spoolUpload(ctx context.Context, tenantID int64, r io.Reader, size int64) (_ *importSpool, err error) {
	u := &importSpool{tenantID: tenantID}
	defer func() {
		if err != nil {
			u.remove(ctx)
		}
	}()
	release, err := unfinishedImports.Acquire(ctx, tenantID, 1)
	if err != nil {
		return nil, err
	}
	u.releases = append(u.releases, release)
	if size > 0 {
		if err := u.takeRoom(ctx, size); err != nil {
			return nil, err
		}
	}

	sweepImportSpool(ctx)
	dir := importSpoolDir()
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("create spool dir: %w", err)
	}
	file, err := os.CreateTemp(dir, "upload-*")
	if err != nil {
		return nil, fmt.Errorf("create spool file: %w", err)
	}
	u.path = file.Name()
	_, copyErr := io.Copy(&roomWriter{ctx: ctx, upload: u, file: file}, tempfile.SourceReader(r))
	if err := errors.Join(copyErr, file.Close()); err != nil {
		return nil, fmt.Errorf("spool import upload: %w", err)
	}
	return u, nil
}

func (u *importSpool) takeRoom(ctx context.Context, n int64) error {
	release, err := importSpoolRoom.Acquire(ctx, u.tenantID, min(n, maxFileRoom))
	if err != nil {
		return err
	}
	u.releases = append(u.releases, release)
	u.room += n
	return nil
}

// remove deletes the file and gives its room and its place back. It may be
// called more than once.
func (u *importSpool) remove(ctx context.Context) {
	if u.path != "" {
		if err := os.Remove(u.path); err != nil && !errors.Is(err, os.ErrNotExist) {
			logging.Warn(ctx, err, "TMX spool file not removed", "tm-import-spool-remove-failed")
		}
	}
	for _, release := range u.releases {
		release()
	}
}

// roomWriter writes an upload to its file, and takes more room before a write
// that passes the room it has.
type roomWriter struct {
	ctx     context.Context
	upload  *importSpool
	file    *os.File
	written int64
}

func (w *roomWriter) Write(p []byte) (int, error) {
	for w.written+int64(len(p)) > w.upload.room {
		if w.upload.room+importRoomStep > maxUnsizedUpload {
			return 0, invalid("An upload without a Content-Length can be up to %d MB. Send the file with its length.", maxUnsizedUpload>>20)
		}
		if err := w.upload.takeRoom(w.ctx, importRoomStep); err != nil {
			return 0, err
		}
	}
	n, err := w.file.Write(p)
	w.written += int64(n)
	return n, err
}
