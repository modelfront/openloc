package file_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A translator who applies a better TM match in Trados keeps the same text
// but changes the match the file records. The re-import takes that match for
// a row OpenLoc filled from a TM, so the editor shows the file's percent. A
// file that records the row's own match, or an edit of it, changes nothing.
func TestIntegrationReimportSDLXLIFF_SameTextTakesFileMatch(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportMatch", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "better", SourceText: "Open", ActiveText: "Ouvrir", Status: db.TranslationStatusNeedsReview},
		{Key: "same", SourceText: "Close", ActiveText: "Fermer", Status: db.TranslationStatusNeedsReview},
		{Key: "edited", SourceText: "Save", ActiveText: "Enregistrer", Status: db.TranslationStatusNeedsReview},
		{Key: "own", SourceText: "Quit", ActiveText: "Quitter", Status: db.TranslationStatusNeedsReview},
		{Key: "mt", SourceText: "Help", ActiveText: "Aide", Status: db.TranslationStatusNeedsReview},
	})
	if _, err := pool.Exec(context.Background(),
		`UPDATE translations SET origin = 'tm', tm_match_percent = 98 WHERE id = ANY($1)`,
		[]int64{fx.TranslationByKey["better"], fx.TranslationByKey["same"], fx.TranslationByKey["edited"]}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(),
		`UPDATE translations SET origin = 'mt' WHERE id = $1`, fx.TranslationByKey["mt"]); err != nil {
		t.Fatal(err)
	}

	sdlxliff := buildSDLXLIFF([]sdlUnit{
		{"better", "Open", "Ouvrir", `conf="Draft" origin="tm" percent="100"`},
		{"same", "Close", "Fermer", `conf="Draft" origin="tm" percent="98"`},
		{"edited", "Save", "Enregistrer", `conf="Draft" origin="interactive"`},
		// A person's own text keeps having no fill, whatever the file says.
		{"own", "Quit", "Quitter", `conf="Draft" origin="tm" percent="100"`},
		// An MT fill that a TM match in the file replaced with the same text.
		{"mt", "Help", "Aide", `conf="Draft" origin="tm" percent="100"`},
	})
	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.sdlxliff", sdlxliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 0 || res.StatusChanged != 2 || res.UntouchedNoChange != 3 || !res.Applied {
		t.Fatalf("counts: %+v", res)
	}

	checkImportedRows(t, loadImportedRows(t, pool, fx.FileID), map[string]importedRow{
		"better": {text: "Ouvrir", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 100, fromFile: true},
		"same":   {text: "Fermer", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 98},
		"edited": {text: "Enregistrer", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 98},
		"own":    {text: "Quitter", status: "needs_review", confirmedVia: "user", percent: -1},
		"mt":     {text: "Aide", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 100, fromFile: true},
	})
	var fromFile bool
	if err := pool.QueryRow(context.Background(),
		`SELECT match_from_file FROM translations WHERE id = $1`, fx.TranslationByKey["better"]).Scan(&fromFile); err != nil {
		t.Fatal(err)
	}
	if !fromFile {
		t.Error("the file's match must be marked as the file's (match_from_file)")
	}
	// Neither the status nor the lock changed, so the segment's history gets
	// no status event.
	var events int
	if err := pool.QueryRow(context.Background(),
		`SELECT count(*) FROM translation_history WHERE translation_id = $1`, fx.TranslationByKey["better"]).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("a match-only change wrote %d history events, want none", events)
	}
}

// A translator who empties a segment in Trados empties it in OpenLoc: the
// SDLXLIFF records it, either as the segment's state or, when Trados clears
// the segment, as when Trados edited it, in place of the state. A target
// that was empty in the download and stays so records neither, and never
// wipes what OpenLoc translated since.
func TestIntegrationReimportSDLXLIFF_EmptiedTargetClears(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportClear", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "emptied", SourceText: "Open", ActiveText: "Ouvrir", Status: db.TranslationStatusNeedsReview},
		{Key: "cleared", SourceText: "Save", ActiveText: "Enregistrer", Status: db.TranslationStatusNeedsReview},
		{Key: "stale", SourceText: "Close", ActiveText: "Fermer", Status: db.TranslationStatusNeedsReview},
	})
	if _, err := pool.Exec(context.Background(),
		`UPDATE translations SET origin = 'tm', tm_match_percent = 98 WHERE id = $1`, fx.TranslationByKey["emptied"]); err != nil {
		t.Fatal(err)
	}

	sdlxliff := buildSDLXLIFF([]sdlUnit{
		{"emptied", "Open", "", `conf="Draft" origin="interactive"`},
		// What Trados writes for a segment cleared with "Clear target".
		{"cleared", "Save", "", `><sdl:value key="last_modified_by">translator</sdl:value><sdl:value key="modified_on">12/04/2026 11:57:55</sdl:value>`},
		{"stale", "Close", "", `locked="false"`},
	})
	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.sdlxliff", sdlxliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 2 || res.UntouchedNoChange != 1 || !res.Applied {
		t.Fatalf("counts: %+v", res)
	}

	for _, key := range []string{"emptied", "cleared"} {
		var text *string
		var status, kind string
		var origin *string
		if err := pool.QueryRow(context.Background(), `
			SELECT t.active_text, t.status::text, t.origin::text,
			       (SELECT h.kind::text FROM translation_history h WHERE h.translation_id = t.id ORDER BY h.id DESC LIMIT 1)
			FROM translations t WHERE t.id = $1`, fx.TranslationByKey[key]).Scan(&text, &status, &origin, &kind); err != nil {
			t.Fatal(err)
		}
		if text != nil || status != "needs_review" || origin != nil || kind != "cleared" {
			t.Errorf("%s: text=%v status=%s origin=%v history=%s, want no text, needs_review, no origin, cleared", key, text, status, origin, kind)
		}
	}
	if got := loadImportedRows(t, pool, fx.FileID)["stale"]; got.text != "Fermer" {
		t.Errorf("stale target must keep its text, got %q", got.text)
	}
}

// A changed target that holds only tags is new text, not an emptied one: it
// keeps an empty plain text beside its tags, as an upload stores it, and its
// history is a file import.
func TestIntegrationReimportXLIFF_ChangedTagOnlyTargetKeepsText(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportTagOnly", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "tags", SourceText: "", ActiveRich: `<x id="1"/><x id="2"/>`, Status: db.TranslationStatusNeedsReview},
	})
	if _, err := pool.Exec(context.Background(), `UPDATE translations SET active_text = '' WHERE id = $1`, fx.TranslationByKey["tags"]); err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""), "tags.xlf", buildStatusXLIFF([]statusUnit{
		{key: "tags", source: `<x id="1"/><x id="2"/>`, target: `<x id="2"/><x id="1"/>`},
	}), fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 1 || !res.Applied {
		t.Fatalf("counts: %+v", res)
	}

	var text, rich *string
	var kind string
	if err := pool.QueryRow(context.Background(), `
		SELECT t.active_text, t.active_rich_text,
		       (SELECT h.kind::text FROM translation_history h WHERE h.translation_id = t.id ORDER BY h.id DESC LIMIT 1)
		FROM translations t WHERE t.id = $1`, fx.TranslationByKey["tags"]).Scan(&text, &rich, &kind); err != nil {
		t.Fatal(err)
	}
	if text == nil || *text != "" || rich == nil || *rich != `<x id="2"></x><x id="1"></x>` || kind != "file_import" {
		t.Errorf("text=%q rich=%q history=%s, want empty text, the new tags, file_import", ptr.Deref(text), ptr.Deref(rich), kind)
	}
}
