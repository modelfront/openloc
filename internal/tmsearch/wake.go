package tmsearch

import (
	"context"
	"errors"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/logging"
)

// OutboxChannel is the Postgres channel the outbox triggers notify on.
const OutboxChannel = "tm_index_outbox"

// drainUnique is how long a queued drain absorbs further notices.
const drainUnique = 5 * time.Second

// Waker queues a drain when the outbox triggers notify, so a TM change reaches
// the index within seconds. It is a pglisten.Handler: Notify only flags the
// change, and its own goroutine enqueues, so the listener never blocks on
// Redis. A notice that arrives while a drain is already queued is enqueued
// again once that drain's uniqueness window has passed, so the newest change
// is never left for the minute sweep.
type Waker struct {
	enq  TaskEnqueuer
	kick chan struct{}
}

// NewWaker builds a waker; Run starts it.
func NewWaker(enq TaskEnqueuer) *Waker {
	return &Waker{enq: enq, kick: make(chan struct{}, 1)}
}

// Up queues a drain for anything committed while the listener was down.
func (w *Waker) Up() { w.flag() }

// Notify flags a change.
func (w *Waker) Notify(context.Context, string) { w.flag() }

// Down does nothing: the scheduler's minute sweep covers the gap.
func (w *Waker) Down() {}

func (w *Waker) flag() {
	select {
	case w.kick <- struct{}{}:
	default: // already flagged
	}
}

// Run enqueues a drain for each flag until ctx ends.
func (w *Waker) Run(ctx context.Context) {
	var retry <-chan time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-w.kick:
		case <-retry:
		}
		retry = nil
		err := w.enq.EnqueueTask(NewDrainTask(), DrainTaskOptions()...)
		switch {
		case errors.Is(err, asynq.ErrDuplicateTask):
			retry = time.After(drainUnique)
		case err != nil:
			logging.Warn(ctx, err, "queueing a TM index drain failed", "tm-index-drain-enqueue-failed")
			retry = time.After(drainUnique)
		}
	}
}
