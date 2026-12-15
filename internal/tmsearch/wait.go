package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// IndexWait bounds how long a job waits for the index to take the changes of
// its TMs; past it the job fails instead of searching a half-filled index.
const IndexWait = 60 * time.Second

const (
	// readyPoll is how often a wait looks again while the index is being
	// built.
	readyPoll = time.Second
	// diagnosticTimeout bounds the count a failed wait logs.
	diagnosticTimeout = 2 * time.Second
)

var (
	// errWaitTimeout: the TMs' changes did not reach the index in time.
	errWaitTimeout = errors.New("the TM index did not take the latest changes in time")
	// errStillBuilding: the first backfill was still filling the index.
	errStillBuilding = errors.New("the TM index is still being built")
)

// WaitIndexed returns once the index is ready and holds, searchable, every
// change to the TMs tmIDs queued before the call: a TMX import followed at
// once by pre-translation never searches a half-filled index. It drains those
// changes itself, ahead of anything else queued, so another tenant's backlog
// never holds it up; changes queued after the call do not either, nor do
// parked rows (the metrics and `server tm-index-check` report those).
// Elasticsearch unreachable, an index still being built, or the wait running
// out is an UnavailableError. Callers pass TM ids they resolved
// tenant-scoped.
func (ix *Indexer) WaitIndexed(ctx context.Context, tmIDs []int64) error {
	return ix.waitIndexed(ctx, tmIDs, IndexWait)
}

func (ix *Indexer) waitIndexed(ctx context.Context, tmIDs []int64, limit time.Duration) error {
	if len(tmIDs) == 0 {
		return nil
	}
	started := time.Now()
	ctx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	through, err := ix.q.MaxTMIndexOutboxSeq(ctx)
	if err != nil {
		return fmt.Errorf("read the outbox: %w", err)
	}
	if err := ix.waitReady(ctx); err != nil {
		return ix.waitFailed(ctx, err, started, tmIDs, through)
	}
	drained := 0
	// through 0: nothing was queued at all when the wait began.
	for through > 0 {
		res, more, err := ix.drainBatch(ctx, batchScope{tmIDs: tmIDs, throughSeq: through})
		drained += res.Written + res.Rejected
		if errors.Is(err, errIndexBusy) {
			// An overloaded index takes the batch again after the process's
			// shared pause; the wait's own deadline bounds the retries.
			select {
			case <-ctx.Done():
				return ix.waitFailed(ctx, ctx.Err(), started, tmIDs, through)
			case <-time.After(ix.es.retryPause()):
			}
			continue
		}
		if err != nil {
			return ix.waitFailed(ctx, err, started, tmIDs, through)
		}
		if !more {
			break
		}
	}
	// The global drain's last writes become searchable at its own refresh;
	// make everything up to now searchable for this job.
	if err := settle(ctx, ix.q, ix.es.Refresh, tmIDs); err != nil {
		return ix.waitFailed(ctx, err, started, tmIDs, through)
	}
	if drained > 0 {
		logging.Info(ctx, "indexed the job's queued TM changes before searching", "tm-index-wait",
			logging.Duration(time.Since(started)), logging.Count(drained))
	}
	return nil
}

// waitReady returns once the alias names an index of this database: at once
// normally, after the first backfill on a new install.
func (ix *Indexer) waitReady(ctx context.Context) error {
	for {
		ready, err := ix.ready(ctx)
		if err != nil || ready {
			return err
		}
		select {
		case <-ctx.Done():
			return errStillBuilding
		case <-time.After(readyPoll):
		}
	}
}

// waitFailed logs a wait that could not finish and turns it into the
// unavailable answer.
func (ix *Indexer) waitFailed(ctx context.Context, cause error, started time.Time, tmIDs []int64, through int64) error {
	if errors.Is(cause, context.DeadlineExceeded) {
		cause = errWaitTimeout
	}
	countCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), diagnosticTimeout)
	defer cancel()
	pending, err := ix.q.CountTMIndexOutboxPending(countCtx, db.CountTMIndexOutboxPendingParams{
		TmIds: tmIDs, ThroughSeq: through, MaxAttempts: maxAttempts,
	})
	if err != nil {
		pending = -1
	}
	logging.Error(ctx, cause, "the TM index could not take the job's changes", "tm-index-wait-failed",
		logging.Duration(time.Since(started)), logging.Count(int(pending)))
	return Unavailable(cause)
}
