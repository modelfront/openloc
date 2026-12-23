package worker

import (
	"errors"
	"math/rand/v2"
	"time"

	"github.com/hibiken/asynq"
)

// ErrWaiting marks a task that found a resource busy (a spool slot of the
// pod) and did nothing: asynq retries it after RetryDelay, but the retry
// does not count as one of its attempts, so a long wait never uses up
// MaxRetry. A task already on its last attempt is the exception: asynq
// archives it on any error. Wrap it: fmt.Errorf("…: %w", worker.ErrWaiting).
var ErrWaiting = errors.New("waiting for a busy resource")

// IsFailure is asynq's Config.IsFailure: every error but ErrWaiting counts.
func IsFailure(err error) bool {
	return err != nil && !errors.Is(err, ErrWaiting)
}

// tenantLimitDelay is the shortest wait of a task over its tenant's limit; the
// longest is twice that. The spread keeps a tenant's waiting tasks from coming
// back together.
const tenantLimitDelay = 20 * time.Second

// RetryDelay is asynq's Config.RetryDelayFunc: 1, 2, then 4 minutes by the
// attempts used, and 20 to 40 seconds for a task over its tenant's limit.
func RetryDelay(retried int, err error, _ *asynq.Task) time.Duration {
	if errors.Is(err, ErrTenantLimit) {
		return tenantLimitDelay + rand.N(tenantLimitDelay)
	}
	return time.Duration(1<<uint(retried)) * time.Minute
}
