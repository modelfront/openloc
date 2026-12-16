package tmsearch

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// maxAttempts is how often the index may reject an outbox row before the row
// is parked.
const maxAttempts = 5

// TaskEnqueuer is the slice of the worker's enqueuer the indexer needs.
type TaskEnqueuer interface {
	EnqueueTask(task *asynq.Task, opts ...asynq.Option) error
	EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error
}

// Indexer keeps the index a copy of translation_memory: it creates the index,
// drains the outbox into it, rebuilds it and checks it.
type Indexer struct {
	pool *pgxpool.Pool
	q    db.Querier
	es   *Client
	enq  TaskEnqueuer // nil: a backfill runs only where Backfill is called
	// failed paces the builds that keep failing.
	failed failedBuilds
}

// NewIndexer wires the indexer. enq may be nil (a one-shot command, a test).
func NewIndexer(pool *pgxpool.Pool, es *Client, enq TaskEnqueuer) *Indexer {
	return &Indexer{pool: pool, q: db.New(pool), es: es, enq: enq}
}

// Client is the index client the indexer writes through.
func (ix *Indexer) Client() *Client { return ix.es }

func (ix *Indexer) dbID(ctx context.Context) (string, error) {
	id, err := ix.q.GetTMIndexDBID(ctx)
	if err != nil {
		return "", fmt.Errorf("read the index's database id: %w", err)
	}
	return id.String(), nil
}

// Ensure makes the index exist and belong to this database, and reports
// whether a backfill has to (keep) run(ning). It stops serving an index built
// from another database (a dropped and re-created one) at once, drops an
// index being built for another database or an older mapping, and starts a
// rebuild beside the live index when its mapping is older than this binary's,
// or is this binary's but an older binary's backfill filled it. A newer
// mapping's index, live or being built, is left alone.
// Every replica calls it at startup and the drain calls it before each run,
// so a server that started while Elasticsearch was down catches up by itself.
func (ix *Indexer) Ensure(ctx context.Context) (backfill bool, err error) {
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return false, err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		return false, err
	}
	if st.live != "" && st.liveMeta.DBID != dbID {
		logging.Warn(ctx, nil, "TM index belongs to another database; rebuilding it", "tm-index-foreign",
			logging.Label("index", st.live))
		if err := ix.es.updateAliases(ctx, removeAlias(st.live, ix.es.alias)); err != nil {
			return false, fmt.Errorf("stop serving a foreign index: %w", err)
		}
		st.live = ""
	}
	if st.staleBuilding(dbID) {
		if err := ix.es.deleteIndices(ctx, st.building); err != nil {
			return false, fmt.Errorf("drop a stale index being built: %w", err)
		}
		delete(st.all, st.building)
		st.building = ""
	}
	if err := ix.es.deleteIndices(ctx, st.orphans()...); err != nil {
		return false, fmt.Errorf("drop indices no alias names: %w", err)
	}
	if st.building != "" {
		return !st.buildingMeta.newer(), nil
	}
	if st.live != "" && (st.liveMeta.current() || st.liveMeta.newer()) {
		return false, nil
	}
	if st.live != "" {
		// The live index keeps serving, and taking every write, until the
		// rebuild swaps in. A failure stops here, so the next Ensure (every
		// drain runs one) tries again before the rebuild starts; only a
		// refused mapping change, which no retry fixes, goes on without it.
		if err := ix.es.putMapping(ctx, st.live); err != nil {
			var re *ResponseError
			if !errors.As(err, &re) || re.Status != http.StatusBadRequest {
				return false, fmt.Errorf("add the new fields to the live index: %w", err)
			}
			logging.Warn(ctx, err, "TM index mapping not updated; writes may be refused until the rebuild", "tm-index-live-mapping-refused",
				logging.Label("index", st.live))
		}
	}
	name := st.nextIndexName(ix.es.physicalPrefix())
	if err := ix.es.createBuilding(ctx, name, indexMeta{DBID: dbID, Schema: schemaVersion}); err != nil {
		return false, fmt.Errorf("create index %s: %w", name, err)
	}
	logging.Info(ctx, "TM index created; backfilling it", "tm-index-created", logging.Label("index", name))
	return true, nil
}

// orphans are physical indices neither alias names: an index replaced by a
// rebuild whose delete did not land, or one stripped of its alias.
func (st indexState) orphans() []string {
	var out []string
	for name := range st.all {
		if name != st.live && name != st.building {
			out = append(out, name)
		}
	}
	return out
}

// EnsureAndBackfill runs Ensure and queues the backfill it asks for.
func (ix *Indexer) EnsureAndBackfill(ctx context.Context) error {
	backfill, err := ix.Ensure(ctx)
	if err != nil || !backfill {
		return err
	}
	return ix.enqueueBackfill()
}

// WaitReachable polls Elasticsearch until it answers or wait runs out. The
// server's startup uses it; the server starts either way.
func (ix *Indexer) WaitReachable(ctx context.Context, wait time.Duration) error {
	ctx, cancel := context.WithTimeout(ctx, wait)
	defer cancel()
	for {
		_, err := ix.es.Ping(ctx)
		if err == nil {
			return nil
		}
		select {
		case <-ctx.Done():
			return err
		case <-time.After(time.Second):
		}
	}
}

// ready reports whether searches may run: the alias names an index of this
// database. A false answer with a nil error is an index still being built.
func (ix *Indexer) ready(ctx context.Context) (bool, error) {
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return false, err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		return false, err
	}
	return st.live != "" && st.liveMeta.DBID == dbID, nil
}

// Status is the index's health, for /health/complete and the metrics.
type Status struct {
	Reachable bool   `json:"reachable"`
	Cluster   string `json:"status,omitempty"`
	Index     string `json:"index,omitempty"`
	// Ready: fuzzy lookups run. False while the first backfill fills the index
	// or after the database was replaced.
	Ready         bool    `json:"ready"`
	Rebuilding    bool    `json:"rebuilding"`
	OutboxPending int64   `json:"outbox_pending"`
	OutboxOldest  float64 `json:"outbox_oldest_seconds"`
	OutboxParked  int64   `json:"outbox_parked"`
}

// Status reads the index's and the outbox's numbers. Only an unreadable
// outbox is an error; an unreachable Elasticsearch is Reachable=false.
func (ix *Indexer) Status(ctx context.Context) (Status, error) {
	var s Status
	stats, err := ix.q.TMIndexOutboxStats(ctx, maxAttempts)
	if err != nil {
		return s, fmt.Errorf("read the outbox: %w", err)
	}
	s.OutboxPending, s.OutboxOldest, s.OutboxParked = stats.Pending, stats.OldestSeconds, stats.Parked
	cluster, err := ix.es.Ping(ctx)
	if err != nil {
		return s, nil
	}
	s.Reachable, s.Cluster = true, cluster
	dbID, err := ix.dbID(ctx)
	if err != nil {
		return s, err
	}
	st, err := ix.es.state(ctx)
	if err != nil {
		s.Reachable = false
		return s, nil
	}
	s.Index = st.live
	s.Ready = st.live != "" && st.liveMeta.DBID == dbID
	s.Rebuilding = st.building != ""
	return s, nil
}

// Healthy is what /health/complete answers: searches can run. The outbox's
// lag is reported as numbers only; the alert rules judge it, since minutes of
// lag during a large import are normal and must not fail a deploy check.
func (s Status) Healthy() bool {
	return s.Reachable && s.Ready
}

// errBackfillRunning: another process holds the backfill lock.
var errBackfillRunning = errors.New("another TM index rebuild is running")
