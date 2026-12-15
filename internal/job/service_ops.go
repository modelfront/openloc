package job

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/assignlimit"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
	"openloc/internal/ptr"
	"openloc/internal/stepdef"
	"openloc/internal/stepround"
	"openloc/internal/taskedit"
	"openloc/internal/workflow"
)

// ClearResult is what a job-wide clear did.
type ClearResult struct {
	Cleared int64 `json:"cleared"`
	// Held: rows the clear would have cleared that another user has open.
	// Counted for a whole-job clear only.
	Held             int64 `json:"held"`
	WorkflowReopened bool  `json:"workflow_reopened"`
}

// ClearTranslations reverts the job's translations — every unlocked one with
// scope "all", or only the unconfirmed ones with "non_confirmed". Only up to
// the first human or hybrid workflow step, and never while a pipeline run
// holds the job.
func (s *Service) ClearTranslations(ctx context.Context, job db.Job, scope string) (ClearResult, error) {
	if err := s.PreflightClearTranslations(ctx, job, scope); err != nil {
		return ClearResult{}, err
	}
	scopeAll, _ := parseClearScope(scope)
	res, _, err := s.clearRows(ctx, job, clearRowsOpts{scopeAll: scopeAll})
	if err != nil {
		return ClearResult{}, err
	}
	s.emitJobEvent(ctx, projectevents.TypeJobCleared, job, map[string]any{
		"scope": scope, "cleared": res.Cleared, "workflow_reopened": res.WorkflowReopened,
	})
	return res, nil
}

// clearRowsOpts narrows clearRows. ids nil clears the whole job; historyBy set
// writes a `cleared` history row per cleared id, attributed to that user.
type clearRowsOpts struct {
	scopeAll  bool
	ids       []int64
	historyBy *int64
}

// clearRows blanks the job's clearable rows and drops their QA findings and AI
// remarks in one transaction, reopening the first step of a finished
// workflow. Callers run the preflight first. Returns the cleared ids.
func (s *Service) clearRows(ctx context.Context, job db.Job, opts clearRowsOpts) (ClearResult, []int64, error) {
	// Clear + workflow-revert run in one tx. Clearing a job whose workflow ran
	// to completion (current_step_id nil) reopens the first step; otherwise the
	// editor would compute read-only and the user would be stuck. Assignees are
	// preserved by the reset query.
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return ClearResult{}, nil, fmt.Errorf("begin: %w", err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	q := db.New(tx)

	// Serialises with a reopen-by-edit on the same job (taskedit).
	if _, err := q.LockJobForTaskEdit(ctx, db.LockJobForTaskEditParams{JobID: job.ID, TenantID: auth.TenantIDFromContext(ctx)}); err != nil {
		return ClearResult{}, nil, fmt.Errorf("lock job: %w", err)
	}

	actor := auth.UserIDPtr(auth.UserIDFromContext(ctx))
	clearedIDs, err := q.ClearTranslationsByJob(ctx, db.ClearTranslationsByJobParams{
		FileID:         job.FileID,
		TargetLanguage: job.TargetLanguage,
		ScopeAll:       opts.scopeAll,
		Ids:            opts.ids,
		ActorID:        actor,
	})
	if err != nil {
		return ClearResult{}, nil, fmt.Errorf("clear translations: %w", err)
	}
	res := ClearResult{Cleared: int64(len(clearedIDs))}
	if opts.ids == nil {
		if res.Held, err = q.CountHeldClearableByJob(ctx, db.CountHeldClearableByJobParams{
			JobID: job.ID, TenantID: auth.TenantIDFromContext(ctx), ActorID: actor, ScopeAll: opts.scopeAll,
		}); err != nil {
			return ClearResult{}, nil, fmt.Errorf("count held rows: %w", err)
		}
	}
	// Only the rows the clear touched lose their QA findings and AI remarks;
	// a human comment is about the segment and stays.
	if err := q.DeleteQAResultsForTranslations(ctx, clearedIDs); err != nil {
		return ClearResult{}, nil, fmt.Errorf("clear QA findings: %w", err)
	}
	if err := q.DeleteAICommentsForTranslations(ctx, clearedIDs); err != nil {
		return ClearResult{}, nil, fmt.Errorf("clear AI comments: %w", err)
	}
	if opts.historyBy != nil && len(clearedIDs) > 0 {
		if err := q.InsertClearedHistoryBatch(ctx, db.InsertClearedHistoryBatchParams{
			TranslationIds: clearedIDs, CreatedBy: *opts.historyBy, VendorTenantID: auth.ActingVendorID(ctx),
		}); err != nil {
			return ClearResult{}, nil, fmt.Errorf("record cleared history: %w", err)
		}
	}

	// A job-wide clear reverts a finished workflow even when nothing was left
	// to clear; a selection that cleared nothing reverts nothing.
	if job.CurrentStepID == nil && (opts.ids == nil || len(clearedIDs) > 0) {
		steps, err := q.ListJobStepAssignments(ctx, job.ID)
		if err != nil {
			return ClearResult{}, nil, fmt.Errorf("list workflow steps: %w", err)
		}
		if len(steps) > 0 {
			first := steps[0] // ordered by step_order
			if err := q.ResetJobStepAssignments(ctx, job.ID); err != nil {
				return ClearResult{}, nil, fmt.Errorf("reset workflow steps: %w", err)
			}
			if err := q.ReopenStepAssignment(ctx, first.ID); err != nil {
				return ClearResult{}, nil, fmt.Errorf("reopen first step: %w", err)
			}
			if err := q.ReopenUnfinishedTaskParts(ctx, job.ID); err != nil {
				return ClearResult{}, nil, fmt.Errorf("reopen parts: %w", err)
			}
			if err := q.ReopenTaskViewTasksOfJob(ctx, job.ID); err != nil {
				return ClearResult{}, nil, fmt.Errorf("reopen view tasks: %w", err)
			}
			if err := stepround.Open(ctx, q, job.ID, first.ID, stepround.Reset); err != nil {
				return ClearResult{}, nil, err
			}
			if err := q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: job.ID, CurrentStepID: &first.ID}); err != nil {
				return ClearResult{}, nil, fmt.Errorf("update job step: %w", err)
			}
			res.WorkflowReopened = true
		}
	}
	// A completed job is open again once its workflow is.
	jobReopened := false
	if res.WorkflowReopened {
		n, err := q.MarkJobReopened(ctx, db.MarkJobReopenedParams{ID: job.ID, CurrentStep: pipeline.ReopenedStepLabel})
		if err != nil {
			return ClearResult{}, nil, fmt.Errorf("reopen job: %w", err)
		}
		jobReopened = n > 0
	}
	if err := tx.Commit(ctx); err != nil {
		return ClearResult{}, nil, fmt.Errorf("commit clear: %w", err)
	}
	if jobReopened {
		s.reevaluateAutoComplete(ctx, job.FileID)
	}
	return res, clearedIDs, nil
}

// PreflightClearTranslations runs every check ClearTranslations runs without
// writing: a valid scope plus preflightClearJob.
func (s *Service) PreflightClearTranslations(ctx context.Context, job db.Job, scope string) error {
	if _, ok := parseClearScope(scope); !ok {
		return httputil.NewClientError(`scope must be "non_confirmed" or "all"`)
	}
	return s.preflightClearJob(ctx, job, true)
}

// preflightClearJob is the job-state half of every clear: no pipeline run
// holding the job, the job's current task taking edits, and the job at or
// before its first human or hybrid step. A clear of the whole file is a
// manager's on a task split into parts; a clear of chosen rows leaves the
// rows outside the caller's parts alone.
func (s *Service) preflightClearJob(ctx context.Context, job db.Job, wholeFile bool) error {
	if pipeline.IsPipelineRunning(job.Status, job.CurrentStep) {
		return httputil.NewConflictError("pipeline is running — wait for it to finish before clearing")
	}
	// The guard refuses an errored task, and a finished workflow for anyone
	// but a manager. Its reopen is not applied: on a finished workflow this
	// clear reverts to the first step instead.
	edit, err := s.guard.Check(ctx, auth.TenantIDFromContext(ctx), taskedit.Ref{JobID: job.ID}, taskedit.Opts{})
	if err != nil {
		return err
	}
	if wholeFile && edit.PartLimited() {
		return taskedit.ErrSplitWholeFile
	}
	inWindow, err := workflow.JobInClearWindow(ctx, s.queries, job)
	if err != nil {
		return err
	}
	if !inWindow {
		return httputil.NewForbiddenError("clear is only available up to the first human or hybrid workflow step")
	}
	return nil
}

// MTPreviewResult is one MT suggestion for a source segment.
type MTPreviewResult struct {
	Text     string `json:"text"`
	RichText string `json:"rich_text"`
	Engine   string `json:"engine"`
	// Stored: the pipeline's own MT output on record, not a live call.
	Stored bool `json:"stored,omitempty"`
	// The engine behind the text, as translation_history attributes it.
	MTEngineID *int64 `json:"-"`
	AIEngineID *int64 `json:"-"`
}

// MTPreview returns an MT translation of one source segment. When the
// pipeline already translated that segment (translationID > 0 with MT on
// record), the stored output is returned — a live call re-derives text
// already on record, and with an AI engine costs an LLM round trip.
func (s *Service) MTPreview(ctx context.Context, tenantID int64, job db.Job, sourceLang, sourceText string, translationID int64) (MTPreviewResult, error) {
	// The segment's own tagged source, resolved from translation_id so a
	// caller never chooses which markup the engine is asked to preserve.
	var sourceRichText string
	if translationID > 0 {
		stored, err := s.queries.GetStoredMTForTranslation(ctx, db.GetStoredMTForTranslationParams{
			TranslationID:  translationID,
			FileID:         job.FileID,
			TargetLanguage: job.TargetLanguage,
		})
		if err == nil && stored.Text != nil {
			return MTPreviewResult{
				Text:       *stored.Text,
				RichText:   ptr.Deref(stored.RichText),
				Engine:     engineNameFromDetails(stored.Details),
				Stored:     true,
				MTEngineID: stored.MtEngineID,
				AIEngineID: stored.AiEngineID,
			}, nil
		}
		// No MT on record (or a read error) falls through to the live fetch.
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			logging.Warn(ctx, err, "MT preview: stored result lookup failed", "mt-preview-stored-lookup-failed", logging.TranslationID(translationID))
		}
		rich, err := s.queries.GetSegmentRichTextForTranslation(ctx, db.GetSegmentRichTextForTranslationParams{
			TranslationID:  translationID,
			FileID:         job.FileID,
			TargetLanguage: job.TargetLanguage,
		})
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			logging.Warn(ctx, err, "MT preview: source rich text lookup failed", "mt-preview-rich-text-failed", logging.TranslationID(translationID))
		}
		sourceRichText = ptr.Deref(rich)
	}
	out, err := s.pipeline.MTPreview(ctx, tenantID, job.FileID, sourceLang, job.TargetLanguage, sourceText, sourceRichText, translationID)
	if err != nil {
		return MTPreviewResult{}, fmt.Errorf("mt preview: %w", err)
	}
	return MTPreviewResult{
		Text: out.Text, RichText: out.RichText, Engine: out.EngineName,
		MTEngineID: out.MTEngineID, AIEngineID: out.AIEngineID,
	}, nil
}

// AssignJobTo puts the job's current workflow step with a member or in a
// vendor organization's queue.
func (s *Service) AssignJobTo(ctx context.Context, tenantID, jobID int64, to workflow.Target) error {
	if to.UserID != 0 {
		return s.AssignJob(ctx, tenantID, jobID, to.UserID)
	}
	job, current, err := s.currentHumanStep(ctx, tenantID, jobID)
	if err != nil {
		return err
	}
	vendor, err := auth.CheckClientVendor(ctx, s.queries, tenantID, to.VendorID)
	if err != nil {
		return err
	}
	if current.VendorTenantID == nil || *current.VendorTenantID != vendor.ID {
		if err := assignlimit.Enforce(ctx, s.queries, tenantID, to.Limit(), []int64{current.ID}); err != nil {
			return err
		}
	}
	if err := workflow.AssignToVendor(ctx, s.queries, current.ID, current.Status, vendor.ID); err != nil {
		return err
	}
	s.emitJobEvent(ctx, projectevents.TypeJobAssigned, job, map[string]any{
		"vendor_org_id": vendor.ID, "vendor_org_name": vendor.Name,
	})
	if s.workflow != nil {
		s.workflow.NotifyVendorTasks(ctx, tenantID, vendor.ID, jobID, 1)
	}
	return nil
}

// AnswerVendorDeadline is the client's verdict on the deadline its vendor
// proposed for the job's current step (workflow.Service.AnswerVendorDeadline).
func (s *Service) AnswerVendorDeadline(ctx context.Context, tenantID, jobID int64, approve bool) error {
	_, current, err := s.currentHumanStep(ctx, tenantID, jobID)
	if err != nil {
		return err
	}
	if s.workflow == nil {
		return fmt.Errorf("answer vendor deadline: no workflow service")
	}
	return s.workflow.AnswerVendorDeadline(ctx, tenantID, jobID, current.ID, approve)
}

// currentHumanStep is the job's current step, refused when the job has none
// or it runs by itself.
func (s *Service) currentHumanStep(ctx context.Context, tenantID, jobID int64) (db.Job, db.GetCurrentStepForJobRow, error) {
	job, err := s.queries.GetJobTenant(ctx, db.GetJobTenantParams{ID: jobID, TenantID: tenantID})
	if err != nil {
		return job, db.GetCurrentStepForJobRow{}, err
	}
	if job.CurrentStepID == nil {
		return job, db.GetCurrentStepForJobRow{}, httputil.NewClientError("job has no active workflow step to assign")
	}
	current, err := s.queries.GetCurrentStepForJob(ctx, *job.CurrentStepID)
	if err != nil {
		return job, current, fmt.Errorf("load current step: %w", err)
	}
	if stepdef.IsAutomated(current.StepType) {
		return job, current, httputil.NewClientError("the job's current step is automated: it runs by itself and cannot be assigned")
	}
	if current.Split {
		return job, current, workflow.ErrTaskIsSplit
	}
	return job, current, nil
}

// AssignJob assigns a member to the job's current workflow step, so the job
// shows on that member's Tasks page, and tells them unless it was theirs.
func (s *Service) AssignJob(ctx context.Context, tenantID, jobID, userID int64) error {
	job, current, err := s.currentHumanStep(ctx, tenantID, jobID)
	if err != nil {
		return err
	}
	assignee, err := workflow.CheckAssignee(ctx, s.queries, tenantID, userID)
	if err != nil {
		return err
	}
	if !workflow.HeldBy(current.AssignedTo, current.VendorTenantID, userID) {
		if err := assignlimit.Enforce(ctx, s.queries, tenantID, assignlimit.Target{UserID: userID}, []int64{current.ID}); err != nil {
			return err
		}
	}
	if err := s.queries.AssignStepToUser(ctx, db.AssignStepToUserParams{
		ID:         *job.CurrentStepID,
		AssignedTo: &userID,
	}); err != nil {
		return fmt.Errorf("assign job: %w", err)
	}
	s.emitJobEvent(ctx, projectevents.TypeJobAssigned, job, map[string]any{
		"assignee_id": userID, "assignee_email": assignee.Email, "assignee_name": projectevents.PersonName(assignee),
	})
	if s.workflow != nil && !workflow.HeldBy(current.AssignedTo, current.VendorTenantID, userID) {
		s.workflow.NotifyAssigned(ctx, tenantID, userID, []int64{current.ID})
	}
	return nil
}
