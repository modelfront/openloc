package translationmemory

import (
	"context"
	"errors"
	"log/slog"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/limiter"
	"openloc/internal/logging"
)

// maxRunningImports is how many background TM imports, of every format
// together, a server process runs at once, and maxTenantImports how many of
// them one tenant holds. An unpacked 50 MB workbook or a parsed XLIFF can take
// many times its size in memory. The others wait as `pending`.
const (
	maxRunningImports = 2
	maxTenantImports  = 1
)

// importMaxWait is how long an import waits to start before it fails. A
// tenant's own large imports can run for hours before it.
const importMaxWait = 24 * time.Hour

// importRefreshEvery is how often a waiting import marks its row and its
// spool file as in use, well inside importStaleAfter. A variable so a test can
// shorten it.
var importRefreshEvery = 5 * time.Minute

// errImportsBusy is an import that found no room to start in importMaxWait.
var errImportsBusy = errors.New("no room for a TM import in time")

// errImportNotWaiting is an import that must not start: while it waited, its
// TM was deleted, or its row was marked failed or removed.
var errImportNotWaiting = errors.New("the import no longer waits to start")

// importTMDeletedMessage is what the import list says of an import whose TM
// was deleted before it started.
const importTMDeletedMessage = "The translation memory was deleted before this import started. Nothing was imported."

// importsBusyMessage is what the import list shows for errImportsBusy.
const importsBusyMessage = "The server was busy with other imports for too long, so this one did not start. Nothing was imported; upload the file again."

var importSlots = limiter.New(maxRunningImports, maxTenantImports, importMaxWait, errImportsBusy)

// waitForImportSlot takes a slot for the import, marks it processing and
// returns the slot's release. While it waits, the import's row and its spool
// file at path stay out of both stale sweeps. errImportsBusy means it waited
// importMaxWait, errImportNotWaiting that the import must not start.
func (s *Service) waitForImportSlot(ctx context.Context, imp db.TmImport, path string, attrs []slog.Attr) (release func(), err error) {
	waitCtx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	stopRefresh := s.refreshWaitingImport(ctx, imp, path, attrs, func() { cancel(errImportNotWaiting) })
	defer stopRefresh()
	release, err = importSlots.Acquire(waitCtx, imp.TenantID, 1)
	if err != nil {
		if cause := context.Cause(waitCtx); cause != nil {
			return nil, cause
		}
		return nil, err
	}
	n, err := s.queries.StartTMImport(ctx, db.StartTMImportParams{ID: imp.ID, TenantID: imp.TenantID})
	if err != nil {
		logging.Error(ctx, err, "TM import status update failed", "tm-import-status-failed", attrs...)
	} else if n == 0 {
		release()
		return nil, errImportNotWaiting
	}
	return release, nil
}

// refreshWaitingImport marks the import's row and spool file as in use every
// importRefreshEvery until stop, which returns once the last refresh ended. It
// calls gone and ends when the import must not start any more.
func (s *Service) refreshWaitingImport(ctx context.Context, imp db.TmImport, path string, attrs []slog.Attr, gone func()) (stop func()) {
	quit, done := make(chan struct{}), make(chan struct{})
	tick := time.NewTicker(importRefreshEvery)
	go func() {
		defer close(done)
		defer tick.Stop()
		for {
			select {
			case <-quit:
				return
			case <-tick.C:
			}
			n, err := s.queries.TouchPendingTMImport(ctx, db.TouchPendingTMImportParams{ID: imp.ID, TenantID: imp.TenantID})
			if err != nil {
				logging.Warn(ctx, err, "waiting TM import not refreshed", "tm-import-refresh-failed", attrs...)
			} else if n == 0 {
				gone()
				return
			}
			touchSpool(path, attrs)
		}
	}()
	return func() {
		close(quit)
		<-done
	}
}

// failNotStarted fails the row of an import that must not start, when it still
// says pending: the TM was deleted before the row was written.
func (s *Service) failNotStarted(ctx context.Context, imp db.TmImport, attrs []slog.Attr) {
	msg := importTMDeletedMessage
	if _, err := s.queries.FailPendingTMImport(ctx, db.FailPendingTMImportParams{ID: imp.ID, TenantID: imp.TenantID, ErrorMessage: &msg}); err != nil {
		logging.Error(ctx, err, "TM import could not be marked failed", "tm-import-mark-failed-failed", attrs...)
	}
}
