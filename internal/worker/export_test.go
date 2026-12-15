package worker

import (
	"context"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
)

// WaitSweepBatch is waitSweepBatch for the external test package.
const WaitSweepBatch = waitSweepBatch

// EnqueueFunc is a queue client made of one function.
type EnqueueFunc func(*asynq.Task, ...asynq.Option) (*asynq.TaskInfo, error)

func (f EnqueueFunc) Enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	return f(task, opts...)
}

// NewEnqueuerForTest is an Enqueuer on a queue client the test supplies.
func NewEnqueuerForTest(client EnqueueFunc, q db.Querier, queue string) *Enqueuer {
	return &Enqueuer{client: client, queries: q, queue: QueueOrDefault(queue)}
}

// SetLastAttemptForTest pins isLastAttempt for the external test package,
// whose integration tests cannot build asynq's retry-count context. Call the
// returned func to restore it.
func SetLastAttemptForTest(last bool) (restore func()) {
	orig := isLastAttempt
	isLastAttempt = func(context.Context) bool { return last }
	return func() { isLastAttempt = orig }
}

// SetRetryForTest pins isRetry the same way: true makes the next delivery read
// as a retry of a failed attempt.
func SetRetryForTest(retry bool) (restore func()) {
	orig := isRetry
	isRetry = func(context.Context) bool { return retry }
	return func() { isRetry = orig }
}
