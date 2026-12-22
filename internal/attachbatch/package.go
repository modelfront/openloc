package attachbatch

import (
	"archive/zip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/limiter"
	"openloc/internal/tempfile"
	"openloc/internal/worker"
)

// errPackageGone fails the files of a package whose zip cannot be read.
const errPackageGone = "The MadCap Flare project's zip could not be read."

// errRunSpoolBusy is every import run spool slot of the pod taken. The run
// waits: asynq retries it without counting an attempt (worker.ErrWaiting).
var errRunSpoolBusy = fmt.Errorf("every MadCap Flare import slot of the pod is taken: %w", worker.ErrWaiting)

// ErrPackageUnreadable is a package whose stored zip is gone, larger than its
// recorded size, or not a zip.
var ErrPackageUnreadable = errors.New("flare package zip unreadable")

// runSpools holds one slot per import run's Flare package zip on the pod's
// temporary disk, for the whole run. Each takes up to the package's size
// (500 MB at most), so two at once use at most 1 GB, next to the upload
// spools, the downloads' (flarepkg) and the download archives (pipeline's
// download slots). One tenant holds one.
var runSpools = limiter.New(2, 1, 5*time.Second, errRunSpoolBusy)

// PackageZip is a Flare package's zip on the pod's temporary disk, so a
// project of hundreds of files is downloaded once. It holds a spool slot
// until Close.
type PackageZip struct {
	*zip.Reader
	spool   *os.File
	release func()
}

// Close removes the spool and frees its slot.
func (z *PackageZip) Close() {
	z.spool.Close()
	z.release()
}

// OpenPackageZip downloads the package's zip into a spool, holding a slot of
// slots: the limiter's busy error when none frees in time. A zip that is
// gone, too large or not a zip wraps ErrPackageUnreadable, and any other
// error is the storage's or the disk's.
func OpenPackageZip(ctx context.Context, storage file.BlobStore, slots *limiter.Limiter, pkg db.FlarePackage) (*PackageZip, error) {
	release, err := slots.Acquire(ctx, pkg.TenantID, 1)
	if err != nil {
		return nil, err
	}
	ok := false
	defer func() {
		if !ok {
			release()
		}
	}()
	body, err := storage.Download(ctx, pkg.StoragePath)
	if errors.Is(err, file.ErrBlobNotFound) {
		return nil, fmt.Errorf("%w: %w", ErrPackageUnreadable, err)
	}
	if err != nil {
		return nil, fmt.Errorf("download flare package: %w", err)
	}
	defer body.Close()
	spool, size, err := tempfile.Spool(body, "openloc-flare-*.zip", pkg.SizeBytes)
	if errors.Is(err, tempfile.ErrSpoolTooLarge) {
		return nil, fmt.Errorf("%w: %w", ErrPackageUnreadable, err)
	}
	if err != nil {
		return nil, fmt.Errorf("spool flare package: %w", err)
	}
	zr, err := zip.NewReader(spool, size)
	if err != nil {
		spool.Close()
		return nil, fmt.Errorf("%w: %w", ErrPackageUnreadable, err)
	}
	ok = true
	return &PackageZip{Reader: zr, spool: spool, release: release}, nil
}

// packageZip is the zip of a batch's Flare package for one run, with its
// entries by name.
type packageZip struct {
	*PackageZip
	entries map[string]*zip.File
}

// openPackage opens the zip of the batch's package. ok is false when the
// package or its zip is gone or is not a zip; a storage error or a busy pod
// is returned so the run is retried (a busy pod without using an attempt).
func (s *Service) openPackage(ctx context.Context, b db.AttachBatch) (*packageZip, bool, error) {
	pkg, err := s.q.GetFlarePackageByID(ctx, db.GetFlarePackageByIDParams{ID: *b.FlarePackageID, TenantID: b.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get flare package: %w", err)
	}
	z, err := OpenPackageZip(ctx, s.storage, runSpools, pkg)
	if errors.Is(err, ErrPackageUnreadable) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	out := &packageZip{PackageZip: z, entries: make(map[string]*zip.File, len(z.File))}
	for _, f := range z.File {
		out.entries[f.Name] = f
	}
	return out, true, nil
}

// sweepDiscardedPackages removes the zips of Flare packages a newer upload
// replaced or that were never imported, then their rows. A package that
// cannot be removed is skipped and claimed again by the next sweep, so one
// bad key never holds up the others; the errors are returned together.
func (s *Service) sweepDiscardedPackages(ctx context.Context) error {
	pkgs, err := s.q.ClaimDiscardedFlarePackages(ctx)
	if err != nil {
		return fmt.Errorf("claim discarded flare packages: %w", err)
	}
	var errs []error
	for _, p := range pkgs {
		if err := s.storage.DeleteKeys(ctx, []string{p.StoragePath}); err != nil {
			errs = append(errs, fmt.Errorf("flare package %d: delete zip: %w", p.ID, err))
			continue
		}
		if err := s.q.DeleteFlarePackage(ctx, db.DeleteFlarePackageParams{ID: p.ID, TenantID: p.TenantID}); err != nil {
			errs = append(errs, fmt.Errorf("flare package %d: delete row: %w", p.ID, err))
		}
	}
	return errors.Join(errs...)
}

// readPackageFile reads a batch file of the package from its zip. ok is false
// when the entry is gone or passes the file upload limit.
func (s *Service) readPackageFile(ctx context.Context, z *packageZip, f db.AttachBatchFile) ([]byte, bool, error) {
	pf, err := s.q.GetFlarePackageFile(ctx, db.GetFlarePackageFileParams{ID: *f.PackageFileID, TenantID: f.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, fmt.Errorf("get flare package file: %w", err)
	}
	entry := z.entries[pf.Path]
	if entry == nil {
		return nil, false, nil
	}
	rc, err := entry.Open()
	if err != nil {
		return nil, false, nil
	}
	defer rc.Close()
	content, err := io.ReadAll(io.LimitReader(rc, file.MaxUploadSize+1))
	if err != nil || len(content) > file.MaxUploadSize {
		return nil, false, nil
	}
	return content, true, nil
}
