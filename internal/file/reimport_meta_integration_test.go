package file_test

import (
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// sdlUnit is one SDLXLIFF trans-unit: id = mrk mid = key; seg holds the
// sdl:seg attributes ("" = no sdl:seg), and after a ">" its content.
type sdlUnit struct{ key, source, target, seg string }

func buildSDLXLIFF(units []sdlUnit) string {
	var b string
	for _, u := range units {
		b += `<trans-unit id="` + u.key + `"><source>` + u.source + `</source>` +
			`<seg-source><mrk mtype="seg" mid="` + u.key + `">` + u.source + `</mrk></seg-source>` +
			`<target><mrk mtype="seg" mid="` + u.key + `">` + u.target + `</mrk></target>`
		if attrs, content, hasContent := strings.Cut(u.seg, ">"); hasContent {
			b += `<sdl:seg-defs><sdl:seg id="` + u.key + `" ` + attrs + `>` + content + `</sdl:seg></sdl:seg-defs>`
		} else if u.seg != "" {
			b += `<sdl:seg-defs><sdl:seg id="` + u.key + `" ` + u.seg + `/></sdl:seg-defs>`
		}
		b += "</trans-unit>\n"
	}
	return `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" xmlns="urn:oasis:names:tc:xliff:document:1.2" version="1.2">
<file original="test.docx" source-language="en" target-language="fr" datatype="x-sdlfilterframework2"><body>
` + b + `</body></file></xliff>`
}

// A manager's re-import applies what the file says about each target, like
// the upload: confirmation (as file_import), lock, origin and score. A target
// whose text is unchanged still takes the file's confirmation and lock, and
// keeps its origin; an Auto-approved one stays Auto-approved. A locked row the
// file keeps locked is skipped, and a target the file says nothing about
// stays a Draft "File" import. Lowering an approval is
// TestIntegrationReimportXLIFF_LoweringApprovedNeedsForce.
func TestIntegrationReimportXLIFF_AppliesSegmentMeta(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportMeta", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "r1", SourceText: "Open", ActiveText: "Ouvre", Status: db.TranslationStatusNeedsReview},
		{Key: "r2", SourceText: "Close", ActiveText: "Ferme", Status: db.TranslationStatusNeedsReview},
		{Key: "r3", SourceText: "Save", ActiveText: "Sauve", Status: db.TranslationStatusApproved, Locked: true},
		{Key: "r4", SourceText: "Quit", ActiveText: "Quitte", Status: db.TranslationStatusNeedsReview},
		{Key: "r5", SourceText: "Keep", ActiveText: "Garder", Status: db.TranslationStatusNeedsReview},
		{Key: "r6", SourceText: "Help", ActiveText: "Aide", Status: db.TranslationStatusNeedsReview},
		{Key: "r8", SourceText: "Done", ActiveText: "Fini", Status: db.TranslationStatusAutoApproved},
	})
	sdlxliff := buildSDLXLIFF([]sdlUnit{
		{"r1", "Open", "Ouvrir", `conf="Translated" origin="tm" percent="100"`},
		{"r2", "Close", "Fermer", `locked="true" conf="Draft" origin="mt"`},
		{"r3", "Save", "Enregistrer", `locked="true" conf="Draft" origin="interactive"`},
		{"r4", "Quit", "Quitter", ""},
		// Same text; the file confirms and locks it.
		{"r5", "Keep", "Garder", `locked="true" conf="Translated" origin="tm" percent="100"`},
		// A translator's own text: no origin.
		{"r6", "Help", "Aider", `conf="Translated" origin="interactive"`},
		// Same text, already auto-approved: confirmed enough, nothing to write.
		{"r8", "Done", "Fini", `conf="Translated" origin="tm" percent="100"`},
	})
	seedQAFinding(t, q, fx, "r1", "r5")

	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.sdlxliff", sdlxliff, fx.AdminID, fx.TenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 4 || res.StatusChanged != 1 || res.Locked != 2 || res.SkippedLocked != 1 || res.UntouchedNoChange != 1 || !res.Applied {
		t.Fatalf("counts: %+v", res)
	}

	checkImportedRows(t, loadImportedRows(t, pool, fx.FileID), map[string]importedRow{
		"r1": {text: "Ouvrir", status: "approved", origin: "tm", confirmedVia: "file_import", percent: 100, history: 1, conf: "Translated", fromFile: true},
		"r2": {text: "Fermer", status: "needs_review", origin: "mt", confirmedVia: "user", percent: -1, locked: true, history: 1, conf: "Draft", fromFile: true},
		"r3": {text: "Sauve", status: "approved", confirmedVia: "user", percent: -1, locked: true},
		"r4": {text: "Quitter", status: "needs_review", origin: "file_import", confirmedVia: "user", percent: -1, history: 1},
		// The text did not change, so its origin stays as it was, and the
		// history records the status, not a file import.
		"r5": {text: "Garder", status: "approved", confirmedVia: "file_import", percent: -1, locked: true, fromFile: true},
		"r6": {text: "Aider", status: "approved", confirmedVia: "file_import", percent: -1, history: 1, conf: "Translated", fromFile: true},
		"r8": {text: "Fini", status: "auto_approved", confirmedVia: "user", percent: -1},
	})
	// A changed text loses its findings; a status-only write keeps them.
	if n := countQA(t, q, fx, "r1"); n != 0 {
		t.Errorf("r1 text changed, so its findings go: got %d", n)
	}
	if n := countQA(t, q, fx, "r5"); n != 1 {
		t.Errorf("r5 text unchanged, so its findings stay: got %d", n)
	}
}

// A linguist's re-import takes the file's text, origin and status, but not its
// locks: locking is a manager's decision, so the result counts them as not
// applied.
func TestIntegrationReimportXLIFF_LinguistGetsStatusNotLocks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	fx := seedReimportFixture(t, pool, q, "ReimportMetaLinguist", "P", []string{"fr"}, "fr", []reimportFixtureRow{
		{Key: "r1", SourceText: "Open", ActiveText: "Ouvre", Status: db.TranslationStatusNeedsReview},
		{Key: "r2", SourceText: "Close", ActiveText: "Ferme", Status: db.TranslationStatusNeedsReview},
		{Key: "r3", SourceText: "Keep", ActiveText: "Garder", Status: db.TranslationStatusNeedsReview},
	})
	linguist := testutil.SeedUserWithRole(t, q, fx.TenantID, "linguist-meta@test.com", "pass", "linguist")
	job := testutil.SeedJob(t, q, fx.FileID, "fr")
	testutil.SeedJobStep(t, q, fx.SettingsProfileID, job.ID, &linguist.ID)

	sdlxliff := buildSDLXLIFF([]sdlUnit{
		{"r1", "Open", "Ouvrir", `conf="Translated" origin="tm" percent="100"`},
		{"r2", "Close", "Fermer", `locked="true" conf="Draft" origin="mt"`},
		{"r3", "Keep", "Garder", `locked="true" conf="Translated" origin="tm" percent="100"`},
	})
	rec := testutil.DoFileUploadWithRole(t, router, reimportPath(fx.FileID, fx.TargetTag, "", ""),
		"reimport.sdlxliff", sdlxliff, linguist.ID, fx.TenantID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if res := decodeStatusResult(t, rec.Body.Bytes()); res.Updated != 2 || res.StatusChanged != 1 || res.Locked != 0 || res.LocksNotApplied != 2 || !res.Applied {
		t.Fatalf("counts: %+v", res)
	}

	checkImportedRows(t, loadImportedRows(t, pool, fx.FileID), map[string]importedRow{
		"r1": {text: "Ouvrir", status: "approved", origin: "tm", confirmedVia: "file_import", percent: 100, history: 1, conf: "Translated", fromFile: true},
		"r2": {text: "Fermer", status: "needs_review", origin: "mt", confirmedVia: "user", percent: -1, history: 1, conf: "Draft", fromFile: true},
		"r3": {text: "Garder", status: "approved", confirmedVia: "file_import", percent: -1, fromFile: true},
	})
}
