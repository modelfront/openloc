package workflow

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
	"openloc/internal/stepround"
)

// RejectOpts says where a rejection sends the job.
type RejectOpts struct {
	// Reason is shown to whoever works the reopened step; optional.
	Reason string
	// ToStepID is the step assignment to reopen: any earlier step of the
	// job's workflow except a pre-translation step. Nil reopens the nearest
	// earlier human or hybrid step.
	ToStepID *int64
	// RerunAI runs the reopened hybrid step's AI again. Reopening an AI step
	// always runs it again.
	RerunAI bool
}

// RejectResult is what a rejection reopened.
type RejectResult struct {
	ReopenedStepID int64
	// RerunAI is true when the reopened step's AI was queued to run again.
	RerunAI bool
}

// Reject rejects the job's active step and reopens an earlier one. The steps
// in between are not started again. A step a vendor did reopens as the
// vendor's own business: sent back from outside the vendor, it leaves its
// member and waits for the vendor's admins and project managers, who read
// the reason and pass the task on; sent back by one of the vendor's own
// people, its member keeps it and reads the reason, which then stays inside
// the vendor: the client's step list and project history get none. The reopened step gets back the segment
// statuses it ended with; when its AI runs again, every translated, unlocked
// segment is reviewed again on its current text instead. Running the AI again
// needs a manager, as it is paid for.
func (s *Service) Reject(ctx context.Context, tenantID, jobID int64, actor Actor, opts RejectOpts) (RejectResult, error) {
	reason, err := CleanNote("reason", opts.Reason)
	if err != nil {
		return RejectResult{}, err
	}
	active, err := s.activeStepFor(ctx, tenantID, jobID, actor, "reject")
	if err != nil {
		return RejectResult{}, err
	}
	target, err := s.rollbackTarget(ctx, active.ID, opts.ToStepID)
	if err != nil {
		return RejectResult{}, err
	}
	review := target.StepType == stepdef.TypeAI || opts.RerunAI
	// The client pays for its AI step; a vendor working its task never runs
	// it again, whatever its role in the vendor org.
	if _, acting := auth.ActingVendorFromContext(ctx); acting && review {
		return RejectResult{}, httputil.NewForbiddenError("a vendor can't run the client's AI step again")
	}
	if opts.RerunAI && !(stepdef.RunsAI(target.StepType) && target.HasAi) {
		return RejectResult{}, httputil.NewClientError("that step has no AI to run again")
	}
	if review && !auth.IsManagerRole(actor.Role) {
		return RejectResult{}, httputil.NewForbiddenError("only a manager can run the AI step again")
	}
	mode := stepround.Restore
	if review {
		mode = stepround.Review
	}
	// A reason one of the vendor's people gives their own colleague is the
	// vendor's internal note: it goes on the vendor's task only.
	shown := reason
	if target.VendorTenantID != nil && actsForVendor(ctx, *target.VendorTenantID) {
		shown = ""
	}
	// A reject hands the text back, so history records it like a completed
	// step: the reopened step's track changes mark against it.
	s.flushUnrecordedText(ctx, jobID, active.ID)

	var dismissed *string
	// The reopened step's person, nil when there is none, they left the org,
	// or the step waits for its vendor's managers.
	var reassigned *int64
	// The vendor whose managers the reopened step waits for, if any.
	var heldBy *int64
	// A deadlock victim runs again: the body resets what it sets.
	err = database.RetryConflicts(ctx, "step-reject-conflict-retried", func() error {
		dismissed, reassigned, heldBy = nil, target.AssignedTo, nil
		return s.tx.InTx(ctx, func(q db.Querier) error {
			// Before any task row: wait for a disable of the reopened step's
			// vendor or person running now, so the checks below read its
			// result. A disable locks these rows before the tasks too.
			if err := lockReopenedHolders(ctx, q, target); err != nil {
				return err
			}
			if _, err := q.LockJobForTaskEdit(ctx, db.LockJobForTaskEditParams{JobID: jobID, TenantID: tenantID}); err != nil {
				return fmt.Errorf("lock job: %w", err)
			}
			if err := stepround.Close(ctx, q, active.ID, stepround.Rejected); err != nil {
				return err
			}
			if err := q.RejectStepAssignment(ctx, db.RejectStepAssignmentParams{ID: active.ID, RejectionReason: shown}); err != nil {
				return fmt.Errorf("reject step: %w", err)
			}
			if err := q.ResetStepsBetween(ctx, db.ResetStepsBetweenParams{
				CurrentStepID: active.ID, TargetStepOrder: target.StepOrder,
			}); err != nil {
				return fmt.Errorf("reset steps in between: %w", err)
			}
			if err := q.ReopenStepAssignment(ctx, target.ID); err != nil {
				return fmt.Errorf("reopen step: %w", err)
			}
			if err := q.ReopenUnfinishedTaskParts(ctx, jobID); err != nil {
				return fmt.Errorf("reopen parts: %w", err)
			}
			if err := q.ReopenTaskViewTasksOfJob(ctx, jobID); err != nil {
				return fmt.Errorf("reopen view tasks: %w", err)
			}
			// A step done by a vendor its client turned off reopens with the
			// client, nobody on it: that vendor gets no work.
			vendor := target.VendorTenantID
			if vendor != nil {
				usable, err := auth.VendorUsable(ctx, q, *vendor)
				if err != nil {
					return err
				}
				if !usable {
					reassigned, vendor = nil, nil
					if err := q.ClearStepVendor(ctx, target.ID); err != nil {
						return fmt.Errorf("clear step vendor: %w", err)
					}
				}
			}
			if reassigned != nil {
				ok, err := auth.MayHoldTask(ctx, q, tenantID, target.VendorTenantID, *reassigned)
				if err != nil {
					return err
				}
				if !ok {
					reassigned = nil
					if err := q.ClearStepAssignee(ctx, target.ID); err != nil {
						return fmt.Errorf("clear step assignee: %w", err)
					}
				}
			}
			if vendor != nil {
				// A held return always carries a reason, empty when none was
				// given: a NULL reason marks a return by the vendor's own people.
				ret := db.ReturnVendorTaskParams{ID: target.ID, Hold: !actsForVendor(ctx, *vendor)}
				if ret.Hold {
					ret.Reason = &reason
				} else if reason != "" {
					ret.Note = &reason
				}
				if err := q.ReturnVendorTask(ctx, ret); err != nil {
					return fmt.Errorf("return the vendor's task: %w", err)
				}
				if ret.Hold {
					reassigned, heldBy = nil, vendor
				}
			}
			if err := stepround.Open(ctx, q, jobID, target.ID, mode); err != nil {
				return err
			}
			if err := q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: jobID, CurrentStepID: &target.ID}); err != nil {
				return fmt.Errorf("update job step: %w", err)
			}
			var err error
			dismissed, err = DismissFailure(ctx, q, jobID)
			return err
		})
	})
	if err != nil {
		return RejectResult{}, err
	}

	details := map[string]any{"from_step": active.StepName, "to_step": target.StepName}
	if dismissed != nil {
		details["error_dismissed"] = projectevents.ShortMessage(*dismissed)
	}
	if shown != "" {
		details["reason"] = shown
	}
	if review {
		details["rerun_ai"] = true
	}
	s.emitStepEvent(ctx, tenantID, projectevents.TypeStepRejected, jobID, details)

	if review && s.aiEnqueuer != nil {
		if err := s.aiEnqueuer.EnqueueAIStep(jobID, tenantID, aiTrigger(ctx, &actor.UserID)); err != nil {
			logging.Warn(ctx, err, "enqueue AI step on rollback failed", "workflow-reject-ai-enqueue-failed", logging.JobID(jobID))
		}
	}
	sentBack := s.rejectionEvent(ctx, jobID, actor, target.StepName, reason)
	if reassigned != nil {
		sentBack.TenantID, sentBack.RecipientID = noticeTenant(tenantID, target.VendorTenantID), *reassigned
		s.onEvent(ctx, sentBack)
	}
	if heldBy != nil {
		sentBack.LinkPath = VendorSentBackPath
		notification.NotifyVendorManagers(ctx, s.queries, s.onEvent, *heldBy, sentBack)
	}
	return RejectResult{ReopenedStepID: target.ID, RerunAI: review}, nil
}

// VendorSentBackPath is where a vendor's admins and project managers find the
// tasks sent back to them, in the vendor org's app.
const VendorSentBackPath = "/tasks/sent-back"

// actsForVendor reports whether the request acts for the vendor.
func actsForVendor(ctx context.Context, vendorID int64) bool {
	a, ok := auth.ActingVendorFromContext(ctx)
	return ok && a.VendorTenantID == vendorID
}

// rollbackTarget resolves the step a rejection reopens: toStepID when given,
// else the nearest earlier human or hybrid step.
func (s *Service) rollbackTarget(ctx context.Context, activeID int64, toStepID *int64) (db.GetRollbackTargetRow, error) {
	id := toStepID
	if id == nil {
		prev, err := s.queries.GetPreviousStepAssignment(ctx, activeID)
		if errors.Is(err, pgx.ErrNoRows) {
			return db.GetRollbackTargetRow{}, httputil.NewClientError("cannot reject — no previous step")
		}
		if err != nil {
			return db.GetRollbackTargetRow{}, fmt.Errorf("get previous step: %w", err)
		}
		id = &prev.ID
	}
	target, err := s.queries.GetRollbackTarget(ctx, db.GetRollbackTargetParams{CurrentStepID: activeID, TargetID: *id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.GetRollbackTargetRow{}, httputil.NewClientError("the job can only be sent back to an earlier step of its workflow")
	}
	if err != nil {
		return db.GetRollbackTargetRow{}, fmt.Errorf("get rollback target: %w", err)
	}
	if target.StepType == stepdef.TypePretranslate {
		return db.GetRollbackTargetRow{}, httputil.NewClientError("the job cannot be sent back to the pre-translation step")
	}
	return target, nil
}

// rejectionEvent is the notice that the job came back to stepName, without
// who it goes to: the reopened step's assignee, in their org's bell, or the
// managers of the vendor the step waits for.
func (s *Service) rejectionEvent(ctx context.Context, jobID int64, actor Actor, stepName, reason string) notification.Event {
	pID, pName, fName, tLang := s.resolveJobContext(ctx, jobID)
	return notification.Event{
		Type:        notification.EventRejection,
		ActorID:     actor.UserID,
		ActorName:   s.actorName(ctx, actor.UserID),
		JobID:       jobID,
		ProjectID:   pID,
		ProjectName: pName,
		FileName:    fName,
		TargetLang:  tLang,
		StepName:    stepName,
		Reason:      reason,
	}
}
