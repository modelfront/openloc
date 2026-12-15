package workflow

// parts_status.go — a part of a split task is completed by its linguist (or
// a manager) and reopened by a manager. The task completes, and the job moves
// to its next step, when its last open part is completed.

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
)

// PartResult is what completing a part did: the step advanced when it was
// the last open part.
type PartResult struct {
	StepAdvanced bool          `json:"step_advanced"`
	Advance      AdvanceResult `json:"-"`
}

var errPartNotInProgress = httputil.NewConflictError("this task is not in progress: its parts change only while it is")

// partTaskInProgress resolves the task and checks it is the job's task in
// progress.
func (s *Service) partTaskInProgress(ctx context.Context, tenantID, jobID, taskID int64) (db.Job, db.GetCurrentStepForJobRow, error) {
	job, task, err := s.taskOfJob(ctx, tenantID, jobID, taskID)
	if err != nil {
		return job, task, err
	}
	if task.Status != "in_progress" || job.CurrentStepID == nil || *job.CurrentStepID != taskID {
		return job, task, errPartNotInProgress
	}
	return job, task, nil
}

// CompletePart completes one part of the task in progress. Its linguist or a
// manager may. Completing a completed part again only retries the step's
// advance, so a failed advance is not stuck.
func (s *Service) CompletePart(ctx context.Context, tenantID, jobID, taskID, partID int64, actor Actor) (PartResult, error) {
	_, task, err := s.partTaskInProgress(ctx, tenantID, jobID, taskID)
	if err != nil {
		return PartResult{}, err
	}
	var open int32
	var changed bool
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		if err := lockPartTaskInProgress(ctx, q, taskID); err != nil {
			return err
		}
		part, err := q.GetTaskPart(ctx, db.GetTaskPartParams{ID: partID, TaskID: taskID})
		if err != nil {
			return err
		}
		mine := part.AssignedTo != nil && *part.AssignedTo == actor.UserID
		if !mine && !auth.IsManagerRole(actor.Role) {
			return httputil.NewForbiddenError("only the part's linguist or a manager can complete this part")
		}
		if part.Status == "open" {
			if err := q.SetTaskPartStatus(ctx, db.SetTaskPartStatusParams{ID: partID, TaskID: taskID, Status: "completed", By: &actor.UserID}); err != nil {
				return fmt.Errorf("complete part: %w", err)
			}
			changed = true
		}
		open, err = q.CountOpenTaskParts(ctx, taskID)
		if err != nil {
			return fmt.Errorf("count open parts: %w", err)
		}
		return nil
	})
	if err != nil {
		return PartResult{}, err
	}
	if changed {
		s.emitStepEvent(ctx, tenantID, projectevents.TypeStepPartCompleted, jobID, map[string]any{
			"step": task.StepName, "parts_open": open,
		})
	}
	if open > 0 {
		return PartResult{}, nil
	}
	active, err := s.queries.GetActiveStepForJob(ctx, jobID)
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && active.ID != taskID) {
		// Someone completed the step meanwhile.
		return PartResult{}, nil
	}
	if err != nil {
		return PartResult{}, fmt.Errorf("get active step: %w", err)
	}
	res, err := s.advanceJob(ctx, tenantID, jobID, active, &actor.UserID, nil, false, nil, nil, false, 0)
	if errors.Is(err, ErrStepChanged) {
		return PartResult{}, nil
	}
	if err != nil {
		return PartResult{}, err
	}
	return PartResult{StepAdvanced: true, Advance: res}, nil
}

// ReopenPart puts a completed part of the task in progress back in work.
// Manager-only, gated at the route.
func (s *Service) ReopenPart(ctx context.Context, tenantID, jobID, taskID, partID int64) error {
	_, task, err := s.partTaskInProgress(ctx, tenantID, jobID, taskID)
	if err != nil {
		return err
	}
	var changed bool
	err = s.tx.InTx(ctx, func(q db.Querier) error {
		if err := lockPartTaskInProgress(ctx, q, taskID); err != nil {
			return err
		}
		part, err := q.GetTaskPart(ctx, db.GetTaskPartParams{ID: partID, TaskID: taskID})
		if err != nil {
			return err
		}
		if part.Status == "open" {
			return nil
		}
		changed = true
		return q.SetTaskPartStatus(ctx, db.SetTaskPartStatusParams{ID: partID, TaskID: taskID, Status: "open"})
	})
	if err != nil {
		return err
	}
	if changed {
		s.emitStepEvent(ctx, tenantID, projectevents.TypeStepPartReopened, jobID, map[string]any{"step": task.StepName})
	}
	return nil
}

// lockPartTaskInProgress locks the task and checks again, under the lock,
// that it is still in progress: a reject, a clear or an advance that ran
// meanwhile leaves its parts alone.
func lockPartTaskInProgress(ctx context.Context, q db.Querier, taskID int64) error {
	locked, err := q.LockTaskForParts(ctx, taskID)
	if err != nil {
		return fmt.Errorf("lock task: %w", err)
	}
	if locked.Status != "in_progress" {
		return errPartNotInProgress
	}
	return nil
}
