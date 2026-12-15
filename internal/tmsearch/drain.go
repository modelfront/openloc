package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// TaskDrain is the drain's task type.
const TaskDrain = "tm:index-drain"

// TaskBackfill is the backfill's task type. It carries the mapping version:
// during a rolling deploy a worker of the previous binary would fill the new
// index with documents of its own mapping, and a task type it does not know
// is one it never runs.
var TaskBackfill = fmt.Sprintf("tm:index-backfill-v%d", schemaVersion)

const (
	// drainBatch is how many outbox rows one bulk carries.
	drainBatch = 1000
	// lockClass is the first key of the drain's advisory locks: the global
	// runner's (key 0) and each TM's (key = TM id). An arbitrary constant,
	// unique among the app's two-key advisory locks.
	lockClass int32 = 0x746d6964 // "tmid"
	// lagWarnSeconds: a drain that finds changes older than this says so.
	lagWarnSeconds = 60
	// unlockTimeout bounds letting the runner's lock go.
	unlockTimeout = 5 * time.Second
)

// NewDrainTask builds the drain task. Unique for a few seconds: a burst of
// writes queues one drain. It never retries; the next notice or the
// scheduler's minute sweep runs it again, and the outbox loses nothing.
func NewDrainTask() *asynq.Task { return asynq.NewTask(TaskDrain, nil) }

// DrainTaskOptions are the options every drain enqueue uses.
func DrainTaskOptions() []asynq.Option {
	return []asynq.Option{asynq.Unique(drainUnique), asynq.MaxRetry(0)}
}

// RegisterHandlers wires the drain and the backfill onto the worker mux.
func (ix *Indexer) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskDrain, ix.handleDrain)
	mux.HandleFunc(TaskBackfill, ix.handleBackfill)
}

// handleDrain makes sure the index exists, then drains. A failure is logged
// loudly and left to the next run: the rows stay queued.
func (ix *Indexer) handleDrain(ctx context.Context, _ *asynq.Task) error {
	if _, err := ix.es.Ping(ctx); err != nil {
		logging.Error(ctx, err, "TM index drain could not reach Elasticsearch; the changes stay queued", "tm-index-drain-failed")
		return nil
	}
	if err := ix.EnsureAndBackfill(ctx); err != nil {
		logging.Error(ctx, err, "TM index drain could not reach the index", "tm-index-drain-failed")
		return nil
	}
	if _, err := ix.Drain(ctx); err != nil {
		logging.Error(ctx, err, "TM index drain failed; the changes stay queued", "tm-index-drain-failed")
	}
	return nil
}

// DrainResult counts what one Drain did.
type DrainResult struct {
	Written, Rejected int
}

func (r *DrainResult) add(o DrainResult) {
	r.Written += o.Written
	r.Rejected += o.Rejected
}

// Drain moves the whole outbox into the index, batch by batch, until it is
// empty. One drain runs at a time across replicas: another one returns at
// once, since the running one loops until the outbox is empty and looks again
// after it lets go. A row the index rejects is counted against its attempts
// and parked at maxAttempts; an overloaded index, a transport failure or a
// shard error stops the drain with the rows still queued.
func (ix *Indexer) Drain(ctx context.Context) (DrainResult, error) {
	var total DrainResult
	var lastSeq int64
	// A change queued after the last empty read but before the lock was let
	// go has no drain coming for it: one more pass takes it. Two passes at
	// most: rows that cannot be drained now (no index yet) end the call.
	for pass := 0; pass < 2; pass++ {
		ran, err := ix.asRunner(ctx, func() error {
			settled := time.Now()
			for {
				res, more, err := ix.drainBatch(ctx, batchScope{})
				total.add(res.DrainResult)
				lastSeq = max(lastSeq, res.lastSeq)
				if err != nil {
					return err
				}
				if !more {
					return ix.settleAll(ctx)
				}
				// A long drain lets its written rows go about as often as the
				// index refreshes by itself, so they never pile up.
				if time.Since(settled) >= refreshGap {
					if err := ix.settleAll(ctx); err != nil {
						return err
					}
					settled = time.Now()
				}
			}
		})
		if !ran || err != nil {
			return total, err
		}
		pending, err := ix.q.HasTMIndexOutboxPending(ctx, db.HasTMIndexOutboxPendingParams{AfterSeq: lastSeq, MaxAttempts: maxAttempts})
		if err != nil || !pending {
			return total, err
		}
	}
	return total, nil
}

// asRunner runs fn holding the drain runner's session lock and reports
// whether it did; false when another drain holds it.
func (ix *Indexer) asRunner(ctx context.Context, fn func() error) (ran bool, err error) {
	conn, err := ix.pool.Acquire(ctx)
	if err != nil {
		return false, fmt.Errorf("drain connection: %w", err)
	}
	defer conn.Release()
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1, 0)", lockClass).Scan(&ran); err != nil {
		// The lock may have been taken before the answer was lost.
		ix.closeHolding(ctx, conn.Conn())
		return false, fmt.Errorf("take the drain lock: %w", err)
	}
	if !ran {
		return false, nil
	}
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		defer cancel()
		if _, uerr := conn.Exec(unlockCtx, "SELECT pg_advisory_unlock($1, 0)", lockClass); uerr != nil {
			ix.closeHolding(ctx, conn.Conn())
		}
	}()
	return true, fn()
}

// closeHolding closes a connection that may still hold the runner's lock,
// instead of returning it to the pool: closing it lets the lock go.
func (ix *Indexer) closeHolding(ctx context.Context, conn *pgx.Conn) {
	closeCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
	defer cancel()
	if err := conn.Close(closeCtx); err != nil {
		logging.Warn(ctx, err, "closing the drain connection failed", "tm-index-drain-unlock-failed")
	}
}

// batchResult is one batch's counts and the newest outbox row it read;
// tmsHeld when skipIfBusy found another drain holding one of the TMs.
type batchResult struct {
	DrainResult
	lastSeq int64
	tmsHeld bool
}

// drainBatch drains one batch of scope in one transaction. Every TM it
// writes is locked first, so two drains never write the same entry at once,
// and a drainer only writes rows it read under those locks; each writes the
// entries as they are now. more is true while a full batch was read. Rows
// the index took are marked written and stay until a refresh makes them
// searchable (settle), so an empty outbox means "searchable". An overloaded
// index gives errIndexBusy, with what it did take committed.
func (ix *Indexer) drainBatch(ctx context.Context, scope batchScope) (res batchResult, more bool, err error) {
	busy := false
	err = pgx.BeginFunc(ctx, ix.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		rows, full, tmsHeld, err := ix.claimBatch(ctx, tx, q, scope)
		more, res.tmsHeld = full, tmsHeld
		if err != nil || len(rows) == 0 {
			return err
		}
		res.lastSeq = rows[len(rows)-1].Seq
		if age := time.Since(rows[0].CreatedAt.Time); age > lagWarnSeconds*time.Second {
			logging.Warn(ctx, nil, "TM index is behind", "tm-index-drain-lag", logging.Duration(age))
		}
		ops, seqsOf, err := ix.opsFor(ctx, q, rows)
		if err != nil {
			return err
		}
		// Resolved after the rows are read: a rebuild that starts in between
		// reads those rows' new state itself.
		st, err := ix.es.state(ctx)
		if err != nil {
			return err
		}
		targets := st.writeTargets()
		if len(targets) == 0 {
			more = false // Ensure creates the index; until then the rows wait
			return nil
		}
		if ix.es.busyFor() > 0 {
			busy = true // a drainer met an overload a moment ago: send nothing yet
			return nil
		}
		gen := ix.es.overloadGen()
		outcomes, err := ix.es.bulk(ctx, targets, ops, bulkLatest)
		if err != nil {
			var re *ResponseError
			if errors.As(err, &re) && slices.Contains(retryStatuses, re.Status) {
				ix.es.markBusy()
				return fmt.Errorf("%w: %w", errIndexBusy, err)
			}
			return err
		}
		var done, rejected []int64
		for i, o := range outcomes {
			switch o {
			case outcomeOK:
				done = append(done, seqsOf[i]...)
			case outcomeRejected:
				rejected = append(rejected, seqsOf[i]...)
				logging.Warn(ctx, nil, "TM index rejected an entry", "tm-index-item-rejected",
					logging.TMID(opTM(ops[i])), logging.Label("tm_entry_id", strconv.FormatInt(opID(ops[i]), 10)))
			case outcomeRetry:
				busy = true // the row stays queued as it is
			}
		}
		if busy {
			ix.es.markBusy()
		} else {
			ix.es.markOK(gen)
		}
		if err := q.MarkTMIndexOutboxWritten(ctx, done); err != nil {
			return fmt.Errorf("mark drained rows written: %w", err)
		}
		if err := q.BumpTMIndexOutboxAttempts(ctx, rejected); err != nil {
			return fmt.Errorf("count rejected rows: %w", err)
		}
		res.DrainResult = DrainResult{Written: len(done), Rejected: len(rejected)}
		return nil
	})
	if errors.Is(err, errIndexBusy) {
		return batchResult{}, false, err
	}
	if err == nil && busy {
		// What the index took is committed; the rest waits for the next try.
		return res, false, errIndexBusy
	}
	return res, more, err
}

// errIndexBusy: the index turned a bulk or some of its items away for
// overload, now or a moment ago (overload).
var errIndexBusy = errors.New("elasticsearch could not take every change now")

// opsFor turns outbox rows into index ops that write each entry as it is
// now. An entry that exists is indexed under its current TM whatever its
// rows say, the delete under a TM it moved away from included: the index
// has one shard, so that delete would remove the document of its new TM. An
// entry that is gone is deleted under every TM its rows name. seqsOf[i] are
// the outbox rows op i settles.
func (ix *Indexer) opsFor(ctx context.Context, q db.Querier, rows []db.TmIndexOutbox) ([]writeOp, [][]int64, error) {
	var ids []int64
	seen := map[int64]bool{}
	for _, r := range rows {
		if !seen[r.EntryID] {
			seen[r.EntryID] = true
			ids = append(ids, r.EntryID)
		}
	}
	found, err := q.ListTMIndexDocs(ctx, ids)
	if err != nil {
		return nil, nil, fmt.Errorf("read the entries to index: %w", err)
	}
	docs := make(map[int64]doc, len(found))
	for _, d := range found {
		docs[d.ID] = doc{ID: d.ID, TMID: d.TmID, TenantID: d.TenantID, SourceLang: d.SourceLanguage, TargetLang: d.TargetLanguage, SourceText: d.SourceText, TargetText: d.TargetText,
			Status: string(d.Status), ProjectID: d.ProjectID}
	}
	type key struct{ entry, tm int64 }
	opOf := map[key]int{}
	var ops []writeOp
	var seqsOf [][]int64
	for _, r := range rows {
		k, op := key{r.EntryID, 0}, deleteOp(r.EntryID, r.TmID)
		if d, ok := docs[r.EntryID]; ok {
			op = indexOp(d)
		} else {
			k.tm = r.TmID
		}
		i, ok := opOf[k]
		if !ok {
			i = len(ops)
			opOf[k] = i
			ops, seqsOf = append(ops, op), append(seqsOf, nil)
		}
		seqsOf[i] = append(seqsOf[i], r.Seq)
	}
	return ops, seqsOf, nil
}

func opID(o writeOp) int64 {
	if o.delete {
		return o.id
	}
	return o.doc.ID
}

func opTM(o writeOp) int64 {
	if o.delete {
		return o.tmID
	}
	return o.doc.TMID
}
