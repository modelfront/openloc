package attachbatch

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/logging"
)

// TaskRun runs one batch. Producer: Create and the sweep. Consumer: Handle.
const TaskRun = "attach-batch:run"

// TaskSweep queues batches whose run was lost, closes batches left open for a
// day and removes old finished ones.
const TaskSweep = "scheduler:attach-batch-sweep"

// TaskEnqueuer is the slice of the worker's enqueuer a producer needs. A batch
// of 100 files runs for minutes, so it goes to the long-task queue.
type TaskEnqueuer interface {
	EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error
}

// runTimeout bounds one run. It is also how long a queued run keeps a second
// enqueue for the same batch out.
const runTimeout = 2 * time.Hour

const abandonedError = "The batch stopped before this file was added. Attach the file again."

type payload struct {
	BatchID  int64 `json:"batch_id"`
	TenantID int64 `json:"tenant_id"`
}

// Enqueue queues the run of batchID. A second enqueue within runTimeout of
// the first is dropped, so a queued run never gets a twin.
func Enqueue(q TaskEnqueuer, tenantID, batchID int64) error {
	body, err := json.Marshal(payload{BatchID: batchID, TenantID: tenantID})
	if err != nil {
		return err
	}
	err = q.EnqueueLongTask(asynq.NewTask(TaskRun, body),
		asynq.Unique(runTimeout),
		asynq.MaxRetry(5),
		asynq.Timeout(runTimeout),
	)
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// NewSweepTask returns the task the scheduler enqueues. No payload.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// RegisterHandlers wires the run and the sweep onto the shared asynq mux.
func (s *Service) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskRun, s.Handle)
	mux.HandleFunc(TaskSweep, s.HandleSweep)
}

// Handle is the asynq handler for TaskRun. A failure is returned so asynq
// retries; the next attempt continues with the files still open.
func (s *Service) Handle(ctx context.Context, t *asynq.Task) error {
	var pl payload
	if err := json.Unmarshal(t.Payload(), &pl); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	if pl.BatchID <= 0 || pl.TenantID <= 0 {
		return fmt.Errorf("%w: attach batch payload without batch or tenant", asynq.SkipRetry)
	}
	return s.Run(ctx, pl.TenantID, pl.BatchID)
}

// HandleSweep closes batches open for a day, queues the open ones no run
// touched for 15 minutes, deletes batches finished 30 days ago, and removes
// the Flare packages nobody imported.
func (s *Service) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	// The Flare package sweep never stops the batch sweep below: its error is
	// returned once the batches are closed and queued, so the task still
	// fails and is reported.
	pkgErr := s.sweepDiscardedPackages(ctx)
	if _, err := s.q.FailAbandonedAttachBatchFiles(ctx, abandonedError); err != nil {
		return fmt.Errorf("fail abandoned attach batch files: %w", err)
	}
	if _, err := s.q.FailAbandonedAttachBatches(ctx, "stopped before it finished"); err != nil {
		return fmt.Errorf("fail abandoned attach batches: %w", err)
	}
	if s.queue != nil {
		stale, err := s.q.ListStaleAttachBatches(ctx)
		if err != nil {
			return fmt.Errorf("list stale attach batches: %w", err)
		}
		for _, b := range stale {
			if err := Enqueue(s.queue, b.TenantID, b.ID); err != nil {
				return fmt.Errorf("enqueue attach batch: %w", err)
			}
		}
	}
	for {
		n, err := s.q.DeleteFinishedAttachBatches(ctx)
		if err != nil {
			return fmt.Errorf("delete finished attach batches: %w", err)
		}
		if n == 0 {
			return pkgErr
		}
		logging.Info(ctx, "old attach batches removed", "attach-batch-purged", logging.Count(int(n)))
	}
}
