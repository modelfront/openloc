package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// backfillBatch is how many entries one backfill bulk carries. A var so a
// test can cross batches with few entries.
var backfillBatch int32 = 1000

const (
	// backfillLockKey keeps one backfill at a time across replicas and the
	// tm-reindex command. A session lock on its own connection: a crashed
	// process releases it with the connection.
	backfillLockKey int64 = 0x746d6266 // "tmbf"
	// backfillTimeout bounds one backfill task; a restart begins it again,
	// and its writes are idempotent.
	backfillTimeout = 2 * time.Hour
)

// enqueueBackfill queues the backfill task on the long queue. One at a time:
// a second enqueue while one is queued or running is a no-op.
// asynq's retries are for a run that timed out or whose worker died
// (handleBackfill).
func (ix *Indexer) enqueueBackfill() error {
	if ix.enq == nil {
		return nil
	}
	err := ix.enq.EnqueueLongTask(asynq.NewTask(TaskBackfill, nil),
		asynq.Unique(backfillTimeout), asynq.Timeout(backfillTimeout), asynq.MaxRetry(10))
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// handleBackfill runs the queued backfill. A failure ends the task: the next
// drain (an outbox notice, a database reconnect or the minute sweep) queues
// it again, and it goes on where it stopped. Returned to asynq, the failed
// task would hold its uniqueness while it waits for its retry, and every
// build the drains ask for would be dropped as its duplicate.
func (ix *Indexer) handleBackfill(ctx context.Context, _ *asynq.Task) error {
	if ix.failed.pausing() {
		return nil
	}
	err := ix.Backfill(ctx)
	switch {
	case errors.Is(err, errBackfillRunning):
		logging.Info(ctx, "TM index backfill already running elsewhere", "tm-index-backfill-skipped")
	case err != nil:
		logging.Error(ctx, err, "TM index backfill failed; a later drain starts it again", "tm-index-backfill-failed")
		ix.failed.add()
		ix.noticeStuckBuild(ctx, err)
	default:
		ix.failed.reset()
	}
	return nil
}

const (
	// minBuildPause follows the second failed build in a row and doubles
	// with each further one, up to maxBuildPause: under a minute, so every
	// minute sweep finds the pause over.
	minBuildPause = 5 * time.Second
	maxBuildPause = 30 * time.Second
	// stuckBuildAfter is how long an index may be under construction before a
	// failed run sends a notice, and the pause between two notices.
	stuckBuildAfter = time.Hour
)

// buildClock is the time failed builds go by; a test moves it.
var buildClock = time.Now

// failedBuilds counts this process's failed builds in a row. Drains run back
// to back while TMs are written, so a build that keeps failing has to pause
// by itself; the first failure, often a cut connection, is tried again at
// once.
type failedBuilds struct {
	mu            sync.Mutex
	inRow         int
	last, noticed time.Time
}

func (f *failedBuilds) add() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inRow++
	f.last = buildClock()
}

func (f *failedBuilds) reset() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.inRow = 0
}

// pausing reports whether the last failure is too recent to try again.
func (f *failedBuilds) pausing() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.inRow < 2 {
		return false
	}
	pause := minBuildPause
	for n := 2; n < f.inRow && pause < maxBuildPause; n++ {
		pause *= 2
	}
	return buildClock().Sub(f.last) < min(pause, maxBuildPause)
}

// noticeDue reports whether a notice may be sent now, and counts it as sent.
func (f *failedBuilds) noticeDue() bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	now := buildClock()
	if now.Sub(f.noticed) < stuckBuildAfter {
		return false
	}
	f.noticed = now
	return true
}

// noticeStuckBuild reports a build that keeps failing. While an older live
// index still answers searches no alert sees it, and a failed run is not a
// failed task, so this notice is the only sign.
func (ix *Indexer) noticeStuckBuild(ctx context.Context, cause error) {
	st, err := ix.es.state(ctx)
	if err != nil {
		return // Elasticsearch is down: the reachability alert says so
	}
	if st.building == "" || buildClock().Sub(st.buildingSince) < stuckBuildAfter || !ix.failed.noticeDue() {
		return
	}
	errtrack.Capture(ctx, cause, errtrack.CaptureOptions{
		Class: errtrack.ClassWorkerTaskFail, Message: "The TM index build keeps failing",
		Subsystem: "tmsearch", Event: "tm-index-backfill-failed",
	})
}

// Rebuild builds a fresh index beside the live one and swaps it in: the
// `server tm-reindex` command. Searches keep using the live index until the
// swap. An index already being built for this database and mapping is
// reused.
func (ix *Indexer) Rebuild(ctx context.Context) error {
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		return err
	}
	name := st.building
	if name != "" && st.buildingMeta.newer() {
		return fmt.Errorf("a newer server is building %s; run tm-reindex from it, or, if it was rolled back, delete that index and run tm-reindex again", name)
	}
	if name == "" || st.staleBuilding(dbID) {
		if name != "" {
			if err := ix.es.deleteIndices(ctx, name); err != nil {
				return err
			}
		}
		name = st.nextIndexName(ix.es.physicalPrefix())
		if err := ix.es.createBuilding(ctx, name, indexMeta{DBID: dbID, Schema: schemaVersion}); err != nil {
			return fmt.Errorf("create index %s: %w", name, err)
		}
	}
	if err := ix.Backfill(ctx); err != nil {
		return err
	}
	// Never report a rebuild that did not happen: the alias must name the
	// index this call filled.
	after, err := ix.es.state(ctx)
	if err != nil {
		return err
	}
	if after.live != name {
		return fmt.Errorf("the rebuild of %s did not go live (the alias names %q)", name, after.live)
	}
	return nil
}

// Backfill copies every entry into the index being built, then swaps it in
// for the live one and drops the old one. While it runs the drain writes each
// change to both indices; the backfill's own writes never overwrite one of
// those (bulkIfAbsent), so the new index ends up with every change. A no-op
// when no index is being built.
func (ix *Indexer) Backfill(ctx context.Context) error {
	pooled, err := ix.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("backfill connection: %w", err)
	}
	// The connection may hold the session lock, so it leaves the pool and is
	// closed rather than going back to the pool locked.
	conn := pooled.Hijack()
	defer func() {
		if err := closeBackfillConn(conn); err != nil {
			logging.Warn(ctx, err, "closing the backfill connection failed", "tm-index-backfill-close-failed")
		}
	}()
	var locked bool
	if err := conn.QueryRow(ctx, "SELECT pg_try_advisory_lock($1)", backfillLockKey).Scan(&locked); err != nil {
		return fmt.Errorf("take the backfill lock: %w", err)
	}
	if !locked {
		return errBackfillRunning
	}
	// Closing the connection frees the lock only once the server process
	// ends, a moment after Close returns: a retry right away would find it
	// still held. So the lock is let go first, and the close is the fallback.
	defer func() {
		unlockCtx, cancel := context.WithTimeout(context.WithoutCancel(ctx), unlockTimeout)
		defer cancel()
		if _, err := conn.Exec(unlockCtx, "SELECT pg_advisory_unlock($1)", backfillLockKey); err != nil {
			// Usually a connection the run already lost; the close below frees the
			// lock, and only a failed close is worth a warning.
			logging.Info(ctx, "letting the backfill lock go failed; closing the connection frees it", "tm-index-backfill-unlock-failed")
		}
	}()

	st, err := ix.es.state(ctx)
	if err != nil {
		return err
	}
	if st.building == "" || st.buildingMeta.Schema != schemaVersion {
		return nil // a stale index being built is Ensure's to drop
	}
	started := time.Now()
	q := db.New(conn)
	// A restarted backfill of the same index goes on where the last one
	// stopped; its writes never overwrite the drain's, so the overlap is
	// harmless.
	progress, err := q.GetTMIndexBackfillProgress(ctx)
	if err != nil {
		return fmt.Errorf("read the backfill position: %w", err)
	}
	var after int64
	if progress.BackfillIndex == st.buildingUUID {
		after = progress.BackfillAfter
	}
	// Entries added from here on reach the new index through the drain,
	// which writes to it too; reading them here as well would let steady
	// writes keep the backfill from ever ending.
	upTo, err := q.MaxTMEntryID(ctx)
	if err != nil {
		return fmt.Errorf("read the newest entry: %w", err)
	}
	logging.Info(ctx, "TM index rebuild started", "tm-index-reindex-started",
		logging.Label("index", st.building), logging.Label("after_entry", strconv.FormatInt(after, 10)))
	copied := 0
	for {
		rows, err := q.StreamTMIndexDocs(ctx, db.StreamTMIndexDocsParams{AfterID: after, UpToID: upTo, BatchLimit: backfillBatch})
		if err != nil {
			return fmt.Errorf("read entries after %d: %w", after, err)
		}
		if len(rows) == 0 {
			break
		}
		ops := make([]writeOp, len(rows))
		for i, r := range rows {
			ops[i] = indexOp(doc{ID: r.ID, TMID: r.TmID, TenantID: r.TenantID, SourceLang: r.SourceLanguage, TargetLang: r.TargetLanguage, SourceText: r.SourceText, TargetText: r.TargetText,
				Status: string(r.Status), ProjectID: r.ProjectID})
		}
		if err := ix.backfillBulk(ctx, st.building, ops); err != nil {
			return err
		}
		copied += len(rows)
		after = rows[len(rows)-1].ID
		if err := q.SetTMIndexBackfillProgress(ctx, db.SetTMIndexBackfillProgressParams{BackfillIndex: st.buildingUUID, BackfillAfter: after}); err != nil {
			return fmt.Errorf("record the backfill position: %w", err)
		}
		if afterBackfillBatch != nil {
			if err := afterBackfillBatch(); err != nil {
				return err
			}
		}
	}
	return ix.swapIn(ctx, st, copied, started)
}

// swapIn points the alias at the filled index in one atomic call and drops the
// index it replaced.
func (ix *Indexer) swapIn(ctx context.Context, st indexState, copied int, started time.Time) error {
	if err := ix.es.Refresh(ctx); err != nil {
		return err
	}
	if err := ix.es.markFilled(ctx, st.building, st.buildingMeta); err != nil {
		return fmt.Errorf("mark %s filled: %w", st.building, err)
	}
	actions := []aliasAction{addAlias(st.building, ix.es.alias), removeAlias(st.building, ix.es.buildingAlias())}
	if st.live != "" {
		actions = append(actions, removeAlias(st.live, ix.es.alias))
	}
	if err := ix.es.updateAliases(ctx, actions...); err != nil {
		return fmt.Errorf("swap the alias to %s: %w", st.building, err)
	}
	if st.live != "" {
		if err := ix.es.deleteIndices(ctx, st.live); err != nil {
			// Ensure drops it later; the swap stands.
			logging.Warn(ctx, err, "dropping the replaced TM index failed", "tm-index-old-drop-failed", logging.Label("index", st.live))
		}
	}
	logging.Info(ctx, "TM index rebuild finished", "tm-index-reindex-finished",
		logging.Label("index", st.building), logging.Count(copied), logging.Duration(time.Since(started)))
	// The drain wrote changes to both indices during the build; whatever
	// queued since drains into the new one now.
	if ix.enq != nil {
		if err := ix.enq.EnqueueTask(NewDrainTask(), DrainTaskOptions()...); err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
			logging.Warn(ctx, err, "queueing a drain after the rebuild failed", "tm-index-drain-enqueue-failed")
		}
	}
	return nil
}

// backfillRetries is how often a backfill batch is sent again when the index
// is overloaded, with a growing pause, before the run gives up.
const backfillRetries = 5

// backfillBulk writes one batch into the index being built. Ops the index
// could not take now (overload, a shard error) are sent again; an entry it
// rejects stops the run before the swap, so the live index never loses it.
func (ix *Indexer) backfillBulk(ctx context.Context, index string, ops []writeOp) error {
	for attempt := 0; ; attempt++ {
		outcomes, err := ix.es.bulk(ctx, []string{index}, ops, bulkIfAbsent)
		if err != nil {
			return err
		}
		var again []writeOp
		for i, o := range outcomes {
			switch o {
			case outcomeRejected:
				return fmt.Errorf("the index rejected entry %d of TM %d", ops[i].doc.ID, ops[i].doc.TMID)
			case outcomeRetry:
				again = append(again, ops[i])
			}
		}
		if len(again) == 0 {
			return nil
		}
		if attempt == backfillRetries {
			return fmt.Errorf("%d entries after %d tries: %w", len(again), attempt+1, errIndexBusy)
		}
		ops = again
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(time.Duration(attempt+1) * time.Second):
		}
	}
}

// afterBackfillBatch, when set by a test, runs after each recorded batch; an
// error stops the backfill there, as a crash would.
var afterBackfillBatch func() error

// closeBackfillConn closes the backfill's connection; a test replaces it to
// keep the session open, as a server that has not yet ended it would.
var closeBackfillConn = func(c *pgx.Conn) error { return c.Close(context.Background()) }
