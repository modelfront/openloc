package tmsearch_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// catchUpFixture is a fixture whose index refreshes only when asked, with
// one TM holding one queued entry and the lookup that finds it.
func catchUpFixture(t *testing.T) (*fixture, int64, tmsearch.Lookup) {
	t.Helper()
	f := newFixture(t)
	if err := f.es.StopAutoRefreshForTest(context.Background()); err != nil {
		t.Fatal(err)
	}
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Save the file before you close it")
	return f, tm.ID, tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Save the file before closing it"}
}

// holdTM takes the TM's drain lock in a transaction, as a running drain
// holds it; the returned func lets it go.
func holdTM(t *testing.T, f *fixture, tmID int64) func() {
	t.Helper()
	ctx := context.Background()
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := tx.Rollback(context.Background()); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Error(err)
		}
	})
	if err := tmsearch.LockTMForTest(ctx, tx, tmID); err != nil {
		t.Fatal(err)
	}
	return func() {
		if err := tx.Rollback(ctx); err != nil {
			t.Fatal(err)
		}
	}
}

// A lookup that comes while another lookup's indexing waits for its refresh
// waits for a refresh as well: it never searches before the change it
// would find is searchable.
func TestIntegrationCatchUp_ASecondLookupWaitsForTheFirstOnesRefresh(t *testing.T) {
	f, tmID, l := catchUpFixture(t)
	ctx := context.Background()
	held, release := make(chan struct{}, 1), make(chan struct{})
	var releaseOnce sync.Once
	letGo := func() { releaseOnce.Do(func() { close(release) }) }
	t.Cleanup(letGo)
	tmsearch.SetBeforeSharedRefresh(t, func() {
		select {
		case held <- struct{}{}:
		default:
		}
		<-release
	})

	first := make(chan error, 1)
	go func() { first <- f.ix.CatchUp(ctx, []int64{tmID}) }()
	select {
	case <-held:
	case err := <-first:
		t.Fatalf("the first lookup returned (%v) without refreshing", err)
	case <-time.After(10 * time.Second):
		t.Fatal("the first lookup never refreshed")
	}

	// The first lookup's change is written but not yet searchable.
	second := make(chan error, 1)
	go func() { second <- f.ix.CatchUp(ctx, []int64{tmID}) }()
	deadline := time.After(10 * time.Second)
	for waiting := false; !waiting; {
		select {
		case err := <-second:
			t.Fatalf("the second lookup returned (%v) while the change was not searchable yet; it finds %v", err, f.find(t, l))
		case <-deadline:
			t.Fatal("the second lookup neither returned nor asked for a refresh")
		case <-time.After(10 * time.Millisecond):
			waiting = f.es.RefreshPendingForTest()
		}
	}

	if n := f.pool.Stat().AcquiredConns(); n != 0 {
		t.Errorf("%d connections in use while both lookups wait for refreshes, want none", n)
	}
	letGo()
	for _, done := range []chan error{first, second} {
		if err := <-done; err != nil {
			t.Fatalf("CatchUp: %v", err)
		}
	}
	if ids := f.find(t, l); len(ids) != 1 {
		t.Fatalf("found %v, want the caught-up entry", ids)
	}
	if n := f.outboxRows(t); n != 0 {
		t.Fatalf("%d outbox rows after the refresh, want none: a searchable change is let go", n)
	}
}

// A lookup that finds another drain holding its TM waits for that drain,
// holding no connection while it waits, and searches only once the change
// is searchable. Here the drain lets go without writing, and the lookup
// indexes the change itself.
func TestIntegrationCatchUp_WaitsForADrainThatHoldsTheTM(t *testing.T) {
	f, tmID, l := catchUpFixture(t)
	ctx := context.Background()
	letGo := holdTM(t, f, tmID)
	inUse := make(chan int32, 1)
	tmsearch.SetAfterCatchUpBusy(t, func() {
		select {
		case inUse <- f.pool.Stat().AcquiredConns():
		default:
		}
	})

	done := make(chan error, 1)
	go func() { done <- f.ix.CatchUp(ctx, []int64{tmID}) }()
	select {
	case err := <-done:
		t.Fatalf("the lookup returned (%v) while a drain held its TM; it finds %v", err, f.find(t, l))
	case n := <-inUse:
		if n != 1 {
			t.Errorf("%d connections in use while the lookup waited, want 1: the drain's", n)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the lookup never found the TM busy")
	}

	letGo()
	if err := <-done; err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if ids := f.find(t, l); len(ids) != 1 {
		t.Fatalf("found %v, want the caught-up entry", ids)
	}
	if n := f.outboxRows(t); n != 0 {
		t.Fatalf("%d outbox rows after the catch-up, want none", n)
	}
}

// A drain that keeps the TM past the lookup's bound is left to finish on
// its own: the lookup stops waiting, says why, and the change stays queued.
func TestIntegrationCatchUp_StopsWaitingForADrainThatKeepsTheTM(t *testing.T) {
	f, tmID, _ := catchUpFixture(t)
	holdTM(t, f, tmID)
	const wait = 300 * time.Millisecond
	tmsearch.SetCatchUpWaitForTest(t, wait)

	started := time.Now()
	err := f.ix.CatchUp(context.Background(), []int64{tmID})
	if err == nil {
		t.Fatal("CatchUp returned no error while the drain kept the TM")
	}
	if waited := time.Since(started); waited > wait+time.Second {
		t.Fatalf("the lookup waited %s, want at most about %s", waited, wait)
	}
	if got := f.outbox(t); len(got) != 1 {
		t.Fatalf("outbox %v, want the change left to the drain", got)
	}
}

// Many editors confirming into one shared TM at once: each lookup indexes or
// waits for the others' writes, and all of them share a refresh or two
// instead of queueing one refresh apart, each finding its own change.
func TestIntegrationCatchUp_ManyLookupsOnOneTMShareARefresh(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.es.StopAutoRefreshForTest(ctx); err != nil {
		t.Fatal(err)
	}
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	const editors = 20
	started := time.Now()
	errs := make(chan error, editors)
	for i := range editors {
		go func() {
			source := fmt.Sprintf("Editor %d saved the file before closing it", i)
			if _, err := f.q.InsertTM(ctx, db.InsertTMParams{
				TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "de", SourceText: source, TargetText: "t:" + source, CreatedBy: "test",
			}); err != nil {
				errs <- err
				return
			}
			errs <- f.ix.CatchUp(ctx, []int64{tm.ID})
		}()
	}
	for range editors {
		if err := <-errs; err != nil {
			t.Fatalf("confirm and look up: %v", err)
		}
	}
	if took := time.Since(started); took > tmsearch.CatchUpWaitForTest {
		t.Errorf("%d lookups took %s, want them to share refreshes", editors, took)
	}
	for i := range editors {
		l := tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: fmt.Sprintf("Editor %d saved the file before closing it", i)}
		if ids := f.find(t, l); len(ids) == 0 {
			t.Errorf("editor %d: the change is not searchable after its lookup", i)
		}
	}
}

// Before the index exists the lookup searches at once and leaves the change
// to the drain, which writes it once there is an index.
func TestIntegrationCatchUp_NoIndexLeavesTheChangeToTheDrain(t *testing.T) {
	f := newBareFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Save the file before you close it")

	started := time.Now()
	if err := f.ix.CatchUp(context.Background(), []int64{tm.ID}); err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if waited := time.Since(started); waited > time.Second {
		t.Errorf("the lookup took %s with no index to write to, want it to return at once", waited)
	}
	if got := f.outbox(t); len(got) != 1 {
		t.Fatalf("outbox %v, want the change left to the drain", got)
	}
}

// A change the index rejects costs a lookup one try: the drain spreads the
// rest of its tries out.
func TestIntegrationCatchUp_ARejectedChangeIsTriedOnce(t *testing.T) {
	f := newFakeFixture(t)
	f.fake.itemStatus = 400
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Save the file before you close it")

	if err := f.ix.CatchUp(context.Background(), []int64{tm.ID}); err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if bulks, _ := f.fake.calls(); bulks != 1 {
		t.Errorf("%d bulk calls, want 1", bulks)
	}
	if got := f.attempts(t); len(got) != 1 || got[0] != 1 {
		t.Fatalf("attempts %v, want [1]", got)
	}
}

// A lookup whose request goes away while it waits for a held TM says so,
// not that the TM was held too long.
func TestIntegrationCatchUp_ACancelledLookupSaysCancelled(t *testing.T) {
	f, tmID, _ := catchUpFixture(t)
	holdTM(t, f, tmID)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tmsearch.SetAfterCatchUpBusy(t, cancel)

	if err := f.ix.CatchUp(ctx, []int64{tmID}); !errors.Is(err, context.Canceled) {
		t.Fatalf("CatchUp = %v, want context.Canceled", err)
	}
}

// Another drain can write the lookup's rows between its read of the queue
// and its claim. The lookup then waits for that write's refresh instead of
// searching before it.
func TestIntegrationCatchUp_RowsWrittenByAnotherDrainAreWaitedFor(t *testing.T) {
	f, tmID, l := catchUpFixture(t)
	ctx := context.Background()
	var once sync.Once
	tmsearch.SetAfterCatchUpState(t, func() {
		once.Do(func() {
			if err := f.ix.DrainTMsForTest(ctx, []int64{tmID}); err != nil {
				t.Error(err)
			}
		})
	})
	if err := f.ix.CatchUp(ctx, []int64{tmID}); err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if ids := f.find(t, l); len(ids) != 1 {
		t.Fatalf("found %v right after the lookup, want the change another drain wrote", ids)
	}
}

// A batch the index takes in part costs one try too: what it took is made
// searchable, and the rejected row is left to the drain.
func TestIntegrationCatchUp_APartlyRejectedBatchIsTriedOnce(t *testing.T) {
	f := newFakeFixture(t)
	f.fake.itemStatusSeq = []int{200, 400}
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Save the file before you close it")
	f.entry(t, tm.ID, "en", "de", "Close the file after you save it")

	if err := f.ix.CatchUp(context.Background(), []int64{tm.ID}); err != nil {
		t.Fatalf("CatchUp: %v", err)
	}
	if bulks, _ := f.fake.calls(); bulks != 1 {
		t.Errorf("%d bulk calls, want 1", bulks)
	}
	if got := f.attempts(t); len(got) != 1 || got[0] != 1 {
		t.Fatalf("attempts %v, want only the rejected row, tried once", got)
	}
}
