package tmsearch_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// A pending entry is a candidate only for the project that wrote it: another
// project, and a lookup with no project, find the confirmed entries alone.
func TestIntegrationFind_PendingEntryStaysInItsProject(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	own := testutil.SeedProject(t, f.q, tenant.ID, "Own", "en", []string{"de"})
	other := testutil.SeedProject(t, f.q, tenant.ID, "Other", "en", []string{"de"})
	confirmed := f.entry(t, tm.ID, "en", "de", "Reset your password now")
	pending := f.entry(t, tm.ID, "en", "de", "Reset your password today")
	mustExec(t, f, "UPDATE translation_memory SET status = 'pending', project_id = $2 WHERE id = $1", pending, own.ID)
	f.sync(t)

	look := func(projectID int64) tmsearch.Lookup {
		return tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Reset your password", ProjectID: projectID}
	}
	if got, want := f.find(t, look(own.ID)), []int64{confirmed, pending}; !slices.Equal(got, want) {
		t.Fatalf("own project found %v, want %v", got, want)
	}
	if got, want := f.find(t, look(other.ID)), []int64{confirmed}; !slices.Equal(got, want) {
		t.Fatalf("another project found %v, want only the confirmed %v", got, want)
	}
	if got, want := f.find(t, look(0)), []int64{confirmed}; !slices.Equal(got, want) {
		t.Fatalf("a lookup with no project found %v, want only the confirmed %v", got, want)
	}
}

// A change of status or project_id queues a reindex, so the index follows a
// pending entry that is confirmed (every project sees it) or that moves to
// another project.
func TestIntegrationOutbox_StatusAndProjectChangesReachTheIndex(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	a := testutil.SeedProject(t, f.q, tenant.ID, "A", "en", []string{"de"})
	b := testutil.SeedProject(t, f.q, tenant.ID, "B", "en", []string{"de"})
	id := f.entry(t, tm.ID, "en", "de", "Open the billing page")
	mustExec(t, f, "UPDATE translation_memory SET status = 'pending', project_id = $2 WHERE id = $1", id, a.ID)
	upsert := fmt.Sprintf("%d:upsert", id)
	if got, want := f.outbox(t), []string{upsert, upsert}; !slices.Equal(got, want) {
		t.Fatalf("after the status change: %v, want %v", got, want)
	}
	f.sync(t)

	look := func(projectID int64) tmsearch.Lookup {
		return tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Open the billing page", ProjectID: projectID}
	}
	if got := f.find(t, look(b.ID)); len(got) != 0 {
		t.Fatalf("project B found A's pending entry: %v", got)
	}

	mustExec(t, f, "UPDATE translation_memory SET project_id = $2 WHERE id = $1", id, b.ID)
	if got, want := f.outbox(t), []string{upsert}; !slices.Equal(got, want) {
		t.Fatalf("after the project change: %v, want %v", got, want)
	}
	f.sync(t)
	if got, want := f.find(t, look(b.ID)), []int64{id}; !slices.Equal(got, want) {
		t.Fatalf("project B found %v after the move, want %v", got, want)
	}
	if got := f.find(t, look(a.ID)); len(got) != 0 {
		t.Fatalf("project A still finds the moved entry: %v", got)
	}

	mustExec(t, f, "UPDATE translation_memory SET status = 'confirmed' WHERE id = $1", id)
	f.sync(t)
	if got, want := f.find(t, look(a.ID)), []int64{id}; !slices.Equal(got, want) {
		t.Fatalf("project A found %v once confirmed, want %v", got, want)
	}

	// A confirmed entry's project is not in the index: relinking it, as a
	// job completion or a project purge does, queues nothing.
	mustExec(t, f, "UPDATE translation_memory SET project_id = $2 WHERE id = $1", id, a.ID)
	mustExec(t, f, "UPDATE translation_memory SET project_id = NULL WHERE id = $1", id)
	if got := f.outbox(t); len(got) != 0 {
		t.Fatalf("relinking a confirmed entry queued %v", got)
	}
}

// The first start after the mapping gained status and project_id: the live
// index of the previous schema keeps serving while the rebuild fills. Its
// documents (no status) are still found, the drain's writes to it are taken
// (not refused by its strict mapping), and another project's pending entry
// written meanwhile is not a candidate there.
func TestIntegrationEnsure_PreviousSchemaIndexServesTheRebuild(t *testing.T) {
	f := newBareFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	own := testutil.SeedProject(t, f.q, tenant.ID, "Own", "en", []string{"de"})
	other := testutil.SeedProject(t, f.q, tenant.ID, "Other", "en", []string{"de"})
	old := f.entry(t, tm.ID, "en", "de", "Export the yearly report")
	mustExec(t, f, "DELETE FROM tm_index_outbox")
	live, err := f.ix.CreatePreviousSchemaLiveForTest(ctx, tmsearch.PreviousSchemaDoc{
		ID: old, TMID: tm.ID, TenantID: tenant.ID, SourceLang: "en", TargetLang: "de", SourceText: "Export the yearly report",
	})
	if err != nil {
		t.Fatal(err)
	}
	if backfill, err := f.ix.Ensure(ctx); err != nil || !backfill {
		t.Fatalf("Ensure = %v, %v; want a rebuild", backfill, err)
	}

	look := func(projectID int64) tmsearch.Lookup {
		return tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Export the yearly report", ProjectID: projectID}
	}
	if got, want := f.find(t, look(own.ID)), []int64{old}; !slices.Equal(got, want) {
		t.Fatalf("during the rebuild found %v, want the old document %v", got, want)
	}
	pending := f.entry(t, tm.ID, "en", "de", "Export the yearly reports")
	mustExec(t, f, "UPDATE translation_memory SET status = 'pending', project_id = $2 WHERE id = $1", pending, own.ID)
	if res := f.sync(t); res.Rejected != 0 || res.Written != 2 {
		t.Fatalf("drain during the rebuild: %+v, want both outbox rows (insert, update) written and none refused", res)
	}
	if got, want := f.find(t, look(other.ID)), []int64{old}; !slices.Equal(got, want) {
		t.Fatalf("another project found %v during the rebuild, want %v", got, want)
	}
	if got, want := f.find(t, look(own.ID)), []int64{old, pending}; !slices.Equal(got, want) {
		t.Fatalf("own project found %v during the rebuild, want %v", got, want)
	}

	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if now, err := f.es.LiveIndexForTest(ctx); err != nil || now == live {
		t.Fatalf("live index %q (%v) after the backfill, want a new one", now, err)
	}
	if got, want := f.find(t, look(other.ID)), []int64{old}; !slices.Equal(got, want) {
		t.Fatalf("another project found %v after the swap, want %v", got, want)
	}
}

// An index being built for the previous mapping (a backfill a deploy cut
// off) is dropped, not resumed: this binary's documents carry fields its
// strict mapping refuses. Ensure and tm-reindex both build a fresh one, which
// goes live.
func TestIntegrationEnsure_PreviousSchemaBuildingIsReplaced(t *testing.T) {
	for _, via := range []string{"ensure", "rebuild"} {
		t.Run(via, func(t *testing.T) {
			f := newBareFixture(t)
			ctx := context.Background()
			tenant := testutil.SeedTenant(t, f.q, "acme")
			tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
			id := f.entry(t, tm.ID, "en", "de", "Rename the shared folder")
			if _, err := f.ix.CreateBuildingWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest-1); err != nil {
				t.Fatal(err)
			}
			if via == "ensure" {
				f.ready(t)
			} else if err := f.ix.Rebuild(ctx); err != nil {
				t.Fatalf("Rebuild: %v", err)
			}
			if schema, filled, err := f.es.LiveSchemaForTest(ctx); err != nil || schema != tmsearch.SchemaVersionForTest || filled != schema {
				t.Fatalf("live index mapping %d filled by %d (%v), want %d by %[4]d", schema, filled, err, tmsearch.SchemaVersionForTest)
			}
			f.sync(t)
			look := tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Rename the shared folder"}
			if got := f.find(t, look); !slices.Equal(got, []int64{id}) {
				t.Fatalf("found %v, want [%d]", got, id)
			}
		})
	}
}

// The new fields reach the older live index before its rebuild starts: a
// passing failure stops Ensure, so the next one (every drain runs one) tries
// again; a refused mapping change, which no retry fixes, goes on without it.
func TestIntegrationEnsure_LiveMappingUpdateIsRetried(t *testing.T) {
	ctx := context.Background()
	t.Run("unavailable, then taken", func(t *testing.T) {
		f := newFakeFixture(t)
		f.fake.liveSchema = tmsearch.SchemaVersionForTest - 1
		// The transport sends a 503 twice more itself; all three fail.
		u := http.StatusServiceUnavailable
		f.fake.mappingStatuses = []int{u, u, u, 0}
		if _, err := f.ix.Ensure(ctx); err == nil {
			t.Fatal("Ensure went on after the mapping update failed")
		}
		if f.fake.creates != 0 {
			t.Fatalf("Ensure created %d indices before the live mapping took the new fields", f.fake.creates)
		}
		if backfill, err := f.ix.Ensure(ctx); err != nil || !backfill {
			t.Fatalf("second Ensure = %v, %v; want a rebuild", backfill, err)
		}
		if f.fake.mappingCalls != 4 || f.fake.creates != 1 {
			t.Fatalf("mapping calls %d, creates %d; want 4 and 1", f.fake.mappingCalls, f.fake.creates)
		}
	})
	t.Run("refused", func(t *testing.T) {
		f := newFakeFixture(t)
		f.fake.liveSchema = tmsearch.SchemaVersionForTest - 1
		f.fake.mappingStatuses = []int{http.StatusBadRequest}
		if backfill, err := f.ix.Ensure(ctx); err != nil || !backfill {
			t.Fatalf("Ensure = %v, %v; want a rebuild without the mapping update", backfill, err)
		}
		if f.fake.creates != 1 {
			t.Fatalf("creates %d, want 1", f.fake.creates)
		}
	})
}

// An index of this mapping that an older binary's backfill filled and swapped
// in (a rolling deploy) carries no Filled mark: Ensure rebuilds it, once.
func TestIntegrationEnsure_LiveFilledByAnOlderBinaryIsRebuilt(t *testing.T) {
	f := newBareFixture(t)
	ctx := context.Background()
	if _, err := f.ix.CreateLiveWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest); err != nil {
		t.Fatal(err)
	}
	if backfill, err := f.ix.Ensure(ctx); err != nil || !backfill {
		t.Fatalf("Ensure = %v, %v; want a rebuild", backfill, err)
	}
	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("Backfill: %v", err)
	}
	if schema, filled, err := f.es.LiveSchemaForTest(ctx); err != nil || filled != schema {
		t.Fatalf("live index mapping %d filled by %d (%v), want it marked filled", schema, filled, err)
	}
	if backfill, err := f.ix.Ensure(ctx); err != nil || backfill {
		t.Fatalf("Ensure after the rebuild = %v, %v; want nothing to do", backfill, err)
	}
}

// A newer binary's index, live or being built, is left alone during a
// rolling deploy: no rebuild, no drop.
func TestIntegrationEnsure_NewerMappingIsLeftAlone(t *testing.T) {
	ctx := context.Background()
	t.Run("being built", func(t *testing.T) {
		f := newFixture(t)
		building, err := f.ix.CreateBuildingWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest+1)
		if err != nil {
			t.Fatal(err)
		}
		if backfill, err := f.ix.Ensure(ctx); err != nil || backfill {
			t.Fatalf("Ensure = %v, %v; want nothing to do", backfill, err)
		}
		if got, err := f.es.BuildingIndexForTest(ctx); err != nil || got != building {
			t.Fatalf("index being built %q (%v), want the newer %q kept", got, err, building)
		}
		if err := f.ix.Rebuild(ctx); err == nil {
			t.Fatal("tm-reindex took over a newer server's rebuild")
		}
	})
	t.Run("live", func(t *testing.T) {
		f := newBareFixture(t)
		if _, err := f.ix.CreateLiveWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest+1); err != nil {
			t.Fatal(err)
		}
		if backfill, err := f.ix.Ensure(ctx); err != nil || backfill {
			t.Fatalf("Ensure = %v, %v; want nothing to do", backfill, err)
		}
		if got, err := f.es.BuildingIndexForTest(ctx); err != nil || got != "" {
			t.Fatalf("index being built %q (%v), want none", got, err)
		}
	})
}
