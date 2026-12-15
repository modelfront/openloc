package job

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
)

// CompleteResult is what completing a job did.
type CompleteResult struct {
	ApprovedCount int  `json:"approved_count"`
	TMSavedCount  int  `json:"tm_saved_count"`
	NoWriteTMs    bool `json:"no_write_tms"`
}

// CompleteJob marks a job completed — the only place a job becomes
// "completed". It writes the human-approved segments to the write TMs.
// With a workflow, only the final step's assignee may
// complete, and only on the final step (or after it closed).
func (s *Service) CompleteJob(ctx context.Context, tenantID, userID int64, job db.Job, sourceLang string) (CompleteResult, error) {
	if job.Status == "completed" {
		return CompleteResult{}, httputil.NewConflictError("job is already completed")
	}
	// A vendor's member completes the job only after its last step was
	// delivered: the step itself goes through the workflow, where a
	// linguist's completion waits for the vendor's managers.
	if _, acting := auth.ActingVendorFromContext(ctx); acting && job.CurrentStepID != nil {
		return CompleteResult{}, httputil.NewForbiddenError("complete the final step first")
	}
	if job.CurrentStepID != nil {
		active, err := s.queries.GetCurrentStepForJob(ctx, *job.CurrentStepID)
		if err == nil {
			if _, nextErr := s.queries.GetNextStepAssignment(ctx, active.ID); !errors.Is(nextErr, pgx.ErrNoRows) {
				return CompleteResult{}, httputil.NewClientError("cannot complete job — workflow is not on the final step")
			}
			if active.AssignedTo == nil || *active.AssignedTo != userID {
				return CompleteResult{}, httputil.NewForbiddenError("only the assigned user can complete the final step")
			}
		}
	}

	tm, err := s.pipeline.SaveApprovedToTM(ctx, tenantID, job.FileID, sourceLang, job.TargetLanguage)
	if err != nil {
		logging.Error(ctx, err, "TM write-back failed during job completion", "job-complete-tm-writeback-failed", logging.JobID(job.ID))
		return CompleteResult{}, fmt.Errorf("tm write-back: %w", err)
	}

	// A failed write completes nothing: no event, and an error, so a
	// filtered view's sweep is retried and closes the job once.
	if err := s.queries.UpdateJobStatus(ctx, db.UpdateJobStatusParams{ID: job.ID, Status: "completed", CurrentStep: "completed"}); err != nil {
		return CompleteResult{}, fmt.Errorf("mark job completed: %w", err)
	}
	s.emitJobEvent(ctx, projectevents.TypeJobCompleted, job, map[string]any{
		"approved_count": tm.ApprovedCount, "tm_saved_count": tm.TMSavedCount,
	})
	// Completes the project if this was its last unfinished job.
	s.reevaluateAutoComplete(ctx, job.FileID)
	s.jobSettled(ctx, tenantID, job.ID)
	return CompleteResult{ApprovedCount: tm.ApprovedCount, TMSavedCount: tm.TMSavedCount, NoWriteTMs: tm.NoWriteTMs}, nil
}

// CloseFinishedJob completes a job whose workflow has finished (no current
// step) and that is not completed yet; any other job is left as it is. It is
// how a filtered view closes the files its tasks finish, so a retry after a
// failed close is safe. Closes of one job take turns, so two sweeps that
// reach it together close it once.
func (s *Service) CloseFinishedJob(ctx context.Context, tenantID, userID, jobID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if err := db.New(tx).LockJobClose(ctx, db.LockJobCloseParams{JobID: jobID, TenantID: tenantID}); err != nil {
		return fmt.Errorf("lock job close: %w", err)
	}
	job, sourceLang, err := s.ResolveJob(ctx, tenantID, jobID)
	if err != nil {
		return err
	}
	if job.Status == "completed" || job.CurrentStepID != nil {
		return nil
	}
	if _, err := s.CompleteJob(ctx, tenantID, userID, job, sourceLang); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// NewViewCloser is the job service a worker closes a filtered view's
// finished files with. It takes the settled notifier the API's job handler
// has, so a portal request a view finishes still tells its customer.
func NewViewCloser(q db.Querier, pool *pgxpool.Pool, p PipelineService, settled notification.JobSettledNotifier) *Service {
	h := NewHandler(q, pool, p, nil)
	h.SetSettledNotifier(settled)
	return h.Service
}
