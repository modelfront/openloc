package worker

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
)

// TaskWaitSweep is the asynq task type of the sweep that starts waiting runs
// again. Producer: asynq.Scheduler in cmd/server/main.go. Consumer:
// WaitSweeper.HandleSweep.
const TaskWaitSweep = "scheduler:job-wait-sweep"

// NewWaitSweepTask returns the task the scheduler enqueues. No payload.
func NewWaitSweepTask() *asynq.Task { return asynq.NewTask(TaskWaitSweep, nil) }

// waitSweepBatch is the most waiting runs of one organization a sweep starts.
// The first ones to run use the day's allowance, so starting more at once
// only gets them refused again.
const waitSweepBatch = 50

// WaitSweeper puts the runs that wait for their plan's allowance back in the
// queue once the plan has room: a new UTC day, a bigger allowance, or a plan
// that is no longer past its words.
type WaitSweeper struct {
	pool      *pgxpool.Pool
	queries   db.Querier
	allowance planlimit.Allowance
	enqueuer  *Enqueuer
}

func NewWaitSweeper(pool *pgxpool.Pool, queries db.Querier, allowance planlimit.Allowance, enqueuer *Enqueuer) *WaitSweeper {
	return &WaitSweeper{pool: pool, queries: queries, allowance: allowance, enqueuer: enqueuer}
}

func (s *WaitSweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskWaitSweep, s.HandleSweep)
}

// HandleSweep goes on after one organization's failure; every failure is
// returned, so the run is reported.
func (s *WaitSweeper) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	tenants, err := s.queries.ListJobWaitTenants(ctx)
	if err != nil {
		return fmt.Errorf("list the organizations with waiting runs: %w", err)
	}
	var failed []error
	for _, tenantID := range tenants {
		if err := s.sweepTenant(ctx, tenantID); err != nil {
			err = fmt.Errorf("organization %d: %w", tenantID, err)
			logging.Warn(ctx, err, "could not start an organization's waiting runs", "job-wait-sweep-failed", logging.TaskType(TaskWaitSweep))
			failed = append(failed, err)
		}
	}
	return errors.Join(failed...)
}

// sweepTenant starts the longest-waiting runs of tenantID when its plan has
// room today.
func (s *WaitSweeper) sweepTenant(ctx context.Context, tenantID int64) error {
	_, room, err := planlimit.RoomToday(ctx, s.allowance, tenantID)
	if err != nil || !room {
		return err
	}
	jobs, err := s.queries.ListJobWaits(ctx, db.ListJobWaitsParams{TenantID: tenantID, MaxRows: waitSweepBatch})
	if err != nil {
		return fmt.Errorf("list the waiting runs: %w", err)
	}
	var failed []error
	for _, jobID := range jobs {
		if err := s.start(ctx, tenantID, jobID); err != nil {
			failed = append(failed, fmt.Errorf("job %d: %w", jobID, err))
		}
	}
	return errors.Join(failed...)
}

// start puts one waiting job's kept run in the queue: the job reads as
// queued, or neither happens when the queue refuses the run. A job that runs
// right now keeps its kept run. Any other job cannot start its kept run (its
// project is archived or deleted): it loses the kept run, and reads as
// stopped if it still waited.
func (s *WaitSweeper) start(ctx context.Context, tenantID, jobID int64) error {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return fmt.Errorf("begin: %w", err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // no-op after Commit
	q := db.New(tx)
	wait, err := q.TakeJobWait(ctx, db.TakeJobWaitParams{JobID: jobID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("take the waiting run: %w", err)
	}
	var p PipelinePayload
	if err := json.Unmarshal(wait.Payload, &p); err != nil {
		return fmt.Errorf("decode the waiting run: %w", err)
	}
	queued, err := q.QueueWaitingJob(ctx, db.QueueWaitingJobParams{
		ID: jobID, TenantID: tenantID, CurrentStep: queuedStepLabel(wait.TaskType), Waiting: pipeline.WaitingStepPrefix,
	})
	if err != nil {
		return fmt.Errorf("queue the waiting job: %w", err)
	}
	if queued == 0 {
		job, err := q.GetJob(ctx, jobID)
		if err != nil {
			return fmt.Errorf("read the job: %w", err)
		}
		if pipeline.IsPipelineRunning(job.Status, job.CurrentStep) {
			return nil
		}
		if err := q.EndJobWait(ctx, db.EndJobWaitParams{
			ID: jobID, CurrentStep: pipeline.StoppedStepLabel(waitPhase(wait.TaskType, p), pipeline.RunState{}), Waiting: pipeline.WaitingStepPrefix,
		}); err != nil {
			return fmt.Errorf("end the job's wait: %w", err)
		}
		logging.Info(ctx, "job no longer waits for the plan's allowance", "job-run-wait-over", logging.JobID(jobID))
		return tx.Commit(ctx)
	}
	taskID, err := s.enqueuer.enqueueWaited(wait.TaskType, p, wait.CreatedAt.Time)
	if err != nil {
		return err
	}
	if err := tx.Commit(ctx); err != nil {
		return fmt.Errorf("commit: %w", err)
	}
	// Best effort and outside the transaction: a failed write here must not
	// undo a run that is already in the queue.
	if wait.TaskType != TaskAIStep {
		if err := s.queries.SetJobAsynqTaskID(ctx, db.SetJobAsynqTaskIDParams{ID: jobID, AsynqTaskID: &taskID}); err != nil {
			logging.Warn(ctx, err, "could not store the asynq task id", "worker-asynq-id-store-failed", logging.JobID(jobID))
		}
	}
	logging.Info(ctx, "waiting job run queued again", "job-run-wait-queued", logging.JobID(jobID))
	return nil
}

// waitPhase is the phase name of the run a job waited with.
func waitPhase(taskType string, p PipelinePayload) string {
	if taskType == TaskAIStep {
		return pipeline.PhaseQEAPE
	}
	return pipeline.PhaseNoun(p.Phases)
}

// enqueueWaited puts a run that waited back in the queue as it was kept, and
// returns its task id. It writes nothing to the job: the caller holds the
// job's row. The id names the wait, so one wait is queued once even when the
// caller's write fails after this and the sweep comes again.
func (e *Enqueuer) enqueueWaited(taskType string, p PipelinePayload, waitingSince time.Time) (string, error) {
	task, err := NewPipelineTask(taskType, p)
	if err != nil {
		return "", fmt.Errorf("create task: %w", err)
	}
	id := fmt.Sprintf("job-wait:%d:%d", p.JobID, waitingSince.UnixMicro())
	if _, err := e.client.Enqueue(task, append(e.taskOptions(taskType), asynq.TaskID(id))...); err != nil && !errors.Is(err, asynq.ErrTaskIDConflict) {
		return "", fmt.Errorf("enqueue task: %w", err)
	}
	return id, nil
}
