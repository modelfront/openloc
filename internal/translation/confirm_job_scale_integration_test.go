package translation_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/segmentbulk"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// "Approve all" confirms a job's rows in a few statements per batch: the
// statement count must not grow with the number of rows, while every row is
// still approved, recorded in history and written to TM.
func TestIntegrationConfirmAll_StatementsDoNotGrowWithRows(t *testing.T) {
	run := func(extra int) (statements int, f *confirmFixture) {
		t.Helper()
		f = newConfirmFixture(t)
		countPool, log := testutil.CountingPool(t)
		router := apptest.NewTestRouter(countPool)
		testutil.SeedSegmentsBulk(t, f.pool, f.job.FileID, "es", 100, extra, "Texto")
		log.Reset()
		rec := testutil.DoRequestWithRole(t, router, "POST",
			fmt.Sprintf("/api/jobs/%d/translations/confirm-all", f.job.ID), nil, f.userID, f.tenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		res := decodeResult(t, rec)
		if len(res.Applied) != extra+1 { // the bulk rows and the fixture's draft
			t.Fatalf("applied %d rows, want %d", len(res.Applied), extra+1)
		}
		return log.Total(), f
	}

	small, _ := run(20)
	large, f := run(320)
	testutil.AssertBoundedGrowth(t, small, large, 60, "320 rows vs 20")

	approved := testutil.CountRows(t, f.pool, `
		SELECT count(*) FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.status = 'approved' AND t.active_text = 'Texto' AND t.edited_by = $2`, f.job.FileID, f.userID)
	history := testutil.CountRows(t, f.pool, `
		SELECT count(*) FROM translation_history th JOIN translations t ON t.id = th.translation_id
		JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.active_text = 'Texto' AND th.created_by = $2 AND th.kind IN ('human', 'approved')`, f.job.FileID, f.userID)
	inTM := testutil.CountRows(t, f.pool, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND target_text = 'Texto'`, f.tmID)
	if approved != 320 || history != 320 || inTM != 320 {
		t.Errorf("approved %d, history rows %d, TM entries %d; want 320 of each", approved, history, inTM)
	}
}

// "Approve all" goes through the job in batches and approves all of it: the
// route is not held to the 500-id cap of the selection routes. The job's QA
// scope (project, rules, glossary) is loaded once for the whole run, not once
// per batch.
func TestIntegrationConfirmAll_LoadsTheQAScopeOnce(t *testing.T) {
	f := newConfirmFixture(t)
	countPool, log := testutil.CountingPool(t)
	router := apptest.NewTestRouter(countPool)
	n := 2*segmentbulk.MaxIDs + 1
	testutil.SeedSegmentsBulk(t, f.pool, f.job.FileID, "es", 100, n, "Texto")
	log.Reset()
	rec := testutil.DoRequestWithRole(t, router, "POST",
		fmt.Sprintf("/api/jobs/%d/translations/confirm-all", f.job.ID), nil, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if c := log.Count("ListQARules"); c != 1 {
		t.Errorf("a three-batch approve-all loaded the QA rules %d times, want once", c)
	}

	if res := decodeResult(t, rec); len(res.Applied) != n+1 { // the bulk rows and the fixture's draft
		t.Errorf("applied %d rows, want %d", len(res.Applied), n+1)
	}
	left := testutil.CountRows(t, f.pool, `
		SELECT count(*) FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.target_language = 'es' AND t.status = 'needs_review'
		  AND coalesce(t.active_text, '') <> '' AND NOT t.locked`, f.job.FileID)
	if left != 1 { // only the QA-error row
		t.Errorf("%d translated segments left unapproved, want 1", left)
	}
}
