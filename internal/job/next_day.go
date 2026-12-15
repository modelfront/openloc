package job

import (
	"context"
	"errors"
	"time"

	"openloc/internal/logging"
	"openloc/internal/pipeline"
)

// NextDayRunner keeps the rest of a run that used up today's allowance of
// the plan and marks its job as waiting; the queue runs the rest when the
// plan has room again. Satisfied by *worker.Enqueuer.
type NextDayRunner interface {
	PipelineNextDay(ctx context.Context, fileID int64, sourceLang, targetLang string, jobID, tenantID int64, phases pipeline.TranslatePhases, triggeredBy *int64) error
	AIStepNextDay(ctx context.Context, jobID, tenantID int64, triggeredBy *int64, reviewed pipeline.Reviewed) error
	// AIStepReviewed is how far the AI step kept for a job got.
	AIStepReviewed(ctx context.Context, jobID, tenantID int64) (pipeline.Reviewed, error)
	// Rest ends a run that finished: a job that still has a kept run reads
	// as waiting, any other job rests under step. An AI step that finished
	// (aiStepDone) takes the AI step kept for the job with it.
	Rest(ctx context.Context, tenantID, jobID int64, step string, aiStepDone bool) error
}

// waitForNextDay ends a run that ran in the request and used up today's
// allowance of the plan: keep hands what is left to the queue. What the run
// filled stays. A server with no queue cannot wait, so the run fails.
func (s *Service) waitForNextDay(keep func(NextDayRunner) error) error {
	q, ok := s.enqueuer.(NextDayRunner)
	if !ok {
		return errors.New("today's allowance of the plan is used, and this server has no queue to run the rest")
	}
	return keep(q)
}

// rest ends a run that finished in the request. A server with no queue keeps
// no runs, so its job rests under step.
func (s *Service) rest(ctx context.Context, tenantID, jobID int64, step string, aiStepDone bool) {
	q, ok := s.enqueuer.(NextDayRunner)
	if !ok {
		s.setJobStatus(jobID, "in_progress", step)
		return
	}
	dbCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := q.Rest(dbCtx, tenantID, jobID, step, aiStepDone); err != nil {
		logging.Error(ctx, err, "job status update failed", "job-status-update-failed", logging.JobID(jobID), logging.Status("in_progress"))
	}
}
