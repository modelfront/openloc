package apptest

import (
	"context"
	"sync"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/api"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
	"openloc/internal/translationmemory"
)

// TMSearch is a test's fuzzy TM search index on its own alias, created and
// filled from the test's database.
type TMSearch struct {
	Client *tmsearch.Client
	Index  *tmsearch.Indexer
}

// SetupTMSearch builds the index for pool's database, the way a first start
// does. A queued drain runs at once, in the caller: a TM phase's wait for the
// index drains what the test seeded. Skipped under -short.
func SetupTMSearch(t testing.TB, pool *pgxpool.Pool) TMSearch {
	t.Helper()
	es := testutil.SetupTestES(t)
	client, err := tmsearch.New(tmsearch.Config{URL: es.URL, Password: es.Password, Alias: es.Alias})
	if err != nil {
		t.Fatalf("tmsearch client: %v", err)
	}
	enq := &drainNow{}
	ix := tmsearch.NewIndexer(pool, client, enq)
	enq.ix = ix
	ctx := context.Background()
	if _, err := ix.Ensure(ctx); err != nil {
		t.Fatalf("tmsearch Ensure: %v", err)
	}
	if err := ix.Backfill(ctx); err != nil {
		t.Fatalf("tmsearch Backfill: %v", err)
	}
	return TMSearch{Client: client, Index: ix}
}

// Sync drains the outbox and makes every write searchable.
func (s TMSearch) Sync(t testing.TB) {
	t.Helper()
	ctx := context.Background()
	if _, err := s.Index.Drain(ctx); err != nil {
		t.Fatalf("tmsearch Drain: %v", err)
	}
	if err := s.Client.Refresh(ctx); err != nil {
		t.Fatalf("tmsearch Refresh: %v", err)
	}
}

// drainNow runs a queued drain in the caller instead of a worker; other
// tasks are dropped.
type drainNow struct {
	mu sync.Mutex
	ix *tmsearch.Indexer
}

func (d *drainNow) EnqueueTask(task *asynq.Task, _ ...asynq.Option) error {
	if task.Type() != tmsearch.TaskDrain {
		return nil
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	_, err := d.ix.Drain(context.Background())
	return err
}

func (d *drainNow) EnqueueLongTask(*asynq.Task, ...asynq.Option) error { return nil }

// NewTestRouterWithTMSearch is NewTestRouterWithEnqueuer with the fuzzy TM
// search wired: the editor's TM panel and synchronous pre-translation search
// s's index. Every panel search first drains what the test wrote, so a test
// reads a caught-up index without waiting for the drain.
func NewTestRouterWithTMSearch(pool *pgxpool.Pool, enqueuer api.TaskEnqueuer, s TMSearch) chi.Router {
	return NewTestRouterWith(pool, func(d *api.Deps) {
		d.Enqueuer = enqueuer
		s.Wire(d)
	})
}

// NewTestRouterWith builds the test router after mutate adjusts its deps.
func NewTestRouterWith(pool *pgxpool.Pool, mutate func(*api.Deps)) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), nil)
	mutate(&deps)
	return api.NewRouter(deps)
}

// Wire points deps at s's index; each panel search drains first.
func (s TMSearch) Wire(d *api.Deps) {
	d.TMSearch, d.TMIndex = syncedFinder{s}, s.Index
}

// syncedFinder drains the outbox and refreshes the index before each search.
type syncedFinder struct{ s TMSearch }

func (f syncedFinder) Find(ctx context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	if _, err := f.s.Index.Drain(ctx); err != nil {
		return nil, err
	}
	if err := f.s.Client.Refresh(ctx); err != nil {
		return nil, err
	}
	return f.s.Client.Find(ctx, lookups)
}

// ForPipeline is what pipeline.Service.SetTMSearch takes: the index as the
// finder, and the indexer as the TM phase's wait (which drains in the test).
func (s TMSearch) ForPipeline() (translationmemory.CandidateFinder, pipeline.IndexWaiter) {
	return s.Client, s.Index
}
