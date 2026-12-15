package tmsearch_test

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"testing"

	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// The triggers queue exactly the changes the index reads: an insert, a source
// or target edit (the reverse lookup searches the target) and a delete each
// queue one row; an exact-hit counter bump queues nothing.
func TestIntegrationOutbox_TriggersQueueWhatTheIndexReads(t *testing.T) {
	f := newDBFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	id := f.entry(t, tm.ID, "en", "de", "Reset your password")
	want := []string{fmt.Sprintf("%d:upsert", id)}
	if got := f.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("after insert: %v, want %v", got, want)
	}
	mustExec(t, f, "UPDATE translation_memory SET usage_count = usage_count + 1 WHERE id = $1", id)
	if got := f.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("a counter bump queued something: %v", got)
	}
	mustExec(t, f, "UPDATE translation_memory SET target_text = 'neu' WHERE id = $1", id)
	want = append(want, fmt.Sprintf("%d:upsert", id))
	if got := f.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("after a target edit: %v, want %v", got, want)
	}
	mustExec(t, f, "UPDATE translation_memory SET source_text = 'Reset your passwords' WHERE id = $1", id)
	mustExec(t, f, "DELETE FROM translation_memory WHERE id = $1", id)
	want = append(want, fmt.Sprintf("%d:upsert", id), fmt.Sprintf("%d:delete", id))
	if got := f.outbox(t); !slices.Equal(got, want) {
		t.Fatalf("after source edit + delete: %v, want %v", got, want)
	}
}

// A reversed lookup (a TM in the reverse language pair) searches the
// entries' target text with the pair swapped, and follows a target edit; a
// forward lookup of the same pair finds nothing.
func TestIntegrationFind_ReversedSearchesTheTarget(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	id := f.entry(t, tm.ID, "en", "de", "Reset your password")
	mustExec(t, f, "UPDATE translation_memory SET target_text = 'Setzen Sie Ihr Passwort zurück' WHERE id = $1", id)
	f.sync(t)
	look := func(q string, reversed bool) tmsearch.Lookup {
		return tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "de-DE", TargetLang: "en", Query: q, Reversed: reversed}
	}
	if got := f.find(t, look("Setzen Sie Ihr Passwort zurück", true)); !slices.Equal(got, []int64{id}) {
		t.Fatalf("reversed lookup found %v, want [%d]", got, id)
	}
	if got := f.find(t, look("Setzen Sie Ihr Passwort zurück", false)); len(got) != 0 {
		t.Fatalf("forward de→en lookup found %v, want nothing", got)
	}
	mustExec(t, f, "UPDATE translation_memory SET target_text = 'Kennwort ändern' WHERE id = $1", id)
	f.sync(t)
	if got := f.find(t, look("Kennwort ändern", true)); !slices.Equal(got, []int64{id}) {
		t.Fatalf("after the target edit, reversed lookup found %v, want [%d]", got, id)
	}
	if got := f.find(t, look("Setzen Sie Ihr Passwort zurück", true)); len(got) != 0 {
		t.Fatalf("the old target text is still found: %v", got)
	}
}

// A TM delete cascades to its entries; the cascade queues their deletes, so
// the index forgets them too.
func TestIntegrationOutbox_CascadeQueuesDeletes(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	id := f.entry(t, tm.ID, "en", "de", "Save the file")
	f.sync(t)
	mustExec(t, f, "DELETE FROM tm_collections WHERE id = $1", tm.ID)
	if got, want := f.outbox(t), []string{fmt.Sprintf("%d:delete", id)}; !slices.Equal(got, want) {
		t.Fatalf("cascade queued %v, want %v", got, want)
	}
	f.sync(t)
	if got := f.find(t, tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Save the file"}); len(got) != 0 {
		t.Fatalf("index still holds %v after the cascade", got)
	}
}

// Every write lands in the index after a drain, an edit is found under its
// new text and not its old one, and a deleted entry is no longer found.
func TestIntegrationDrain_InsertEditDeleteReachTheIndex(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	look := func(q string) tmsearch.Lookup {
		return tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en-US", TargetLang: "de", Query: q}
	}
	id := f.entry(t, tm.ID, "en", "de-DE", "Reset your password")
	other := f.entry(t, tm.ID, "en", "de", "Delete the account")
	if res := f.sync(t); res.Written != 2 {
		t.Fatalf("drain wrote %d, want 2", res.Written)
	}
	if got := f.find(t, look("Reset your passwords")); !slices.Equal(got, []int64{id}) {
		t.Fatalf("found %v, want [%d] (sublanguages match on base codes)", got, id)
	}
	mustExec(t, f, "UPDATE translation_memory SET source_text = 'Change the email address' WHERE id = $1", id)
	f.sync(t)
	if got := f.find(t, look("Reset your password")); len(got) != 0 {
		t.Fatalf("old text still finds %v", got)
	}
	if got := f.find(t, look("Change the email adress")); !slices.Equal(got, []int64{id}) {
		t.Fatalf("new text found %v, want [%d]", got, id)
	}
	mustExec(t, f, "DELETE FROM translation_memory WHERE id = $1", other)
	f.sync(t)
	if got := f.find(t, look("Delete the account")); len(got) != 0 {
		t.Fatalf("deleted entry still found: %v", got)
	}
	if n := len(f.outbox(t)); n != 0 {
		t.Fatalf("%d outbox rows left after the drains", n)
	}
}

// Draining the same changes twice leaves the same index: a retried batch is
// harmless.
func TestIntegrationDrain_ReplayIsIdempotent(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	id := f.entry(t, tm.ID, "en", "de", "Open the settings")
	gone := f.entry(t, tm.ID, "en", "de", "Open the settings page")
	mustExec(t, f, "DELETE FROM translation_memory WHERE id = $1", gone)
	f.sync(t)
	mustExec(t, f, "INSERT INTO tm_index_outbox (entry_id, tm_id, op) VALUES ($1, $3, 'upsert'), ($2, $3, 'upsert'), ($2, $3, 'delete')", id, gone, tm.ID)
	f.sync(t)
	got := f.find(t, tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Open the settings"})
	if !slices.Equal(got, []int64{id}) {
		t.Fatalf("after replay found %v, want [%d]", got, id)
	}
}

// A search carries its tenant: the same text in another tenant's TM is never
// found, even when the TM id is guessed.
func TestIntegrationFind_TenantIsolation(t *testing.T) {
	f := newFixture(t)
	a := testutil.SeedTenant(t, f.q, "tenant-a")
	b := testutil.SeedTenant(t, f.q, "tenant-b")
	tmA := testutil.SeedTM(t, f.q, a.ID, "A")
	tmB := testutil.SeedTM(t, f.q, b.ID, "B")
	idA := f.entry(t, tmA.ID, "en", "de", "Confidential launch plan")
	f.entry(t, tmB.ID, "en", "de", "Confidential launch plan")
	f.sync(t)
	if got := f.find(t, tmsearch.Lookup{TenantID: a.ID, TMID: tmA.ID, SourceLang: "en", TargetLang: "de", Query: "Confidential launch plan"}); !slices.Equal(got, []int64{idA}) {
		t.Fatalf("tenant A found %v, want only its own [%d]", got, idA)
	}
	if got := f.find(t, tmsearch.Lookup{TenantID: a.ID, TMID: tmB.ID, SourceLang: "en", TargetLang: "de", Query: "Confidential launch plan"}); len(got) != 0 {
		t.Fatalf("tenant A reached tenant B's TM by id: %v", got)
	}
}

// Elasticsearch down: TM writes still commit and queue, a search is an
// UnavailableError (never "no matches"), a drain fails with every row kept,
// and once it is back one drain catches up.
func TestIntegrationOutage_NothingLostDrainResumes(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	down, err := tmsearch.New(tmsearch.Config{URL: "http://127.0.0.1:1", Alias: f.es.Alias()})
	if err != nil {
		t.Fatal(err)
	}
	downIx := tmsearch.NewIndexer(f.pool, down, nil)
	var ids []int64
	for i := range 3 {
		ids = append(ids, f.entry(t, tm.ID, "en", "de", "Print the invoice number "+strconv.Itoa(i)))
	}
	look := tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Print the invoice number 1"}
	if _, err := down.Find(ctx, []tmsearch.Lookup{look}); !tmsearch.IsUnavailable(err) {
		t.Fatalf("Find while down: %v, want an UnavailableError", err)
	}
	if _, err := downIx.Drain(ctx); err == nil {
		t.Fatal("Drain while down reported success")
	}
	if n := len(f.outbox(t)); n != 3 {
		t.Fatalf("outbox holds %d rows after the failed drain, want 3", n)
	}
	if err := downIx.WaitIndexed(ctx, []int64{tm.ID}); !tmsearch.IsUnavailable(err) {
		t.Fatalf("WaitIndexed while down: %v, want an UnavailableError", err)
	}
	f.sync(t)
	got := f.find(t, look)
	for _, id := range ids {
		if !slices.Contains(got, id) {
			t.Fatalf("entry %d missing after recovery; found %v", id, got)
		}
	}
}

// The organization delete purges a tenant's entries in batches; the index
// forgets every one of them and keeps the other tenant's.
func TestIntegrationDrain_TenantPurgeLeavesTheIndex(t *testing.T) {
	f := newFixture(t)
	gone := testutil.SeedTenant(t, f.q, "leaving")
	stays := testutil.SeedTenant(t, f.q, "staying")
	tmGone := testutil.SeedTM(t, f.q, gone.ID, "Gone")
	tmStays := testutil.SeedTM(t, f.q, stays.ID, "Stays")
	testutil.SeedTMEntriesBulk(t, f.pool, tmGone.ID, "en", "de", 25, func(i int) (string, string) {
		return "Quarterly report section " + strconv.Itoa(i), "x"
	})
	keep := f.entry(t, tmStays.ID, "en", "de", "Quarterly report section 1")
	f.sync(t)
	ctx := context.Background()
	if _, err := f.q.MarkTenantDeleting(ctx, gone.ID); err != nil {
		t.Fatal(err)
	}
	if err := tenantdelete.New(f.pool, nil, nil).Delete(ctx, gone.ID); err != nil {
		t.Fatalf("tenant delete: %v", err)
	}
	if n := testutil.CountRows(t, f.pool, "SELECT count(*) FROM translation_memory WHERE tm_id = $1", tmGone.ID); n != 0 {
		t.Fatalf("purge left %d entries", n)
	}
	f.sync(t)
	counts, err := f.es.CountsByTMForTest(ctx, f.liveIndex(t))
	if err != nil {
		t.Fatal(err)
	}
	if counts[tmGone.ID] != 0 || counts[tmStays.ID] != 1 {
		t.Fatalf("index counts %v: the purged TM must be empty, the other keep its entry %d", counts, keep)
	}
}

func (f *fixture) liveIndex(t *testing.T) string {
	t.Helper()
	live, err := f.es.LiveIndexForTest(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	return live
}

func mustExec(t *testing.T, f *fixture, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// An entry moved to another TM stays searchable there whichever drain takes
// its two outbox rows first: here a job's wait on the new TM takes the
// upsert, and the global drain the delete under the old TM later.
func TestIntegrationDrain_MovedEntryStaysInItsNewTM(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	from := testutil.SeedTM(t, f.q, tenant.ID, "From")
	to := testutil.SeedTM(t, f.q, tenant.ID, "To")
	id := f.entry(t, from.ID, "en", "de", "Moved between memories")
	f.sync(t)
	if _, err := f.pool.Exec(ctx, "UPDATE translation_memory SET tm_id = $1 WHERE id = $2", to.ID, id); err != nil {
		t.Fatal(err)
	}
	if err := f.ix.WaitIndexed(ctx, []int64{to.ID}); err != nil {
		t.Fatalf("WaitIndexed: %v", err)
	}
	f.sync(t)
	l := tmsearch.Lookup{TenantID: tenant.ID, TMID: to.ID, SourceLang: "en", TargetLang: "de", Query: "Moved between memory"}
	if got := f.find(t, l); !slices.Equal(got, []int64{id}) {
		t.Fatalf("found %v in the new TM, want the moved entry", got)
	}
	l.TMID = from.ID
	if got := f.find(t, l); len(got) != 0 {
		t.Fatalf("found %v in the old TM, want nothing", got)
	}
}
