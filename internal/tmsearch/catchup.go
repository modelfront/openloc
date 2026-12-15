package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"math"
	"time"

	db "openloc/internal/database/sqlcgen"
)

// afterCatchUpBusy, when set by a test, runs each time a catch-up finds
// another drain holding one of its TMs; afterCatchUpState after each read of
// the TMs' queue.
var afterCatchUpBusy, afterCatchUpState func()

// catchUpWait bounds the indexing and waiting a lookup does before it
// searches. A var so a test can shorten it.
var catchUpWait = 3 * time.Second

const (
	// catchUpPoll and catchUpPollMax: a lookup looks again after 50 ms while
	// another drain holds one of its TMs, doubling up to 400 ms.
	catchUpPoll    = 50 * time.Millisecond
	catchUpPollMax = 400 * time.Millisecond
)

// errCatchUpHeld: another drain kept one of the TMs for the whole wait.
var errCatchUpHeld = errors.New("another drain kept the TM past the lookup's wait")

// CatchUp makes the changes queued for tmIDs searchable, when they are few,
// before a lookup searches: an editor's TM panel shows the segment confirmed
// a moment ago instead of caching a lookup that missed it. It indexes queued
// changes itself; changes another drain holds or has written but not yet
// made searchable it waits for. While it waits it holds no connection and no
// lock: it polls for a held TM and shares the process's refresh. A large
// backlog (a TMX import being indexed) is left to the drain. Callers pass TM
// ids they resolved tenant-scoped.
func (ix *Indexer) CatchUp(ctx context.Context, tmIDs []int64) error {
	if len(tmIDs) == 0 {
		return nil
	}
	parent := ctx
	ctx, cancel := context.WithTimeout(ctx, catchUpWait)
	defer cancel()
	poll := catchUpPoll
	for {
		st, err := ix.q.GetTMIndexOutboxCatchUpState(ctx, db.GetTMIndexOutboxCatchUpStateParams{
			TmIds: tmIDs, MaxAttempts: maxAttempts, UpTo: drainBatch + 1,
		})
		if err != nil {
			return fmt.Errorf("read the TMs' queued changes: %w", err)
		}
		if afterCatchUpState != nil {
			afterCatchUpState()
		}
		switch {
		case st.Queued > drainBatch:
			return nil
		case st.Queued == 0 && !st.Written:
			return nil
		case st.Queued == 0:
			return settle(ctx, ix.q, ix.es.refreshShared, tmIDs)
		}
		res, _, err := ix.drainBatch(ctx, batchScope{tmIDs: tmIDs, throughSeq: math.MaxInt64, skipIfBusy: true})
		if err != nil {
			return err
		}
		switch {
		case res.tmsHeld:
		case res.lastSeq == 0:
			// Another drain wrote the rows since the read: read again, and
			// wait for their refresh.
			continue
		case res.Written == 0:
			// Nothing the index took (no index yet, or it rejected the
			// rows): left to the drain, which spreads the retries out.
			return nil
		case res.Rejected > 0:
			return settle(ctx, ix.q, ix.es.refreshShared, tmIDs)
		default:
			continue
		}
		if afterCatchUpBusy != nil {
			afterCatchUpBusy()
		}
		select {
		case <-ctx.Done():
			if err := parent.Err(); err != nil {
				return err
			}
			return errCatchUpHeld
		case <-time.After(poll):
		}
		poll = min(2*poll, catchUpPollMax)
	}
}

// settle runs refresh, which makes every write the index took before it
// searchable, then deletes the outbox rows of tmIDs (nil: every TM) written
// before it started, a batch per statement.
func settle(ctx context.Context, q db.Querier, refresh func(context.Context) error, tmIDs []int64) error {
	before, err := q.TMIndexOutboxClock(ctx)
	if err != nil {
		return fmt.Errorf("read the database clock: %w", err)
	}
	if err := refresh(ctx); err != nil {
		return err
	}
	for {
		var n int64
		if tmIDs == nil {
			n, err = q.DeleteTMIndexOutboxWrittenBefore(ctx, db.DeleteTMIndexOutboxWrittenBeforeParams{Before: before, BatchLimit: drainBatch})
		} else {
			n, err = q.DeleteTMIndexOutboxWrittenBeforeForTMs(ctx, db.DeleteTMIndexOutboxWrittenBeforeForTMsParams{TmIds: tmIDs, Before: before, BatchLimit: drainBatch})
		}
		if err != nil {
			return fmt.Errorf("delete searchable outbox rows: %w", err)
		}
		if n < drainBatch {
			return nil
		}
	}
}

// settleAll settles every TM's written rows, when there are any.
func (ix *Indexer) settleAll(ctx context.Context) error {
	written, err := ix.q.HasTMIndexOutboxWritten(ctx)
	if err != nil {
		return fmt.Errorf("look for written outbox rows: %w", err)
	}
	if !written {
		return nil
	}
	return settle(ctx, ix.q, ix.es.Refresh, nil)
}
