package tmsearch_test

import (
	"context"
	"errors"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
)

// A rebuild while writes keep coming: searches answer from the old index all
// along, and the new index ends with every entry and none of the deleted ones.
func TestIntegrationRebuild_UnderWritesLosesNothing(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	tmsearch.SetBackfillBatchForTest(t, 10)
	testutil.SeedTMEntriesBulk(t, f.pool, tm.ID, "en", "de", 30, func(i int) (string, string) {
		return "Invoice line number " + strconv.Itoa(i), "x"
	})
	f.sync(t)
	before := f.liveIndex(t)
	probe := tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Invoice line number 29"}
	// The backfill copies this entry in its last batch: only the old index
	// holds it until the swap.
	var probeID int64
	if err := f.pool.QueryRow(ctx, "SELECT id FROM translation_memory WHERE source_text = 'Invoice line number 29'").Scan(&probeID); err != nil {
		t.Fatal(err)
	}

	// Each batch the backfill copies is a moment the rebuild is under way:
	// write, drain and search there, so the overlap is certain.
	writes, searches := 0, 0
	tmsearch.SetAfterBackfillBatch(t, func() error {
		if _, err := f.pool.Exec(ctx, `INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text, created_by, tu_id)
			VALUES ($1, 'en', 'de', $2, 'x', 'test', '')`, tm.ID, "Written during the rebuild "+strconv.Itoa(writes)); err != nil {
			return err
		}
		if _, err := f.pool.Exec(ctx, "DELETE FROM translation_memory WHERE id = (SELECT min(id) FROM translation_memory WHERE tm_id = $1)", tm.ID); err != nil {
			return err
		}
		writes++
		if _, err := f.ix.Drain(ctx); err != nil {
			return err
		}
		hits, err := f.es.Find(ctx, []tmsearch.Lookup{probe})
		if err != nil {
			return err
		}
		if !slices.ContainsFunc(hits[0], func(h tmsearch.Hit) bool { return h.EntryID == probeID }) {
			return errors.New("a search during the rebuild missed an entry only the old index held: the alias moved early")
		}
		searches++
		return nil
	})
	if err := f.ix.Rebuild(ctx); err != nil {
		t.Fatalf("Rebuild: %v", err)
	}
	if writes < 2 || searches < 2 {
		t.Fatalf("fixture: %d writes and %d searches during the rebuild, want both across batches", writes, searches)
	}
	f.sync(t)

	after := f.liveIndex(t)
	if after == before || after == "" {
		t.Fatalf("live index %q after the rebuild, want a new one (was %q)", after, before)
	}
	rep, err := f.ix.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if !rep.OK() {
		t.Fatalf("after the rebuild the check found %+v", rep.Mismatches)
	}
	all, err := f.es.PhysicalIndicesForTest(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 1 {
		t.Fatalf("physical indices after the swap: %v, want only %s", all, after)
	}
}

// A backfill stopped part way goes on from where it stopped: the restart
// copies only what is left, and the index ends complete.
func TestIntegrationBackfill_ResumesWhereItStopped(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	tmsearch.SetBackfillBatchForTest(t, 10)
	testutil.SeedTMEntriesBulk(t, f.pool, tm.ID, "en", "de", 25, func(i int) (string, string) {
		return "Report paragraph " + strconv.Itoa(i), "x"
	})
	// Into the live index now: only the two backfill runs fill the new one.
	f.sync(t)
	if _, err := f.ix.CreateBuildingForTest(ctx); err != nil {
		t.Fatal(err)
	}
	batches := 0
	crash := errors.New("crash after the first batch")
	tmsearch.SetAfterBackfillBatch(t, func() error {
		batches++
		if batches == 1 {
			return crash
		}
		return nil
	})
	if err := f.ix.Backfill(ctx); !errors.Is(err, crash) {
		t.Fatalf("first backfill: %v, want the crash", err)
	}
	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatalf("restarted backfill: %v", err)
	}
	if batches != 3 {
		t.Fatalf("%d batches in all for 25 entries in batches of 10, want 3 (1 + the 2 left), not a restart from the start", batches)
	}
	if rep, err := f.ix.Check(ctx); err != nil || !rep.OK() {
		t.Fatalf("after the resumed backfill: %+v, %v", rep, err)
	}
}

// One drain runs at a time across replicas: while another holds the runner
// lock a drain returns at once, and the holder's own loop drains the queue.
func TestIntegrationDrain_OneRunnerAtATime(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Queued while another drain runs")
	holder := testutil.SessionConn(t, f.pool)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1, 0)", int32(0x746d6964)); err != nil {
		t.Fatal(err)
	}
	res, err := f.ix.Drain(ctx)
	if err != nil || res.Written != 0 {
		t.Fatalf("a drain beside a running one: %+v, %v; want it to return at once", res, err)
	}
	if n := len(f.outbox(t)); n != 1 {
		t.Fatalf("outbox holds %d rows, want the row left for the runner", n)
	}
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1, 0)", int32(0x746d6964)); err != nil {
		t.Fatal(err)
	}
	if res := f.sync(t); res.Written != 1 {
		t.Fatalf("the drain after the lock was let go wrote %d, want 1", res.Written)
	}
}

// The check finds what the index lacks and holds extra, and the repair plus
// a drain puts it right.
func TestIntegrationCheck_RepairFixesDifferences(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	ok := testutil.SeedTM(t, f.q, tenant.ID, "Untouched")
	lost := f.entry(t, tm.ID, "en", "de", "Lost from the index")
	gone := f.entry(t, tm.ID, "en", "de", "Gone from Postgres")
	f.entry(t, ok.ID, "en", "de", "Stays in sync")
	f.sync(t)
	rep, err := f.ix.Check(ctx)
	if err != nil || !rep.OK() {
		t.Fatalf("a synced index: %+v, %v", rep, err)
	}

	// Break it behind the outbox's back: one document dropped from the index,
	// one entry dropped from Postgres without a trace.
	if err := f.es.DeleteDocForTest(ctx, f.liveIndex(t), lost, tm.ID); err != nil {
		t.Fatal(err)
	}
	mustExec(t, f, "ALTER TABLE translation_memory DISABLE TRIGGER tm_index_outbox_delete")
	mustExec(t, f, "DELETE FROM translation_memory WHERE id = $1", gone)
	mustExec(t, f, "ALTER TABLE translation_memory ENABLE TRIGGER tm_index_outbox_delete")

	rep, err = f.ix.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0].TMID != tm.ID || rep.Mismatches[0].MissingSample != 1 {
		t.Fatalf("check found %+v, want one mismatch on TM %d with one missing sample", rep.Mismatches, tm.ID)
	}
	res, err := f.ix.Repair(ctx, rep)
	if err != nil {
		t.Fatal(err)
	}
	if res.Upserts != 1 || res.Deletes != 1 {
		t.Fatalf("repair queued %+v, want 1 upsert and 1 delete", res)
	}
	f.sync(t)
	if rep, err := f.ix.Check(ctx); err != nil || !rep.OK() {
		t.Fatalf("after the repair: %+v, %v", rep, err)
	}
}

// An index built from another database (this one was dropped and created
// again) stops serving at once and is rebuilt from this database.
func TestIntegrationEnsure_ForeignDatabaseIndexIsRebuilt(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	id := f.entry(t, tm.ID, "en", "de", "Export the report")
	f.sync(t)

	mustExec(t, f, "UPDATE tm_index_state SET db_id = gen_random_uuid()")
	if ok, err := f.ix.ReadyForTest(ctx); err != nil || ok {
		t.Fatalf("ready = %v, %v for an index of another database, want false", ok, err)
	}
	backfill, err := f.ix.Ensure(ctx)
	if err != nil || !backfill {
		t.Fatalf("Ensure = %v, %v, want a backfill", backfill, err)
	}
	if _, err := f.es.Find(ctx, []tmsearch.Lookup{{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Export the report"}}); !tmsearch.IsUnavailable(err) {
		t.Fatalf("search during the rebuild: %v, want unavailable", err)
	}
	if err := f.ix.Backfill(ctx); err != nil {
		t.Fatal(err)
	}
	got := f.find(t, tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Export the report"})
	if len(got) != 1 || got[0] != id {
		t.Fatalf("after the rebuild found %v, want [%d]", got, id)
	}
}

// A job's wait indexes its own TMs' queued changes itself, ahead of another
// TM's backlog, which stays queued for the drain; it never waits on a worker.
func TestIntegrationWaitIndexed_DrainsItsOwnTMsFirst(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	mine := testutil.SeedTenant(t, f.q, "mine")
	theirs := testutil.SeedTenant(t, f.q, "theirs")
	tm := testutil.SeedTM(t, f.q, mine.ID, "Main")
	backlog := testutil.SeedTM(t, f.q, theirs.ID, "Big import")
	testutil.SeedTMEntriesBulk(t, f.pool, backlog.ID, "en", "de", 10, func(i int) (string, string) {
		return "Imported sentence number " + strconv.Itoa(i), "x"
	})
	id := f.entry(t, tm.ID, "en", "de", "Queued for this job")

	if err := f.ix.WaitIndexedWithin(ctx, []int64{tm.ID}, 5*time.Second); err != nil {
		t.Fatalf("the wait failed behind another TM's backlog: %v", err)
	}
	got := f.find(t, tmsearch.Lookup{TenantID: mine.ID, TMID: tm.ID, SourceLang: "en", TargetLang: "de", Query: "Queued for this job"})
	if len(got) != 1 || got[0] != id {
		t.Fatalf("after the wait found %v, want [%d]", got, id)
	}
	if n := testutil.CountRows(t, f.pool, "SELECT count(*) FROM tm_index_outbox WHERE tm_id = $1", backlog.ID); n != 10 {
		t.Fatalf("the wait drained %d of the other TM's rows, want none", 10-n)
	}
	if n := testutil.CountRows(t, f.pool, "SELECT count(*) FROM tm_index_outbox WHERE tm_id = $1", tm.ID); n != 0 {
		t.Fatalf("%d of the job's rows still in the outbox after its wait made them searchable, want none", n)
	}
}

// While the index is not ready (here: it belongs to another database), the
// wait gives up with an UnavailableError, never a search of the wrong index.
func TestIntegrationWaitIndexed_NotReadyIsUnavailable(t *testing.T) {
	f := newFixture(t)
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	mustExec(t, f, "UPDATE tm_index_state SET db_id = gen_random_uuid()")
	if err := f.ix.WaitIndexedWithin(context.Background(), []int64{tm.ID}, 300*time.Millisecond); !tmsearch.IsUnavailable(err) {
		t.Fatalf("a wait on an index that is not ready: %v, want an UnavailableError", err)
	}
}

// `server tm-index-check --repair` waits for its changes even while another
// replica's drain holds the runner: it drains once that one lets go, and
// gives up, saying so, when it never does.
func TestIntegrationDrainAll_WaitsForTheOtherRunner(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	f.entry(t, tm.ID, "en", "de", "Queued by a repair")
	holder := testutil.SessionConn(t, f.pool)
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_lock($1, 0)", int32(0x746d6964)); err != nil {
		t.Fatal(err)
	}

	short, cancel := context.WithTimeout(ctx, 300*time.Millisecond)
	defer cancel()
	if err := f.ix.DrainAll(short); err == nil || !strings.Contains(err.Error(), "changes still queued") {
		t.Fatalf("DrainAll beside a runner that never lets go: %v, want it to give up", err)
	}

	tried := make(chan struct{}, 1)
	tmsearch.SetAfterDrainAllTry(t, func() {
		select {
		case tried <- struct{}{}:
		default:
		}
	})
	done := make(chan error, 1)
	go func() {
		long, cancel := context.WithTimeout(ctx, 10*time.Second)
		defer cancel()
		done <- f.ix.DrainAll(long)
	}()
	<-tried // let go only once DrainAll has met the held lock
	if _, err := holder.Exec(ctx, "SELECT pg_advisory_unlock($1, 0)", int32(0x746d6964)); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("DrainAll after the other runner let go: %v", err)
	}
	if n := len(f.outbox(t)); n != 0 {
		t.Fatalf("outbox holds %d rows after DrainAll, want none", n)
	}
}

// A document an older binary wrote during a rolling deploy lacks this
// schema's fields (target_text): the check counts it per TM, and the repair
// plus a drain writes it again, so the reverse lookup finds it.
func TestIntegrationCheck_FindsDocumentsOfAnOlderBinary(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	tenant := testutil.SeedTenant(t, f.q, "acme")
	tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
	ok := testutil.SeedTM(t, f.q, tenant.ID, "Untouched")
	id := f.entry(t, tm.ID, "en", "de", "Reset your password")
	mustExec(t, f, "UPDATE translation_memory SET target_text = 'Setzen Sie Ihr Passwort zurück' WHERE id = $1", id)
	f.entry(t, ok.ID, "en", "de", "Stays in sync")
	f.sync(t)

	if err := f.ix.IndexOlderDocForTest(ctx, tmsearch.PreviousSchemaDoc{
		ID: id, TMID: tm.ID, TenantID: tenant.ID, SourceLang: "en", TargetLang: "de", SourceText: "Reset your password",
	}); err != nil {
		t.Fatal(err)
	}
	reversed := tmsearch.Lookup{TenantID: tenant.ID, TMID: tm.ID, SourceLang: "de", TargetLang: "en", Query: "Setzen Sie Ihr Passwort zurück", Reversed: true}
	if got := f.find(t, reversed); len(got) != 0 {
		t.Fatalf("the older document is found by the reverse lookup: %v", got)
	}

	rep, err := f.ix.Check(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(rep.Mismatches) != 1 || rep.Mismatches[0].TMID != tm.ID || rep.Mismatches[0].Outdated != 1 {
		t.Fatalf("check found %+v, want one mismatch on TM %d with one outdated document", rep.Mismatches, tm.ID)
	}
	if _, err := f.ix.Repair(ctx, rep); err != nil {
		t.Fatal(err)
	}
	f.sync(t)
	if rep, err := f.ix.Check(ctx); err != nil || !rep.OK() {
		t.Fatalf("after the repair: %+v, %v", rep, err)
	}
	if got := f.find(t, reversed); !slices.Equal(got, []int64{id}) {
		t.Fatalf("after the repair the reverse lookup found %v, want [%d]", got, id)
	}
}

// While the live index is not settled (an older mapping, this mapping filled
// by an older binary during a rolling deploy, or a rebuild running) the check
// says so, is not OK, and counts no document as outdated: the rebuild
// replaces them, and a repair now would re-queue every TM for nothing.
func TestIntegrationCheck_UnsettledIndexIsNotJudged(t *testing.T) {
	for _, tc := range []struct {
		name  string
		ready bool // start from a current, filled live index
		live  func(f *fixture, doc tmsearch.PreviousSchemaDoc) error
	}{
		{"older mapping", false, func(f *fixture, doc tmsearch.PreviousSchemaDoc) error {
			_, err := f.ix.CreatePreviousSchemaLiveForTest(context.Background(), doc)
			return err
		}},
		{"this mapping, filled by an older binary", false, func(f *fixture, doc tmsearch.PreviousSchemaDoc) error {
			if _, err := f.ix.CreateLiveWithSchemaForTest(context.Background(), tmsearch.SchemaVersionForTest); err != nil {
				return err
			}
			return f.ix.IndexOlderDocForTest(context.Background(), doc)
		}},
		{"a rebuild running", true, func(f *fixture, doc tmsearch.PreviousSchemaDoc) error {
			if err := f.ix.IndexOlderDocForTest(context.Background(), doc); err != nil {
				return err
			}
			_, err := f.ix.CreateBuildingForTest(context.Background())
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f := newBareFixture(t)
			if tc.ready {
				f.ready(t)
			}
			ctx := context.Background()
			tenant := testutil.SeedTenant(t, f.q, "acme")
			tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
			id := f.entry(t, tm.ID, "en", "de", "Reset your password")
			// An entry the index lacks: a real mismatch an unguarded repair
			// would queue.
			f.entry(t, tm.ID, "en", "de", "Delete the account")
			mustExec(t, f, "DELETE FROM tm_index_outbox")
			if err := tc.live(f, tmsearch.PreviousSchemaDoc{
				ID: id, TMID: tm.ID, TenantID: tenant.ID, SourceLang: "en", TargetLang: "de", SourceText: "Reset your password",
			}); err != nil {
				t.Fatal(err)
			}

			rep, err := f.ix.Check(ctx)
			if err != nil {
				t.Fatal(err)
			}
			if !rep.Unsettled || rep.OK() || len(rep.Mismatches) != 1 {
				t.Fatalf("report %+v: want unsettled, not OK, and the missing entry's TM mismatched", rep)
			}
			for _, m := range rep.Mismatches {
				if m.Outdated != 0 {
					t.Errorf("TM %d counted %d outdated documents in an unsettled index, want 0", m.TMID, m.Outdated)
				}
			}
			// The repair refuses it and queues nothing.
			if _, err := f.ix.Repair(ctx, rep); !errors.Is(err, tmsearch.ErrUnsettled) {
				t.Errorf("Repair = %v, want ErrUnsettled", err)
			}
			if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM tm_index_outbox`); n != 0 {
				t.Errorf("Repair of an unsettled index queued %d rows, want 0", n)
			}
		})
	}
}

// A newer binary's index is not this binary's to judge: the check says so,
// is neither unsettled nor counting outdated documents, and a document a
// newer binary wrote into a settled index is not outdated either.
func TestIntegrationCheck_NewerVersionIsNotJudged(t *testing.T) {
	doc := func(tenantID, tmID, id int64) tmsearch.PreviousSchemaDoc {
		return tmsearch.PreviousSchemaDoc{ID: id, TMID: tmID, TenantID: tenantID, SourceLang: "en", TargetLang: "de", SourceText: "Reset your password"}
	}
	t.Run("newer live index", func(t *testing.T) {
		f := newBareFixture(t)
		ctx := context.Background()
		tenant := testutil.SeedTenant(t, f.q, "acme")
		tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
		id := f.entry(t, tm.ID, "en", "de", "Reset your password")
		f.entry(t, tm.ID, "en", "de", "Delete the account") // the index lacks it
		mustExec(t, f, "DELETE FROM tm_index_outbox")
		if _, err := f.ix.CreateLiveWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest+1); err != nil {
			t.Fatal(err)
		}
		if err := f.ix.IndexOlderDocForTest(ctx, doc(tenant.ID, tm.ID, id)); err != nil {
			t.Fatal(err)
		}
		rep, err := f.ix.Check(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Newer || rep.Unsettled || len(rep.Mismatches) != 1 || rep.Mismatches[0].Outdated != 0 {
			t.Fatalf("report %+v: want newer, settled, the count mismatch and nothing outdated", rep)
		}
		// This binary leaves a newer index alone: the repair refuses and
		// queues nothing.
		if _, err := f.ix.Repair(ctx, rep); !errors.Is(err, tmsearch.ErrNewer) {
			t.Errorf("Repair = %v, want ErrNewer", err)
		}
		if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM tm_index_outbox`); n != 0 {
			t.Errorf("Repair of a newer index queued %d rows, want 0", n)
		}
	})
	t.Run("newer binary's rebuild running", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		tenant := testutil.SeedTenant(t, f.q, "acme")
		tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
		f.entry(t, tm.ID, "en", "de", "Reset your password")
		f.sync(t)
		if _, err := f.ix.CreateBuildingWithSchemaForTest(ctx, tmsearch.SchemaVersionForTest+1); err != nil {
			t.Fatal(err)
		}
		rep, err := f.ix.Check(ctx)
		if err != nil {
			t.Fatal(err)
		}
		if !rep.Newer || rep.Unsettled || !rep.OK() {
			t.Fatalf("report %+v: want newer, settled and OK", rep)
		}
	})
	t.Run("newer document in a settled index", func(t *testing.T) {
		f := newFixture(t)
		ctx := context.Background()
		tenant := testutil.SeedTenant(t, f.q, "acme")
		tm := testutil.SeedTM(t, f.q, tenant.ID, "Main")
		id := f.entry(t, tm.ID, "en", "de", "Reset your password")
		f.sync(t)
		if err := f.ix.IndexNewerDocForTest(ctx, doc(tenant.ID, tm.ID, id)); err != nil {
			t.Fatal(err)
		}
		if rep, err := f.ix.Check(ctx); err != nil || !rep.OK() {
			t.Fatalf("report %+v, %v: want OK (a newer document is not outdated)", rep, err)
		}
	})
}
