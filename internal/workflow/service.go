package workflow

// service.go — step-transition logic shared by the HTTP handler
// (HandleAdvanceStep) and the worker, which completes `ai` steps on its own
// once their QE+APE run has finished.

import (
	"context"
	"errors"
	"fmt"
	"sync/atomic"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
	"openloc/internal/stepdef"
	"openloc/internal/stepround"
	"openloc/internal/strdist"
)

// Service owns the workflow transitions. The HTTP handler adds authz and the
// request/response shape around it; the worker calls it directly.
type Service struct {
	queries    db.Querier
	tx         pipeline.TxRunner
	onEvent    OnEventFunc
	aiEnqueuer AIStepEnqueuer
	// The filtered views' background work (view_jobs.go).
	viewQueue ViewQueue
	jobCloser JobCloser
}

// NewService builds a Service. tx runs each step transition in one
// transaction; onEvent may be nil (notifications dropped).
func NewService(q db.Querier, tx pipeline.TxRunner, onEvent OnEventFunc) *Service {
	if onEvent == nil {
		onEvent = func(context.Context, notification.Event) {}
	}
	return &Service{queries: q, tx: tx, onEvent: onEvent}
}

// WithAIStep wires the predict-on-start enqueuer. enq may be nil.
func (s *Service) WithAIStep(enq AIStepEnqueuer) *Service {
	s.aiEnqueuer = enq
	return s
}

// noticesInFlight counts the sends AsyncNotifier started and has not finished.
var noticesInFlight atomic.Int64

// NoticesInFlight reports how many sends AsyncNotifier started and has not
// finished, so a test can wait for them before it counts a notice that must
// not arrive.
func NoticesInFlight() int64 { return noticesInFlight.Load() }

// AsyncNotifier adapts a notification sender into an OnEventFunc that runs
// the send on a detached goroutine, so a slow or panicking sender can never
// stall a request or a worker task.
func AsyncNotifier(send func(context.Context, notification.Event) error) OnEventFunc {
	return func(ctx context.Context, event notification.Event) {
		bgCtx := context.WithoutCancel(ctx)
		noticesInFlight.Add(1)
		go func() {
			defer noticesInFlight.Add(-1)
			defer func() {
				if rec := recover(); rec != nil {
					logging.Error(bgCtx, fmt.Errorf("%v", rec), "notification send panicked", "workflow-notify-panic")
					errtrack.CapturePanic(bgCtx, rec, "notification", "workflow-event-send")
				}
			}()
			if err := send(bgCtx, event); err != nil {
				logging.Warn(bgCtx, err, "notification send failed", "workflow-notify-failed")
			}
		}()
	}
}

// AdvanceResult describes what AdvanceJob did.
type AdvanceResult struct {
	// WorkflowCompleted is true when the completed step was the last one.
	WorkflowCompleted bool
	// NextAssignmentID / NextStep / NextAssignee describe the step that is
	// now active. Zero / nil when WorkflowCompleted.
	NextAssignmentID int64
	NextStep         *db.WorkflowStep
	NextAssignee     *int64
	// HandedIn is true when a vendor's member handed the step in to the
	// vendor's managers instead of completing it: the step is still in
	// progress for the client.
	HandedIn bool
}

// flushUnrecordedText records the text a step hands over that history never
// captured: segments a person edited and never confirmed. Drafts write no
// history by design, so that text otherwise lives only on the segment — the
// panel keeps showing the older confirmed version as the latest one, and the
// next person to confirm gets an edit distance measured from before the
// previous step, taking credit for work they did not do.
//
// The distance has to be computed here rather than in SQL: strdist.Levenshtein
// is the only place that number is produced, and Postgres has none without the
// fuzzystrmatch extension. The candidate set is bounded by "edited but never
// confirmed", so the loop is short — and empty on a job where everyone
// confirmed, since the query's own filters match nothing.
//
// Best-effort, like every other emission: a job still advances if the audit
// write fails. Attribution is the row's edited_by, the person who typed, not
// whoever clicked Complete.
func (s *Service) flushUnrecordedText(ctx context.Context, jobID, stepAssignmentID int64) {
	rows, err := s.queries.ListUnrecordedTextForJob(ctx, jobID)
	if err != nil {
		logging.Error(ctx, err, "step handoff: unrecorded-text lookup failed",
			"handoff-flush-lookup-failed", logging.JobID(jobID))
		return
	}
	for _, row := range rows {
		var baseline string
		if row.Baseline != nil {
			baseline = *row.Baseline
		}
		var text string
		if row.ActiveText != nil {
			text = *row.ActiveText
		}
		dist := int32(strdist.Levenshtein(baseline, text))
		pipeline.EmitHumanHistory(ctx, s.queries, pipeline.HumanEmitOpts{
			TranslationID:       row.ID,
			Kind:                db.TranslationHistoryKindHuman,
			Text:                row.ActiveText,
			RichText:            row.ActiveRichText,
			CreatedBy:           row.EditedBy,
			EditDistance:        &dist,
			JobStepAssignmentID: &stepAssignmentID,
			Details:             map[string]any{"source": "step_handoff"},
		})
	}
}

// AdvanceJob completes the job's active step and starts the next one, or
// closes the workflow when there is none. The completed step's round is
// recorded per segment and the next step starts without the previous step's
// approvals and drafts, all in one transaction. It also emits the audit row, fires the
// assignment / completion notifications, and enqueues the QE+APE run when the
// newly-active step carries an engine.
//
// actor is the user driving the advance (nil for a system action). note is
// the hand-off note for whoever works the next step (nil for none); it is
// stored on that step, replacing any earlier one, and sent with that step's
// assignment notification. An automated step completed without a note of its
// own passes on the one it was handed. auto marks an `ai` step completing
// itself: the audit row is workflow.step_auto_completed carrying autoDetails
// (outcome counts). The caller has already verified the
// job's tenant and, for a human advance, the caller's right to complete it.
func (s *Service) AdvanceJob(ctx context.Context, tenantID, jobID int64, active db.GetActiveStepForJobRow, actor *int64, note *string, auto bool, autoDetails map[string]any) (AdvanceResult, error) {
	return s.advanceJob(ctx, tenantID, jobID, active, actor, note, auto, autoDetails, nil, false, 0)
}

// advanceJob is AdvanceJob for a step its vendor delivers: with shareVendor,
// that vendor's open internal comment threads of the job are shared with the
// client as the step completes, or not at all. personsStep is a person's
// Complete step, which never completes a task joined in a filtered view (the
// view's tasks do); the view's own advance passes false.
func (s *Service) advanceJob(ctx context.Context, tenantID, jobID int64, active db.GetActiveStepForJobRow, actor *int64, note *string, auto bool, autoDetails map[string]any, shareVendor *int64, personsStep bool, viewID int64) (AdvanceResult, error) {
	if !auto {
		s.flushUnrecordedText(ctx, jobID, active.ID)
	}

	// The note the next step receives: an automated step completed without a
	// note of its own passes on the one it was handed.
	handoff := note
	if handoff == nil && stepdef.IsAutomated(active.StepType) {
		handoff = active.HandoffNote
	}

	var (
		dismissed *string
		next      db.GetNextStepAssignmentRow
		nextStep  db.WorkflowStep
		assignee  *int64
		vendor    *int64
		completed bool
	)
	// A deadlock victim runs again: the body resets what it sets.
	err := database.RetryConflicts(ctx, "step-advance-conflict-retried", func() error {
		dismissed, next, nextStep, assignee, vendor, completed = nil, db.GetNextStepAssignmentRow{}, db.WorkflowStep{}, nil, nil, false
		return s.tx.InTx(ctx, func(q db.Querier) error {
			// Before any task row: wait for a disable of the next step's
			// vendor running now, so the check below reads its result.
			lockedVendor, lockErr := lockNextVendor(ctx, q, active.ID)
			if lockErr != nil {
				return lockErr
			}
			if _, err := q.LockJobForTaskEdit(ctx, db.LockJobForTaskEditParams{JobID: jobID, TenantID: tenantID}); err != nil {
				return fmt.Errorf("lock job: %w", err)
			}
			// A person's Complete step read the step before the lock: a
			// concurrent one may have completed it meanwhile, and completing
			// it again would move the job on twice.
			if !auto {
				current, readErr := q.GetJobCurrentStepID(ctx, jobID)
				if readErr != nil {
					return fmt.Errorf("read current step: %w", readErr)
				}
				if current == nil || *current != active.ID {
					return ErrStepChanged
				}
			}
			// A view moving the job on: the view is still ready, and is
			// marked done under its lock, so a cancel and this advance take
			// turns.
			if viewID != 0 {
				if _, err := q.MarkTaskViewDone(ctx, viewID); errors.Is(err, pgx.ErrNoRows) {
					return errViewNotAdvancing
				} else if err != nil {
					return fmt.Errorf("mark view done: %w", err)
				}
			}
			// Under the job's lock: a view created since the caller looked
			// has joined the task.
			if personsStep {
				inView, viewErr := q.IsTaskInView(ctx, active.ID)
				if viewErr != nil {
					return fmt.Errorf("check view: %w", viewErr)
				}
				if inView {
					return errViewInitialTask
				}
			}
			if err := stepround.Close(ctx, q, active.ID, stepround.Completed); err != nil {
				return err
			}
			if err := q.CompleteStepAssignment(ctx, active.ID); err != nil {
				return fmt.Errorf("complete step: %w", err)
			}
			// A split task completes with every part still open.
			if err := q.CompleteOpenTaskParts(ctx, db.CompleteOpenTaskPartsParams{TaskID: active.ID, By: actor}); err != nil {
				return fmt.Errorf("complete parts: %w", err)
			}
			if shareVendor != nil {
				if _, err := q.ShareVendorThreadsOfJob(ctx, db.ShareVendorThreadsOfJobParams{JobID: jobID, VendorTenantID: *shareVendor}); err != nil {
					return fmt.Errorf("share the vendor's comment threads: %w", err)
				}
			}
			var err error
			if dismissed, err = DismissFailure(ctx, q, jobID); err != nil {
				return err
			}
			next, err = q.GetNextStepAssignment(ctx, active.ID)
			if errors.Is(err, pgx.ErrNoRows) {
				completed = true
				if err := q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: jobID, CurrentStepID: nil}); err != nil {
					return fmt.Errorf("clear job step: %w", err)
				}
				return nil
			}
			if err != nil {
				return fmt.Errorf("get next step: %w", err)
			}
			if nextStep, err = q.GetWorkflowStep(ctx, next.WorkflowStepID); err != nil {
				return fmt.Errorf("get next workflow step: %w", err)
			}
			// An automated step has no person on it. Anything else keeps the
			// person or vendor a manager put on it, and takes the blueprint's
			// default (a person or a vendor's queue) only when it has neither.
			setAssignee := false
			if !stepdef.IsAutomated(nextStep.StepType) {
				assignee, vendor = next.AssignedTo, next.VendorTenantID
				// A step its vendor declined waits for the client to assign it.
				// A split task's parts have the people; it takes no default.
				if assignee == nil && vendor == nil && next.VendorAnswer == nil && !next.Split {
					def, err := q.GetDefaultAssigneeForStep(ctx, next.ID)
					if err != nil && !errors.Is(err, pgx.ErrNoRows) {
						return fmt.Errorf("get default assignee: %w", err)
					}
					assignee, vendor = def.DefaultAssignee, def.DefaultVendorTenantID
					setAssignee = assignee != nil || vendor != nil
				}
				// A vendor its client turned off starts nothing: the step
				// starts with the client, nobody on it. A default also skips
				// a vendor or person on hold; a task a manager already gave
				// them stays theirs (On hold with its tasks continuing).
				fromDefault := setAssignee
				if vendor != nil {
					// The step may name another vendor by now (its default
					// changed while this waited for the job): lock that one
					// too. A deadlock this takes part in runs the whole
					// advance again.
					if lockedVendor == nil || *lockedVendor != *vendor {
						if _, err := q.GetTenantForShare(ctx, *vendor); err != nil && !errors.Is(err, pgx.ErrNoRows) {
							return fmt.Errorf("lock vendor org: %w", err)
						}
					}
					check := auth.VendorReachable
					if fromDefault {
						check = auth.VendorUsable
					}
					usable, err := check(ctx, q, *vendor)
					if err != nil {
						return err
					}
					if !usable {
						assignee, vendor, setAssignee = nil, nil, true
					}
				}
				// A person who left the org starts nothing: the step starts
				// without them, in its vendor's queue when it has one.
				if assignee != nil {
					may := auth.MayKeepTask
					if fromDefault {
						may = auth.MayHoldTask
					}
					ok, err := may(ctx, q, tenantID, vendor, *assignee)
					if err != nil {
						return err
					}
					if !ok {
						assignee, setAssignee = nil, true
					}
				}
			}
			// A default the job's pair or the project's domain refuses
			// starts nothing either: the step starts with nobody on it.
			if to, ok := assignlimit.Default(assignee, vendor); ok && setAssignee {
				refused, err := assignlimit.Refused(ctx, q, tenantID, to, []int64{next.ID})
				if err != nil {
					return err
				}
				if refused[next.ID] {
					assignee, vendor = nil, nil
				}
			}
			if err := q.StartNextStep(ctx, db.StartNextStepParams{
				ID: next.ID, SetAssignee: setAssignee, AssignedTo: assignee, VendorTenantID: vendor, HandoffNote: handoff,
			}); err != nil {
				return fmt.Errorf("start next step: %w", err)
			}
			if err := stepround.Open(ctx, q, jobID, next.ID, stepround.Resume); err != nil {
				return err
			}
			if err := q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: jobID, CurrentStepID: &next.ID}); err != nil {
				return fmt.Errorf("update job step: %w", err)
			}
			return nil
		})
	})
	if err != nil {
		return AdvanceResult{}, err
	}

	eventType := projectevents.TypeStepAdvanced
	details := map[string]any{"from_step": active.StepName}
	if dismissed != nil {
		details["error_dismissed"] = projectevents.ShortMessage(*dismissed)
	}
	if auto {
		eventType = projectevents.TypeStepAutoCompleted
		for k, v := range autoDetails {
			details[k] = v
		}
	}
	if note != nil {
		details["handoff_note"] = *note
	}

	if completed {
		if actor != nil {
			pID, pName, fName, tLang := s.resolveJobContext(ctx, jobID)
			s.onEvent(ctx, notification.Event{
				Type: notification.EventCompletion, TenantID: actorNoticeTenant(ctx, tenantID), RecipientID: *actor,
				JobID: jobID, ProjectID: pID, ProjectName: pName, FileName: fName, TargetLang: tLang,
			})
		}
		details["workflow_completed"] = true
		s.emitStepEvent(ctx, tenantID, eventType, jobID, details)
		return AdvanceResult{WorkflowCompleted: true}, nil
	}

	details["to_step"] = nextStep.Name
	details["to_step_type"] = nextStep.StepType
	s.emitStepEvent(ctx, tenantID, eventType, jobID, details)

	// Predict-on-start: a hybrid or ai step runs its AI router's engine
	// as soon as it becomes active. The worker completes an ai step itself
	// afterwards.
	if s.aiEnqueuer != nil && nextStep.AiRouterID != nil {
		if err := s.aiEnqueuer.EnqueueAIStep(jobID, tenantID, aiTrigger(ctx, actor)); err != nil {
			logging.Warn(ctx, err, "enqueue AI step on advance failed", "workflow-advance-ai-enqueue-failed", logging.JobID(jobID))
		}
	}

	if vendor != nil && assignee == nil {
		s.NotifyVendorTasks(ctx, tenantID, *vendor, jobID, 1)
	}
	s.notifyStepReady(ctx, tenantID, jobID, active, next, nextStep.Name, assignee, vendor, actor, handoff)

	return AdvanceResult{NextAssignmentID: next.ID, NextStep: &nextStep, NextAssignee: assignee}, nil
}

// DismissFailure accepts a failed job's error when a person completes or sends
// back its task, so the error does not move onto the task that becomes current
// next. Returns the dismissed message, or nil when the job was not failed.
func (s *Service) DismissFailure(ctx context.Context, jobID int64) (*string, error) {
	return DismissFailure(ctx, s.queries, jobID)
}

// DismissFailure clears a failed job's error and leaves it idle. Returns the
// dismissed message, or nil when the job was not failed. Tenant scoping is the
// caller's.
func DismissFailure(ctx context.Context, q db.Querier, jobID int64) (*string, error) {
	msg, err := q.DismissJobFailure(ctx, db.DismissJobFailureParams{
		ID: jobID, CurrentStep: pipeline.ErrorDismissedStepLabel,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("dismiss job failure: %w", err)
	}
	if msg == nil {
		empty := ""
		return &empty, nil
	}
	return msg, nil
}

// readyEvent is the assignment notice for the person on a task that just
// started, with its file, project and due date. Best-effort: a failed lookup
// leaves those blank.
func (s *Service) readyEvent(ctx context.Context, tenantID, recipientID, jobID, taskID int64, stepName string) notification.Event {
	ev := notification.Event{
		Type: notification.EventAssignment, TenantID: tenantID, RecipientID: recipientID, JobID: jobID, StepName: stepName,
	}
	rows, err := s.queries.ListTaskNotices(ctx, []int64{taskID})
	if err == nil && len(rows) == 0 {
		err = pgx.ErrNoRows
	}
	if err != nil {
		logging.Warn(ctx, err, "notification: resolve task failed", "workflow-notify-resolve-task-failed", logging.JobID(jobID))
		return ev
	}
	t := rows[0]
	ev.ProjectID, ev.ProjectName, ev.FileName, ev.TargetLang = t.ProjectID, t.ProjectName, t.FileName, t.TargetLanguage
	if t.Deadline.Valid {
		ev.DeadlineAt = t.Deadline.Time
	}
	return ev
}

// resolveJobContext fetches project/file info for a job to populate
// notification events. Best-effort: lookups that fail leave zero values.
func (s *Service) resolveJobContext(ctx context.Context, jobID int64) (projectID int64, projectName, fileName, targetLang string) {
	job, err := s.queries.GetJob(ctx, jobID)
	if err != nil {
		logging.Warn(ctx, err, "notification: resolve job failed", "workflow-notify-resolve-job-failed", logging.JobID(jobID))
		return
	}
	targetLang = job.TargetLanguage
	file, err := s.queries.GetFile(ctx, job.FileID)
	if err != nil {
		logging.Warn(ctx, err, "notification: resolve file failed", "workflow-notify-resolve-file-failed", logging.JobID(jobID))
		return
	}
	fileName = file.Name
	project, err := s.queries.GetProjectByID(ctx, file.ProjectID)
	if err != nil {
		logging.Warn(ctx, err, "notification: resolve project failed", "workflow-notify-resolve-project-failed", logging.JobID(jobID))
		return
	}
	return project.ID, project.Name, fileName, targetLang
}

// emitStepEvent records a project_events row for a workflow-step action.
// Best-effort: the job→file→project resolution only serves audit correlation
// (callers have already tenant-verified jobID), so a failed lookup skips the
// event and never blocks the canonical write. tenantID is explicit because
// the worker's context carries no auth claims.
func (s *Service) emitStepEvent(ctx context.Context, tenantID int64, eventType string, jobID int64, details map[string]any) {
	job, err := s.queries.GetJob(ctx, jobID)
	if err != nil {
		return
	}
	file, err := s.queries.GetFile(ctx, job.FileID)
	if err != nil {
		return
	}
	if details == nil {
		details = map[string]any{}
	}
	details["file_name"] = file.Name
	details["target_language"] = job.TargetLanguage
	actorID, actorName := projectevents.ActorFromContext(ctx)
	fileID := job.FileID
	jID := jobID
	projectevents.Emit(ctx, s.queries, projectevents.Event{
		ProjectID: file.ProjectID,
		TenantID:  tenantID,
		Type:      eventType,
		ActorID:   actorID,
		ActorName: actorName,
		FileID:    &fileID,
		JobID:     &jID,
		Details:   details,
	})
}
