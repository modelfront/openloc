package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
)

// A run whose plan used up today's allowance of words ends where it is. The
// rest of the run is kept in job_waits and the job is 'stopped' under a label
// that starts with pipeline.WaitingStepPrefix: no worker is held while it
// waits, and people can work in the job. WaitSweeper puts the run back in the
// queue when the plan has room again. A kept run stays until it runs: another
// run of the job that finishes leaves the job waiting (restJob). A person's
// stop, a failure and the job's completion end the wait.

// keptRun is the run kept for a job; ok is false when none is kept.
func keptRun(ctx context.Context, q db.Querier, jobID, tenantID int64) (taskType string, p PipelinePayload, ok bool, err error) {
	wait, err := q.GetJobWait(ctx, db.GetJobWaitParams{JobID: jobID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", p, false, nil
	}
	if err != nil {
		return "", p, false, fmt.Errorf("read the waiting run: %w", err)
	}
	if err := json.Unmarshal(wait.Payload, &p); err != nil {
		return "", p, false, fmt.Errorf("decode the waiting run: %w", err)
	}
	return wait.TaskType, p, true, nil
}

// withKeptRows is the pre-translation to keep when a job that has one kept
// waits again with p, so a run of some rows never drops rows kept before: a
// selection sent in several requests waits once per request. A kept run of
// the whole file stays as it is, and two selections become one. A run of the
// whole file, or one of another kind, takes the kept run's place.
func withKeptRows(keptType string, kept PipelinePayload, taskType string, p PipelinePayload) PipelinePayload {
	if keptType != TaskPipeline || taskType != TaskPipeline || len(p.Phases.TranslationIDs) == 0 {
		return p
	}
	if len(kept.Phases.TranslationIDs) == 0 {
		return kept
	}
	ids := slices.Concat(kept.Phases.TranslationIDs, p.Phases.TranslationIDs)
	slices.Sort(ids)
	p.Phases.TranslationIDs = slices.Compact(ids)
	return p
}

// inTestOrg reports whether tenantID is a test organization, whose runs wait
// for the next month. A failed read says no: only the label's words differ.
func inTestOrg(ctx context.Context, q db.Querier, tenantID int64) bool {
	testOf, err := q.GetTenantTestOf(ctx, tenantID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		logging.Warn(ctx, err, "failed to check for a test organization", "job-run-wait-test-org-failed")
	}
	return testOf != nil
}

// keepWaitingRun ends p's run as waiting: the job reads as waiting and p is
// kept as the run to go on with, in one write. A job runs one run at a time
// and the sweep leaves the kept run of a running job alone, so nothing
// changes the kept run between the read and the write.
func keepWaitingRun(ctx context.Context, q db.Querier, taskType string, p PipelinePayload, phase string) error {
	p.Waited = true
	keptType, kept, ok, err := keptRun(ctx, q, p.JobID, p.TenantID)
	if err != nil {
		return err
	}
	if ok {
		p = withKeptRows(keptType, kept, taskType, p)
	}
	payload, err := json.Marshal(p)
	if err != nil {
		return fmt.Errorf("encode the waiting run: %w", err)
	}
	st, err := pipeline.LoadRunState(q, p.JobID)
	if err != nil {
		logging.Warn(ctx, err, "failed to read the progress of a waiting run", "job-run-wait-state-failed", logging.JobID(p.JobID))
	}
	n, err := q.StartJobWait(ctx, db.StartJobWaitParams{
		JobID: p.JobID, TenantID: p.TenantID, TaskType: taskType, Payload: payload,
		CurrentStep: pipeline.WaitingStepLabel(phase, st, inTestOrg(ctx, q, p.TenantID)),
	})
	if err != nil {
		return fmt.Errorf("keep the waiting run: %w", err)
	}
	if n == 0 {
		return fmt.Errorf("keep the waiting run: job %d is not in organization %d", p.JobID, p.TenantID)
	}
	logging.Info(ctx, "job run waits for the plan's allowance", "job-run-waits", logging.JobID(p.JobID))
	return nil
}

// PipelineNextDay keeps the rest of a pre-translation that ran in a request
// and used up today's allowance: the queue runs it when the plan has room.
func (e *Enqueuer) PipelineNextDay(ctx context.Context, fileID int64, sourceLang, targetLang string, jobID, tenantID int64, phases pipeline.TranslatePhases, triggeredBy *int64) error {
	return keepWaitingRun(ctx, e.queries, TaskPipeline, PipelinePayload{
		FileID: fileID, SourceLanguage: sourceLang, TargetLanguage: targetLang,
		JobID: jobID, TenantID: tenantID, Phases: phases, TriggeredBy: triggeredBy,
	}, pipeline.PhaseNoun(phases))
}

// AIStepNextDay is PipelineNextDay for an AI step; reviewed is
// pipeline.AIStepResult.Reviewed of the part that ran.
func (e *Enqueuer) AIStepNextDay(ctx context.Context, jobID, tenantID int64, triggeredBy *int64, reviewed pipeline.Reviewed) error {
	return keepWaitingRun(ctx, e.queries, TaskAIStep, PipelinePayload{
		JobID: jobID, TenantID: tenantID, TriggeredBy: triggeredBy, Reviewed: reviewed,
	}, pipeline.PhaseQEAPE)
}

// AIStepReviewed is how far the AI step kept for a job got; the zero value
// when none is kept.
func (e *Enqueuer) AIStepReviewed(ctx context.Context, jobID, tenantID int64) (pipeline.Reviewed, error) {
	taskType, p, ok, err := keptRun(ctx, e.queries, jobID, tenantID)
	if err != nil || !ok || taskType != TaskAIStep {
		return pipeline.Reviewed{}, err
	}
	return p.Reviewed, nil
}

// Rest ends a run that finished in a request, as restJob does.
func (e *Enqueuer) Rest(ctx context.Context, tenantID, jobID int64, step string, aiStepDone bool) error {
	return restJob(ctx, e.queries, tenantID, jobID, step, aiStepDone)
}

// restJob ends a run that finished, in one write. An AI step that finished
// (aiStepDone) takes the AI step kept for the job with it: the kept one has
// nothing left to go on with. A job that still has a kept run reads as
// waiting, since that run has not run; any other job rests under step.
func restJob(ctx context.Context, q db.Querier, tenantID, jobID int64, step string, aiStepDone bool) error {
	done := ""
	if aiStepDone {
		done = TaskAIStep
	}
	if _, err := q.RestJob(ctx, db.RestJobParams{
		ID: jobID, TenantID: tenantID, Step: step,
		WaitingStep: pipeline.WaitingStepLabel("", pipeline.RunState{}, inTestOrg(ctx, q, tenantID)), DoneTaskType: done,
	}); err != nil {
		return fmt.Errorf("end the run: %w", err)
	}
	return nil
}

// waitForNextDay ends a run that used up today's allowance. The job is no
// longer running, so its project's auto analysis goes on; a request from the
// portal still counts it as running, so nothing is sent to its customer yet.
func (h *Handler) waitForNextDay(ctx context.Context, taskType string, p PipelinePayload, fileID int64, phase string) error {
	if p.JobID == 0 || h.queries == nil {
		return h.failRun(ctx, p, fileID, phase, pipeline.Permanent(errors.New("today's allowance of the plan is used, and this run has no job to wait in")))
	}
	dbCtx, cancel := freshDBContext()
	defer cancel()
	if err := keepWaitingRun(dbCtx, h.queries, taskType, p, phase); err != nil {
		return h.failRun(ctx, p, fileID, phase, err)
	}
	h.maybeAutoAnalyzeProject(ctx, fileID, p.TenantID)
	return nil
}
