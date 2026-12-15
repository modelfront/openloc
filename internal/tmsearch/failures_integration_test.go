package tmsearch_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// fakeFixture is a test database with an indexer pointed at a fake
// Elasticsearch.
type fakeFixture struct {
	*fixture
	fake *fakeES
}

func newFakeFixture(t *testing.T) *fakeFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	var dbID string
	if err := pool.QueryRow(context.Background(), "SELECT db_id::text FROM tm_index_state").Scan(&dbID); err != nil {
		t.Fatal(err)
	}
	fake, url := newFakeES(t, "fake-tm", dbID)
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	return &fakeFixture{fixture: &fixture{pool: pool, q: q, es: es, ix: tmsearch.NewIndexer(pool, es, nil)}, fake: fake}
}

func (f *fakeFixture) attempts(t *testing.T) []int {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), "SELECT attempts FROM tm_index_outbox ORDER BY seq")
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []int
	for rows.Next() {
		var a int
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		out = append(out, a)
	}
	return out
}

// An entry the index rejects is counted against its attempts and parked at
// the fifth; a parked row is no longer sent, and neither the drain nor a
// job's wait is held up by it.
func TestIntegrationDrain_RejectedRowIsParked(t *testing.T) {
	f := newFakeFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Rejected entry")
	f.fake.itemStatus = http.StatusBadRequest
	for i := 1; i <= 5; i++ {
		res, err := f.ix.Drain(ctx)
		if err != nil || res.Rejected != 1 {
			t.Fatalf("drain %d: %+v, %v; want one rejected row", i, res, err)
		}
		if got := f.attempts(t); len(got) != 1 || got[0] != i {
			t.Fatalf("after drain %d attempts = %v, want [%d]", i, got, i)
		}
	}
	sent, _ := f.fake.counts()
	res, err := f.ix.Drain(ctx)
	if err != nil || res.Rejected != 0 || res.Written != 0 {
		t.Fatalf("a drain over a parked row: %+v, %v; want nothing done", res, err)
	}
	if again, _ := f.fake.counts(); again != sent {
		t.Fatalf("the parked row was sent again (%d items, then %d)", sent, again)
	}
	if err := f.ix.WaitIndexedWithin(ctx, []int64{tm.ID}, 2*time.Second); err != nil {
		t.Fatalf("a wait held up by a parked row: %v", err)
	}
	if n := len(f.attempts(t)); n != 1 {
		t.Fatalf("the parked row is gone (%d rows), want it kept for the repair", n)
	}
}

// An index that turns an item away for overload fails the drain: the item it
// took is committed, the other stays queued with its attempts untouched, and
// the next drain right after sends nothing while the pause lasts.
func TestIntegrationDrain_OverloadKeepsWhatTheIndexTook(t *testing.T) {
	f := newFakeFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	tmsearch.SetBusyPauseForTest(t, time.Minute)
	f.entry(t, tm.ID, "en", "de", "First entry")
	second := f.entry(t, tm.ID, "en", "de", "Second entry")
	f.fake.itemStatusSeq = []int{http.StatusOK, http.StatusTooManyRequests}
	if _, err := f.ix.Drain(ctx); err == nil {
		t.Fatal("a drain the index turned away reported success")
	}
	if got, want := f.outbox(t), []string{fmt.Sprintf("%d:upsert", second)}; !slices.Equal(got, want) {
		t.Fatalf("outbox after the overload: %v, want only the turned-away row %v", got, want)
	}
	if got := f.attempts(t); got[0] != 0 {
		t.Fatalf("the turned-away row has %d attempts, want them untouched", got[0])
	}
	sent, _ := f.fake.calls()
	if _, err := f.ix.Drain(ctx); err == nil {
		t.Fatal("a drain during the overload pause reported success")
	}
	if again, _ := f.fake.calls(); again != sent {
		t.Fatalf("%d bulks sent during the pause, want none", again-sent)
	}
}

// A whole bulk turned away (429 or 503 after the transport's own retries) is
// an overload too: a job's wait tries again within its deadline.
func TestIntegrationWaitIndexed_RetriesARefusedBulk(t *testing.T) {
	f := newFakeFixture(t)
	tmsearch.SetBusyPauseForTest(t, 10*time.Millisecond)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Waited for")
	f.fake.bulkRequestStatuses = []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusServiceUnavailable, 0}
	if err := f.ix.WaitIndexedWithin(context.Background(), []int64{tm.ID}, 10*time.Second); err != nil {
		t.Fatalf("a wait over a refused bulk: %v", err)
	}
	if got := f.attempts(t); len(got) != 0 {
		t.Fatalf("outbox after the wait: %v, want it drained", got)
	}
}

// A sub-search turned away for overload is sent again, and the lookup
// answers instead of failing the window.
func TestFind_RetriesAnOverloadedSubSearch(t *testing.T) {
	fake, url := newFakeES(t, "fake-tm", "db")
	fake.msearch = []string{
		`{"responses":[{"status":429,"error":{"type":"es_rejected_execution_exception"}}]}`,
		`{"responses":[{"status":200,"hits":{"hits":[{"_id":"42","_score":1.5}]}}]}`,
	}
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	hits, err := es.Find(context.Background(), []tmsearch.Lookup{{TenantID: 1, TMID: 2, SourceLang: "en", TargetLang: "de", Query: "Save the file"}})
	if err != nil {
		t.Fatalf("Find: %v", err)
	}
	if len(hits[0]) != 1 || hits[0][0].EntryID != 42 {
		t.Fatalf("hits %+v, want entry 42", hits)
	}
	if _, calls := fake.counts(); calls != 2 {
		t.Fatalf("%d searches, want the overloaded one sent again once", calls)
	}
}

// A very long query stays under the engine's clause limit: its trigram
// clauses plus the four filters are at most 1024.
func TestFind_LongQueryStaysUnderTheClauseLimit(t *testing.T) {
	fake, url := newFakeES(t, "fake-tm", "db")
	fake.msearch = []string{`{"responses":[{"status":200,"hits":{"hits":[]}}]}`}
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	var words []string
	for i := range 900 {
		words = append(words, "w"+strings.Repeat("x", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26%26)))
	}
	if _, err := es.Find(context.Background(), []tmsearch.Lookup{{TenantID: 1, TMID: 2, SourceLang: "en", TargetLang: "de", Query: strings.Join(words, " ")}}); err != nil {
		t.Fatalf("Find: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(fake.msearchBodies[0]), "\n")
	var body struct {
		Query struct {
			Bool struct {
				Filter []any `json:"filter"`
				Should []any `json:"should"`
			} `json:"bool"`
		} `json:"query"`
	}
	if err := json.Unmarshal([]byte(lines[1]), &body); err != nil {
		t.Fatal(err)
	}
	if n := len(body.Query.Bool.Should); n < 1000 {
		t.Fatalf("fixture: only %d trigram clauses, want the cap reached", n)
	}
	if total := len(body.Query.Bool.Should) + len(body.Query.Bool.Filter); total > 1024 {
		t.Fatalf("%d clauses, over the engine's limit of 1024", total)
	}
}

// Ensure never drops an index it is building: with the index list read in
// one request, an index that appears between two reads cannot look foreign.
func TestIntegrationEnsure_KeepsAnIndexBeingBuilt(t *testing.T) {
	f := newFakeFixture(t)
	f.fake.racyState = true
	backfill, err := f.ix.Ensure(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if !backfill {
		t.Error("Ensure did not ask to go on with the backfill of the index being built")
	}
	if len(f.fake.deletes) != 0 {
		t.Fatalf("Ensure deleted %v", f.fake.deletes)
	}
}

// A backfill item turned away for overload is sent again, and the new index
// is swapped in once every item is taken.
func TestIntegrationBackfill_RetriesAnOverloadedItem(t *testing.T) {
	f := newFakeFixture(t)
	f.fake.racyState = true // an index being built, which the backfill fills
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Backfilled entry")
	f.fake.bulkStatuses = []int{http.StatusTooManyRequests, http.StatusOK}
	if err := f.ix.Backfill(context.Background()); err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if bulks, swaps := f.fake.calls(); bulks != 2 || swaps != 1 {
		t.Fatalf("%d bulks and %d alias swaps, want the overloaded bulk sent again and one swap", bulks, swaps)
	}
}

// A backfill item the index rejects stops the rebuild before the swap: the
// live index, which holds that entry, keeps answering.
func TestIntegrationBackfill_RejectedEntryKeepsTheLiveIndex(t *testing.T) {
	f := newFakeFixture(t)
	f.fake.racyState = true
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Rejected entry")
	f.fake.bulkStatuses = []int{http.StatusBadRequest}
	if err := f.ix.Backfill(context.Background()); err == nil {
		t.Fatal("a backfill missing a rejected entry reported success")
	}
	if _, swaps := f.fake.calls(); swaps != 0 {
		t.Fatalf("%d alias swaps, want the live index kept", swaps)
	}
}

// A job's wait sends a batch the index turned away for overload again, within
// its deadline, instead of failing the job at once.
func TestIntegrationWaitIndexed_RetriesAnOverloadedBatch(t *testing.T) {
	f := newFakeFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Waited for")
	f.fake.bulkStatuses = []int{http.StatusTooManyRequests, http.StatusOK}
	if err := f.ix.WaitIndexedWithin(ctx, []int64{tm.ID}, 10*time.Second); err != nil {
		t.Fatalf("a wait over a moment of overload: %v", err)
	}
	if got := f.attempts(t); len(got) != 0 {
		t.Fatalf("outbox after the wait: %v, want it drained", got)
	}
}

// A drainer that waited for a TM's lock writes only the rows still queued:
// what the holder drained meanwhile is not sent again.
func TestIntegrationDrain_SkipsRowsWrittenWhileItWaited(t *testing.T) {
	f := newFakeFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Drained by the other drainer")
	holder, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := holder.Rollback(context.Background()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Error(err)
		}
	})
	if err := tmsearch.LockTMForTest(ctx, holder, tm.ID); err != nil {
		t.Fatal(err)
	}
	type result struct {
		res tmsearch.DrainResult
		err error
	}
	done := make(chan result, 1)
	go func() {
		res, err := f.ix.Drain(ctx)
		done <- result{res, err}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks WHERE locktype = 'advisory' AND NOT granted
			AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the drain never waited for the TM's lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if _, err := holder.Exec(ctx, "DELETE FROM tm_index_outbox"); err != nil {
		t.Fatal(err)
	}
	if err := holder.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	r := <-done
	if r.err != nil || r.res.Written != 0 {
		t.Fatalf("drain after the holder took its rows: %+v, %v; want nothing written", r.res, r.err)
	}
	if items, _ := f.fake.counts(); items != 0 {
		t.Fatalf("%d items sent again, want none", items)
	}
}

// Lookups that need their writes searchable at the same moment share one
// refresh: twenty at once send at most two, the second spaced after the
// first.
func TestRefreshShared_SharesOneRefresh(t *testing.T) {
	fake, url := newFakeES(t, "fake-tm", "db")
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	errs := make(chan error, 20)
	for range 20 {
		go func() { errs <- es.RefreshSharedForTest(context.Background()) }()
	}
	for range 20 {
		if err := <-errs; err != nil {
			t.Fatalf("refreshShared: %v", err)
		}
	}
	fake.mu.Lock()
	n := fake.refreshes
	fake.mu.Unlock()
	if n < 1 || n > 2 {
		t.Fatalf("%d refreshes for 20 callers at once, want 1 or 2", n)
	}
}

// A caller that asks while a refresh is already under way waits for the next
// one: the running one may have started before its write.
func TestRefreshShared_LateCallerWaitsForTheNextOne(t *testing.T) {
	fake, url := newFakeES(t, "fake-tm", "db")
	arrived, release := make(chan struct{}), make(chan struct{})
	fake.mu.Lock()
	fake.refreshArrived, fake.refreshRelease = arrived, release
	fake.mu.Unlock()
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	first := make(chan error, 1)
	go func() { first <- es.RefreshSharedForTest(ctx) }()
	<-arrived // the first refresh is at the index

	late := make(chan error, 1)
	go func() { late <- es.RefreshSharedForTest(ctx) }()
	for !es.RefreshPendingForTest() {
		time.Sleep(5 * time.Millisecond)
	}
	release <- struct{}{}
	if err := <-first; err != nil {
		t.Fatalf("first caller: %v", err)
	}
	select {
	case err := <-late:
		t.Fatalf("the late caller returned (%v) on the refresh that started before it asked", err)
	case <-arrived: // its own refresh
	}
	release <- struct{}{}
	if err := <-late; err != nil {
		t.Fatalf("late caller: %v", err)
	}
}

// `server tm-index-check --repair` rides out an overload: its drain pauses
// and tries again instead of failing.
func TestIntegrationDrainAll_RetriesAnOverload(t *testing.T) {
	f := newFakeFixture(t)
	tmsearch.SetBusyPauseForTest(t, 10*time.Millisecond)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Queued by a repair")
	f.fake.bulkRequestStatuses = []int{http.StatusServiceUnavailable, http.StatusServiceUnavailable, http.StatusServiceUnavailable, 0}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := f.ix.DrainAll(ctx); err != nil {
		t.Fatalf("DrainAll over an overload: %v", err)
	}
	if got := f.outbox(t); len(got) != 0 {
		t.Fatalf("outbox after DrainAll: %v, want it drained", got)
	}

}

// The deadline can also end during the next drain or during the pause
// between tries: DrainAll names the refusal at those exits too. Each case
// ends the time at one step after the first refused try; the end between a
// try and the outbox check is the test below.
func TestIntegrationDrainAll_NamesTheRefusalAtEveryExit(t *testing.T) {
	for _, tc := range []struct {
		name string
		step string
		nth  int // which time the step is reached
	}{
		{"during a drain", tmsearch.DrainAllStepDrain, 2},
		{"during the pause", tmsearch.DrainAllStepPause, 1},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newFakeFixture(t)
			tenant := testutil.SeedTenant(t, f.q, "acme")
			tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
			f.entry(t, tm.ID, "en", "de", "Never taken")
			f.fake.bulkRequestStatuses = []int{http.StatusServiceUnavailable}
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			seen := 0
			tmsearch.SetDrainAllStep(t, func(step string) {
				if step == tc.step {
					if seen++; seen == tc.nth {
						cancel()
					}
				}
			})
			err := f.ix.DrainAll(ctx)
			if err == nil || !strings.Contains(err.Error(), "turning writes away") || !errors.Is(err, context.Canceled) {
				t.Fatalf("DrainAll on an index that refuses every write: %v, want the refusal named", err)
			}
		})
	}
}

// The deadline can end between a refused try and the check for what is still
// queued: DrainAll then still names the refusal, never a bare deadline.
func TestIntegrationDrainAll_NamesTheRefusalWhenTheDeadlineEndsAfterATry(t *testing.T) {
	f := newFakeFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Never taken")
	f.fake.bulkRequestStatuses = []int{http.StatusServiceUnavailable}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tmsearch.SetAfterDrainAllTry(t, cancel)
	if err := f.ix.DrainAll(ctx); err == nil || !strings.Contains(err.Error(), "turning writes away") {
		t.Fatalf("DrainAll whose deadline ends right after a refused try: %v, want the refusal named", err)
	}
}

// A whole _msearch refused for overload is retried by the transport alone
// (one try and two retries), not again on top; a sub-search that fails with
// a server error that is not an overload is not sent again.
func TestFind_RetriesOnlyOverloads(t *testing.T) {
	lookup := []tmsearch.Lookup{{TenantID: 1, TMID: 2, SourceLang: "en", TargetLang: "de", Query: "Save the file"}}
	fake, url := newFakeES(t, "fake-tm", "db")
	fake.msearchStatus = http.StatusServiceUnavailable
	es, err := tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := es.Find(context.Background(), lookup); err == nil {
		t.Fatal("a refused search reported hits")
	}
	if _, calls := fake.counts(); calls != 3 {
		t.Fatalf("%d requests for a refused search, want the transport's 3", calls)
	}

	fake, url = newFakeES(t, "fake-tm", "db")
	fake.msearch = []string{`{"responses":[{"status":500,"error":{"type":"illegal_state_exception"}}]}`}
	if es, err = tmsearch.New(tmsearch.Config{URL: url, Alias: "fake-tm"}); err != nil {
		t.Fatal(err)
	}
	if _, err := es.Find(context.Background(), lookup); err == nil {
		t.Fatal("a failed sub-search reported hits")
	}
	if _, calls := fake.counts(); calls != 1 {
		t.Fatalf("%d requests for a sub-search that failed with 500, want 1", calls)
	}
}
