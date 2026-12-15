package project

// Auto-complete: a project with the option on tracks its
// jobs, flipping to 'completed' when they are all done and back to
// 'in_progress' when that stops holding.
//
// The whole rule lives in ReevaluateProjectAutoComplete so two concurrent job
// completions can't race a read-modify-write, and so "nothing should change" is
// a missing row rather than a condition duplicated in Go.

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/projectevents"
	"openloc/internal/translationmemory"
)

// lockProjectForAutoComplete takes the project row's lock before the rule
// counts jobs. The rule is one statement, and a statement counts on the
// snapshot it starts with: without this lock it could count, wait for an
// upload holding the row (file.checkStatusBeforeCommit), and then complete
// the project with counts that miss the upload's new jobs. Run as its own
// statement first, the lock makes the rule's statement start after that
// upload's commit. FOR NO KEY UPDATE, not FOR UPDATE: an upload's file insert
// holds a key-share lock on the row for its whole transaction, and FOR UPDATE
// would wait for all of it.
const lockProjectForAutoComplete = `SELECT 1 FROM projects WHERE id = $1 AND tenant_id = $2 FOR NO KEY UPDATE`

// Reevaluate re-runs the auto-complete rule for one project and records the
// resulting status change in project history, attributed to the actor in ctx.
// The change and its history event commit together.
//
// Best-effort by design: a status/audit update must never fail the user action
// that triggered it (completing a job, deleting a file), so failures are logged
// and swallowed rather than returned. pool may be nil where no project can
// auto-complete (unit tests on a mock querier).
func Reevaluate(ctx context.Context, pool database.TxBeginner, tenantID, projectID int64) {
	if p, ok := pool.(*pgxpool.Pool); pool == nil || (ok && p == nil) || projectID == 0 {
		return
	}

	var status db.ProjectStatus
	err := database.InTx(ctx, pool, func(tx pgx.Tx, q db.Querier) error {
		if _, err := tx.Exec(ctx, lockProjectForAutoComplete, projectID, tenantID); err != nil {
			return fmt.Errorf("lock project: %w", err)
		}
		updated, err := q.ReevaluateProjectAutoComplete(ctx, db.ReevaluateProjectAutoCompleteParams{
			ProjectID: projectID,
			TenantID:  tenantID,
		})
		if err != nil {
			return err
		}
		if len(updated) == 0 {
			return nil // option off, or the status already matches
		}
		status = updated[0]
		eventType := projectevents.TypeAutoReopened
		if status == db.ProjectStatusCompleted {
			eventType = projectevents.TypeAutoCompleted
		}
		actorID, actorName := projectevents.ActorFromContext(ctx)
		return projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: projectID,
			TenantID:  tenantID,
			Type:      eventType,
			ActorID:   actorID,
			ActorName: actorName,
			Details:   map[string]any{"status": string(status)},
		})
	})
	if err != nil {
		logging.Warn(ctx, err, "project auto-complete re-evaluation failed", "project-autocomplete-failed",
			logging.ProjectID(projectID))
		return
	}
	if status == db.ProjectStatusCompleted {
		if err := database.InTx(ctx, pool, func(_ pgx.Tx, q db.Querier) error {
			translationmemory.DropPendingEntries(ctx, q, tenantID, projectID)
			return nil
		}); err != nil {
			logging.Warn(ctx, err, "pending TM entries not deleted at project completion", "tm-pending-cleanup-failed",
				logging.ProjectID(projectID))
		}
	}
}
