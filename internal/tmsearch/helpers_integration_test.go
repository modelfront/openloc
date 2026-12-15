package tmsearch_test

import (
	"context"
	"slices"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// fixture is a test's Postgres and its own index alias, created and empty.
type fixture struct {
	pool *pgxpool.Pool
	q    db.Querier
	es   *tmsearch.Client
	ix   *tmsearch.Indexer
}

func newFixture(t *testing.T) *fixture {
	t.Helper()
	f := newBareFixture(t)
	f.ready(t)
	return f
}

// newBareFixture is a fixture whose alias has no index yet.
func newBareFixture(t *testing.T) *fixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	tes := testutil.SetupTestES(t)
	es, err := tmsearch.New(tmsearch.Config{URL: tes.URL, Password: tes.Password, Alias: tes.Alias})
	if err != nil {
		t.Fatal(err)
	}
	return &fixture{pool: pool, q: q, es: es, ix: tmsearch.NewIndexer(pool, es, nil)}
}

// newDBFixture is a fixture with Postgres only, for tests that read the
// outbox and never the index.
func newDBFixture(t *testing.T) *fixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	return &fixture{pool: pool, q: q}
}

// ready creates the index and fills it, the way a first start does.
func (f *fixture) ready(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	if _, err := f.ix.Ensure(ctx); err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("Backfill: %v", err)
	}
}

// sync drains the outbox and makes the writes searchable.
func (f *fixture) sync(t *testing.T) tmsearch.DrainResult {
	t.Helper()
	ctx := context.Background()
	res, err := f.ix.Drain(ctx)
	if err != nil {
		t.Fatalf("Drain: %v", err)
	}
	// A finished drain has made what it wrote searchable and let it go.
	if n := testutil.CountRows(t, f.pool, "SELECT count(*) FROM tm_index_outbox WHERE written_at IS NOT NULL"); n != 0 {
		t.Fatalf("%d written rows left after the drain, want none", n)
	}
	if err := f.es.Refresh(ctx); err != nil {
		t.Fatalf("Refresh: %v", err)
	}
	return res
}

// entry inserts one TM entry.
func (f *fixture) entry(t *testing.T, tmID int64, src, tgt, source string) int64 {
	t.Helper()
	row, err := f.q.InsertTM(context.Background(), db.InsertTMParams{
		TmID: tmID, SourceLanguage: src, TargetLanguage: tgt, SourceText: source, TargetText: "t:" + source, CreatedBy: "test",
	})
	if err != nil {
		t.Fatalf("InsertTM: %v", err)
	}
	return row.ID
}

// find returns the entry ids one lookup finds, sorted.
func (f *fixture) find(t *testing.T, l tmsearch.Lookup) []int64 {
	t.Helper()
	hits, err := f.es.Find(context.Background(), []tmsearch.Lookup{l})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	ids := make([]int64, len(hits[0]))
	for i, h := range hits[0] {
		ids[i] = h.EntryID
	}
	slices.Sort(ids)
	return ids
}

// outbox lists the queued (entry, op) pairs in order: rows the index has
// not taken yet.
func (f *fixture) outbox(t *testing.T) []string {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), "SELECT entry_id::text || ':' || op FROM tm_index_outbox WHERE written_at IS NULL ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// outboxRows counts every outbox row, written ones waiting for a refresh
// included.
func (f *fixture) outboxRows(t *testing.T) int64 {
	t.Helper()
	return testutil.CountRows(t, f.pool, "SELECT count(*) FROM tm_index_outbox")
}
