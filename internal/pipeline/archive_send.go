package pipeline

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strconv"
	"time"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/tempfile"
)

// NewArchiveError is a failure of an archive's build that the user sees, with
// its HTTP status; SendArchive answers with it as it is.
func NewArchiveError(status int, message string) error {
	return &downloadError{status: status, message: message}
}

// SendArchive sends the zip that build writes, as name. It holds one of the
// tenant's download slots, builds the whole archive into a spool on disk
// before the response starts (a failure is a clean JSON error, never a
// cut-off zip under a 200), calls built, then sends it within the send
// deadline. A build error from NewArchiveError or a httputil.ClientError is
// answered as it is; any other is logged and answered 500.
func SendArchive(w http.ResponseWriter, r *http.Request, projectID int64, name string, build func(ctx context.Context, out io.Writer) error, built func()) {
	release, err := downloadSlots.Acquire(r.Context(), auth.TenantIDFromContext(r.Context()), 1)
	if err != nil {
		writeDownloadError(w, err)
		return
	}
	defer release()

	spool, size, err := spoolWith(r.Context(), build)
	if err != nil {
		var de *downloadError
		if msg, ok := httputil.AsClientError(err); ok {
			httputil.BadRequest(w, msg)
			return
		}
		if !errors.As(err, &de) {
			logging.Error(r.Context(), err, "download archive build failed", "download-zip-failed", logging.ProjectID(projectID))
		}
		writeDownloadError(w, err)
		return
	}
	defer spool.Close()

	if built != nil {
		built()
	}
	w.Header().Set("Content-Type", "application/zip")
	w.Header().Set("Content-Length", strconv.FormatInt(size, 10))
	httputil.SetAttachmentFilename(w, name)
	// A writer that cannot take a deadline (a test recorder) sends without one.
	// net/http clears the deadline once the response ends, so on a kept-alive
	// connection it does not reach the next response.
	if err := http.NewResponseController(w).SetWriteDeadline(time.Now().Add(sendDeadlineFor(size))); err != nil && !errors.Is(err, http.ErrNotSupported) {
		logging.Warn(r.Context(), err, "download send deadline not set", "download-deadline-failed", logging.ProjectID(projectID))
	}
	if _, err := io.Copy(w, spool); err != nil {
		logging.Warn(r.Context(), err, "download archive send failed", "download-send-failed", logging.ProjectID(projectID))
	}
}

// spoolWith runs build into an unlinked temporary file
// (tempfile.UnlinkedTemp) and returns it rewound, with its size.
func spoolWith(ctx context.Context, build func(ctx context.Context, out io.Writer) error) (*os.File, int64, error) {
	spool, err := tempfile.UnlinkedTemp("openloc-download-*.zip")
	if err != nil {
		return nil, 0, err
	}
	ok := false
	defer func() {
		if !ok {
			spool.Close()
		}
	}()
	if err := build(ctx, spool); err != nil {
		return nil, 0, err
	}
	size, err := spool.Seek(0, io.SeekCurrent)
	if err != nil {
		return nil, 0, fmt.Errorf("measure spool: %w", err)
	}
	if _, err := spool.Seek(0, io.SeekStart); err != nil {
		return nil, 0, fmt.Errorf("rewind spool: %w", err)
	}
	ok = true
	return spool, size, nil
}

// MaxArchiveBytes caps what one archive may hold, uncompressed; the spool on
// disk is bounded by it.
func MaxArchiveBytes() int64 { return maxDownloadBytes }
