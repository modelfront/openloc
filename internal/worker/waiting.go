package worker

import "errors"

// ErrWaiting marks a task that found a resource busy (a spool slot of the
// pod) and did nothing: asynq retries it on the usual delay, but the retry
// does not count as one of its attempts, so a long wait never uses up
// MaxRetry. Wrap it: fmt.Errorf("…: %w", worker.ErrWaiting).
var ErrWaiting = errors.New("waiting for a busy resource")

// IsFailure is asynq's Config.IsFailure: every error but ErrWaiting counts.
func IsFailure(err error) bool {
	return err != nil && !errors.Is(err, ErrWaiting)
}
