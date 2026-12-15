package translationmemory

import (
	"context"
	"fmt"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// pendingBatch is how many pending entries one delete removes. Completion
// deletes one batch at once; the pending sweep removes the rest in batches,
// so no request and no statement grows with the project.
const pendingBatch = 5000

// DropPendingEntries deletes the project's pending entries from the tenant's
// TMs once the project completes: one batch now, the rest by the pending
// sweep. Best-effort, like the rest of what follows a status change: the
// status change itself stands, the sweep retries, and an entry left behind is
// still leveraged only inside its own project.
func DropPendingEntries(ctx context.Context, q db.Querier, tenantID, projectID int64) {
	n, err := q.DeleteProjectPendingTMBatch(ctx, db.DeleteProjectPendingTMBatchParams{TenantID: tenantID, ProjectID: projectID, Lim: pendingBatch})
	if err != nil {
		logging.Error(ctx, err, "pending TM entries not deleted at project completion", "tm-pending-cleanup-failed",
			logging.ProjectID(projectID))
		return
	}
	if n > 0 {
		logging.Info(ctx, "pending TM entries deleted at project completion", "tm-pending-cleaned",
			logging.ProjectID(projectID), logging.Count(int(n)))
	}
}

// TaskPendingSweep is the asynq task type of the sweep of completed projects'
// pending entries, scheduled by the server and handled by PendingSweeper.
const TaskPendingSweep = "scheduler:tm-pending-sweep"

// NewPendingSweepTask returns the task the scheduler enqueues. No payload.
func NewPendingSweepTask() *asynq.Task { return asynq.NewTask(TaskPendingSweep, nil) }

// PendingSweeper deletes the pending entries that completed projects still
// hold, in batches, until none is left.
type PendingSweeper struct{ q db.Querier }

// NewPendingSweeper returns a PendingSweeper over the given queries.
func NewPendingSweeper(q db.Querier) *PendingSweeper { return &PendingSweeper{q: q} }

// RegisterHandlers wires the sweep onto the shared asynq mux.
func (s *PendingSweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskPendingSweep, s.HandleSweep)
}

// HandleSweep is the asynq handler. A failure is returned so asynq retries;
// the batches deleted before it stay deleted.
func (s *PendingSweeper) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	var total int64
	for {
		n, err := s.q.DeleteCompletedProjectPendingTMBatch(ctx, pendingBatch)
		total += n
		if err != nil {
			logging.Warn(ctx, err, "pending TM sweep failed", "tm-pending-sweep-failed", logging.TaskType(TaskPendingSweep), logging.Count(int(total)))
			return fmt.Errorf("delete completed projects' pending TM entries: %w", err)
		}
		if n < pendingBatch {
			break
		}
	}
	if total > 0 {
		logging.Info(ctx, "pending TM entries of completed projects deleted", "tm-pending-swept",
			logging.TaskType(TaskPendingSweep), logging.Count(int(total)))
	}
	return nil
}

// ConfirmedOnly is the status filter for what a TM holds for everyone: its
// size and its TMX export.
var ConfirmedOnly = db.NullTmEntryStatus{TmEntryStatus: db.TmEntryStatusConfirmed, Valid: true}

// ParseExportStatus reads a TMX export's status choice. The default is the
// confirmed entries, what the memory holds for everyone; `all` adds the
// pending ones and `pending` exports those alone.
func ParseExportStatus(s string) (db.NullTmEntryStatus, error) {
	switch s {
	case "":
		return ConfirmedOnly, nil
	case "all":
		return db.NullTmEntryStatus{}, nil
	}
	if st, err := ParseEntryStatus(s); err == nil {
		return st, nil
	}
	return db.NullTmEntryStatus{}, ValidationError{Msg: "status must be all, confirmed or pending"}
}

// ParseEntryStatus reads an entry list's status filter: "" lists every entry.
func ParseEntryStatus(s string) (db.NullTmEntryStatus, error) {
	switch st := db.TmEntryStatus(s); st {
	case "":
		return db.NullTmEntryStatus{}, nil
	case db.TmEntryStatusConfirmed, db.TmEntryStatusPending:
		return db.NullTmEntryStatus{TmEntryStatus: st, Valid: true}, nil
	}
	return db.NullTmEntryStatus{}, ValidationError{Msg: "status must be confirmed or pending"}
}

// pendingOnly reports whether a status filter asks for the pending entries
// alone. Those read through idx_tm_pending, with queries that name the status
// literally: the optional filter cannot use a partial index.
func pendingOnly(status db.NullTmEntryStatus) bool {
	return status.Valid && status.TmEntryStatus == db.TmEntryStatusPending
}

// listEntryPage is one page of the TM browser's entry list.
func listEntryPage(ctx context.Context, q db.Querier, p db.ListTMEntriesCursorParams) ([]db.ListTMEntriesCursorRow, error) {
	if !pendingOnly(p.Status) {
		return q.ListTMEntriesCursor(ctx, p)
	}
	rows, err := q.ListTMPendingEntriesCursor(ctx, db.ListTMPendingEntriesCursorParams{
		TmID: p.TmID, SourceLanguage: p.SourceLanguage, TargetLanguage: p.TargetLanguage, UpdatedBy: p.UpdatedBy, Cursor: p.Cursor, EntryLimit: p.EntryLimit,
	})
	if err != nil {
		return nil, err
	}
	out := make([]db.ListTMEntriesCursorRow, len(rows))
	for i, r := range rows {
		out[i] = db.ListTMEntriesCursorRow(r)
	}
	return out, nil
}

// exportBatch is one batch of a TMX export, in id order.
func exportBatch(ctx context.Context, q db.Querier, p db.ListTMEntriesBatchParams) ([]db.TranslationMemory, error) {
	if !pendingOnly(p.Status) {
		return q.ListTMEntriesBatch(ctx, p)
	}
	return q.ListTMPendingEntriesBatch(ctx, db.ListTMPendingEntriesBatchParams{TmID: p.TmID, Cursor: p.Cursor, BatchLimit: p.BatchLimit})
}
