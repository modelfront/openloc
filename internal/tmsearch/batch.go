package tmsearch

import (
	"context"
	"fmt"
	"slices"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
)

// batchScope is which outbox rows a batch drains, and how.
type batchScope struct {
	// tmIDs limits the batch to these TMs' rows queued up to throughSeq; nil
	// is the global drain, every TM.
	tmIDs      []int64
	throughSeq int64
	// skipIfBusy: with tmIDs, drain nothing while another drain holds one of
	// them, instead of waiting for it.
	skipIfBusy bool
}

// claimBatch reads the next queued rows of scope that this transaction alone
// may write: it holds the lock of every TM among them. full is true when a
// whole batch was read; held when skipIfBusy found another drain holding one
// of the TMs.
func (ix *Indexer) claimBatch(ctx context.Context, tx pgx.Tx, q *db.Queries, scope batchScope) (rows []db.TmIndexOutbox, full, held bool, err error) {
	if len(scope.tmIDs) > 0 {
		// The TMs are known: lock them before reading, so no other drainer
		// writes the rows read here.
		free, err := lockTMs(ctx, tx, scope.tmIDs, scope.skipIfBusy)
		if err != nil || !free {
			return nil, false, !free && err == nil, err
		}
		rows, err := q.ListTMIndexOutboxBatchForTMs(ctx, db.ListTMIndexOutboxBatchForTMsParams{
			TmIds: scope.tmIDs, ThroughSeq: scope.throughSeq, MaxAttempts: maxAttempts, BatchLimit: drainBatch,
		})
		if err != nil {
			return nil, false, false, fmt.Errorf("read the outbox: %w", err)
		}
		return rows, len(rows) == drainBatch, false, nil
	}
	rows, err = q.ListTMIndexOutboxBatch(ctx, db.ListTMIndexOutboxBatchParams{MaxAttempts: maxAttempts, BatchLimit: drainBatch})
	if err != nil {
		return nil, false, false, fmt.Errorf("read the outbox: %w", err)
	}
	if len(rows) == 0 {
		return nil, false, false, nil
	}
	full = len(rows) == drainBatch
	if _, err := lockTMs(ctx, tx, tmsOf(rows), false); err != nil {
		return nil, false, false, err
	}
	// A drainer of these TMs may have written some of the rows while this
	// one waited for the locks; those are no longer queued.
	left, err := q.ListTMIndexOutboxQueued(ctx, seqsOf(rows))
	if err != nil {
		return nil, false, false, fmt.Errorf("re-read the outbox: %w", err)
	}
	queued := make(map[int64]bool, len(left))
	for _, seq := range left {
		queued[seq] = true
	}
	rows = slices.DeleteFunc(rows, func(r db.TmIndexOutbox) bool { return !queued[r.Seq] })
	return rows, full, false, nil
}

// lockTMs takes the transaction-scoped drain lock of every TM in tmIDs, in
// one statement and in key order, so concurrent drains never deadlock. With
// try it waits for none and reports false when a drain holds one. The
// second key is an int4: ids past it share a lock, which only serializes a
// little more.
func lockTMs(ctx context.Context, tx pgx.Tx, tmIDs []int64, try bool) (bool, error) {
	keys := make([]int32, 0, len(tmIDs))
	for _, id := range tmIDs {
		keys = append(keys, int32(id%2147483647))
	}
	slices.Sort(keys)
	keys = slices.Compact(keys)
	if try {
		var free bool
		if err := tx.QueryRow(ctx, "SELECT bool_and(pg_try_advisory_xact_lock($1, k)) FROM unnest($2::int[]) AS k", lockClass, keys).Scan(&free); err != nil {
			return false, fmt.Errorf("try the drain locks of %d TMs: %w", len(keys), err)
		}
		return free, nil
	}
	if _, err := tx.Exec(ctx, "SELECT pg_advisory_xact_lock($1, k) FROM unnest($2::int[]) AS k", lockClass, keys); err != nil {
		return false, fmt.Errorf("take the drain locks of %d TMs: %w", len(keys), err)
	}
	return true, nil
}

func tmsOf(rows []db.TmIndexOutbox) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.TmID)
	}
	return out
}

func seqsOf(rows []db.TmIndexOutbox) []int64 {
	out := make([]int64, 0, len(rows))
	for _, r := range rows {
		out = append(out, r.Seq)
	}
	return out
}
