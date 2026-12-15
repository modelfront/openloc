package file_test

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An Import XLIFF writes its changes in a few statements, whatever the number
// of segments it changes: every statement on translations runs its
// statement-level triggers, so one statement per segment does not scale. Half
// the segments come back with a new text, half with the same text, and all of
// them confirmed.
func TestIntegrationReimportXLIFF_WritesDoNotGrowWithSegments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	countPool, log := testutil.CountingPool(t)
	router := apptest.NewTestRouter(countPool)

	reimport := func(n int) (statements int, fx reimportFixture) {
		t.Helper()
		rows := make([]reimportFixtureRow, n)
		units := make([]statusUnit, n)
		for i := range rows {
			key := fmt.Sprintf("u%d", i)
			rows[i] = reimportFixtureRow{Key: key, SourceText: fmt.Sprintf("Source %d", i), ActiveText: fmt.Sprintf("Cible %d", i), Status: db.TranslationStatusNeedsReview}
			units[i] = statusUnit{key: key, source: rows[i].SourceText, target: rows[i].ActiveText, state: "translated"}
			if i%2 == 1 {
				units[i].target = fmt.Sprintf("Cible revue %d", i)
			}
		}
		fx = seedReimportFixture(t, pool, q, fmt.Sprintf("ReimportScale%d", n), "P", []string{"fr"}, "fr", rows)
		log.Reset()
		rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
			"scale.xlf", buildStatusXLIFF(units), fx.AdminID, fx.TenantID, "admin")
		testutil.AssertStatus(t, rec, http.StatusOK)
		if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != n/2 || res.StatusChanged != n-n/2 || !res.Applied {
			t.Fatalf("%d segments: %+v, want %d updated and %d status changes, applied", n, res, n/2, n-n/2)
		}
		return log.Total(), fx
	}

	small, _ := reimport(10)
	large, fx := reimport(300)
	testutil.AssertBoundedGrowth(t, small, large, 10, "300 segments vs 10")

	// Every segment is approved from the file, recorded under the importer; a
	// new text also comes in as a file import, before the approval.
	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for i := 0; i < 300; i++ {
		key := fmt.Sprintf("u%d", i)
		r := got[key]
		text, origin, history := fmt.Sprintf("Cible %d", i), "", []string{"approved"}
		if i%2 == 1 {
			text, origin, history = fmt.Sprintf("Cible revue %d", i), "file_import", []string{"file_import", "approved"}
		}
		if r.Status != "approved" || r.ConfirmedVia != "file_import" || r.EditedBy == nil || *r.EditedBy != fx.AdminID ||
			r.Text != text || r.Origin != origin || !slices.Equal(r.History, history) {
			t.Errorf("%s: %+v, want approved from the file by the importer with text %q, origin %q, history %v", key, r, text, origin, history)
		}
	}
}
