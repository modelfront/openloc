package file_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// One Import XLIFF writes every new text in one statement, and each row gets
// what a single edit from the file gets: an approval from the file
// (file_import) only where the file confirms the text (an unconfirmed one
// keeps the row's approver), the
// file_import origin in place of a TM match, rich text only for a tagged
// target (none for a plain one, even over a tagged row), and a file_import
// history row with the new text, under the importer.
func TestIntegrationReimportXLIFF_BatchedTextWriteStoresEachRow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportBatchRows", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "confirmed", SourceText: "Save all", ActiveText: "Garder", Status: db.TranslationStatusNeedsReview},
		{Key: "review", SourceText: "Open", ActiveText: "Ouvre", Status: db.TranslationStatusNeedsReview},
		{Key: "tagged-to-plain", SourceText: "Press now", ActiveText: "Pressez {0} ya", ActiveRich: `Pressez <ph id="1">{0}</ph> ya`, Status: db.TranslationStatusNeedsReview},
		{Key: "plain-to-tagged", SourceText: "Press now", ActiveText: "Pulsez", Status: db.TranslationStatusNeedsReview},
	})
	// The first two once carried the assistant's approval; the first came from
	// an 85% TM match.
	if _, err := pool.Exec(ctx, `UPDATE translations SET confirmed_via = 'assistant' WHERE id = ANY($1)`,
		[]int64{fx.TranslationByKey["confirmed"], fx.TranslationByKey["review"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE translations SET origin = 'tm', tm_match_percent = 85, tm_placeables_replaced = 2 WHERE id = $1`,
		fx.TranslationByKey["confirmed"]); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""), "batch.xlf", buildStatusXLIFF([]statusUnit{
		{key: "confirmed", source: "Save all", target: "Garder tout", state: "translated"},
		{key: "review", source: "Open", target: "Ouvrir", state: "needs-review-translation"},
		{key: "tagged-to-plain", source: "Press now", target: "Pressez maintenant"},
		{key: "plain-to-tagged", source: `Press <ph id="1">{0}</ph> now`, target: `Pulsez <ph id="1">{0}</ph> ya`},
	}), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 4 || !res.Applied {
		t.Fatalf("result %+v, want 4 updated, applied", res)
	}

	got := testutil.TranslationsByKey(t, pool, fx.FileID, "fr")
	for key, w := range map[string]struct{ status, confirmedVia string }{
		"confirmed":       {"approved", "file_import"},
		"review":          {"needs_review", "assistant"},
		"tagged-to-plain": {"needs_review", "user"},
		"plain-to-tagged": {"needs_review", "user"},
	} {
		r := got[key]
		if r.Status != w.status || r.ConfirmedVia != w.confirmedVia || r.Origin != "file_import" || r.MatchPercent != "" ||
			r.EditedBy == nil || *r.EditedBy != fx.AdminID {
			t.Errorf("%s: status=%s confirmed_via=%s origin=%q tm=%q edited_by=%d, want %s, %s, file_import, no TM score, the importer (%d)",
				key, r.Status, r.ConfirmedVia, r.Origin, r.MatchPercent, ptr.Deref(r.EditedBy), w.status, w.confirmedVia, fx.AdminID)
		}
	}

	// The import replaces the TM fill, so its placeables count goes too.
	var replaced *int16
	if err := pool.QueryRow(ctx, `SELECT tm_placeables_replaced FROM translations WHERE id = $1`,
		fx.TranslationByKey["confirmed"]).Scan(&replaced); err != nil {
		t.Fatal(err)
	}
	if replaced != nil {
		t.Errorf("tm_placeables_replaced after the import = %d, want NULL", *replaced)
	}

	rows, err := pool.Query(ctx, `
		SELECT s.segment_key, t.active_rich_text, h.text, h.rich_text, h.created_by, h.details->>'source'
		FROM translation_history h
		JOIN translations t ON t.id = h.translation_id
		JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND h.kind = 'file_import'`, fx.FileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	seen := 0
	for rows.Next() {
		var key string
		var activeRich, text, rich, source *string
		var createdBy *int64
		if err := rows.Scan(&key, &activeRich, &text, &rich, &createdBy, &source); err != nil {
			t.Fatal(err)
		}
		seen++
		tagged := key == "plain-to-tagged"
		if (activeRich != nil) != tagged || (rich != nil) != tagged ||
			(tagged && (!strings.Contains(*activeRich, `<ph id="1"`) || *rich != *activeRich)) {
			t.Errorf("%s: active_rich_text=%q (set %v) history rich_text=%q (set %v), want rich text only on the tagged target",
				key, ptr.Deref(activeRich), activeRich != nil, ptr.Deref(rich), rich != nil)
		}
		if text == nil || *text != got[key].Text || createdBy == nil || *createdBy != fx.AdminID || source == nil || *source != "xliff_reimport" {
			t.Errorf("%s file_import history: text=%q created_by=%d source=%q, want %q by the importer (%d) from xliff_reimport",
				key, ptr.Deref(text), ptr.Deref(createdBy), ptr.Deref(source), got[key].Text, fx.AdminID)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if seen != 4 {
		t.Errorf("file_import history rows = %d, want 4", seen)
	}
}
