package file_test

import (
	"context"
	"fmt"
	"net/http"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const statusXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:openloc="urn:openloc:xliff">
  <file original="a.txt" source-language="en" target-language="es" datatype="plaintext"><body>
    <trans-unit id="human" openloc:approval="human"><source>Approved by a person</source><target state="translated">Aprobado por una persona</target></trans-unit>
    <trans-unit id="auto" openloc:approval="auto"><source>Approved by the machine</source><target state="translated">Aprobado por la máquina</target></trans-unit>
    <trans-unit id="signed"><source>Signed off</source><target state="signed-off">Firmado</target></trans-unit>
    <trans-unit id="locked" openloc:approval="human" openloc:locked="yes"><source>Locked</source><target state="signed-off">Bloqueado</target></trans-unit>
    <trans-unit id="auto-review" openloc:approval="auto"><source>Auto, then reviewed</source><target state="needs-review-translation">Auto revisado</target></trans-unit>
    <trans-unit id="review"><source>Needs review</source><target state="needs-review-translation">Revisar</target></trans-unit>
    <trans-unit id="nostate"><source>No state at all</source><target>Sin estado</target></trans-unit>
    <trans-unit id="empty"><source>Nothing yet</source><target state="final"></target></trans-unit>
    <trans-unit id="tagged"><source>Press <ph id="1">{0}</ph> now</source><target state="needs-review-translation">Pulse <ph id="1">{0}</ph> ya</target></trans-unit>
  </body></file>
</xliff>`

// An upload takes the status each target has in the file: confirmed is
// Approved from the file, auto-approved stays the machine's, a review level
// confirms without locking, the file's lock flag locks, anything else needs
// review. No approval from a file is eligible for TM, and none records an
// editor. The file's language is the only one stamped: the project's other
// target language starts empty, with no history.
func TestIntegrationUploadBilingualTakesFileStatus(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BilingualStatus")
	user := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@bilingual-status.test", "pass", "project_manager")
	project := testutil.SeedProject(t, q, tenant.ID, "Status upload", "en", []string{"es", "fr"})

	rec := testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "status.xlf", statusXLIFF, user.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)

	got := testutil.TranslationsByKey(t, pool, resp.Data.ID, "es")
	want := map[string]struct {
		status   string
		locked   bool
		imported bool
	}{
		"human":  {"approved", false, true},
		"auto":   {"auto_approved", false, true},
		"signed": {"approved", false, true},
		"locked": {"approved", true, true},
		"review": {"needs_review", false, true},
		// The auto marker on an unconfirmed target never raises it.
		"auto-review": {"needs_review", false, true},
		"nostate":     {"needs_review", false, true},
		"empty":       {"needs_review", false, false},
		"tagged":      {"needs_review", false, true},
	}
	for key, w := range want {
		r, ok := got[key]
		if !ok {
			t.Errorf("%s: no translation", key)
			continue
		}
		if r.Status != w.status || r.Locked != w.locked {
			t.Errorf("%s: status=%s locked=%v, want %s locked=%v", key, r.Status, r.Locked, w.status, w.locked)
		}
		if w.status != "needs_review" && r.ConfirmedVia != "file_import" {
			t.Errorf("%s: confirmed_via=%s, want file_import", key, r.ConfirmedVia)
		}
		if r.EditedBy != nil {
			t.Errorf("%s: edited_by=%d, want none", key, *r.EditedBy)
		}
		if w.imported != (r.Origin == "file_import") {
			t.Errorf("%s: origin=%v, want file_import=%v", key, r.Origin, w.imported)
		}
		wantHistory := []string{}
		if w.imported {
			wantHistory = []string{"file_import"}
		}
		if !slices.Equal(r.History, wantHistory) {
			t.Errorf("%s: history=%v, want %v", key, r.History, wantHistory)
		}
	}

	// Each history row is the uploader's file_import row with the imported
	// text (rich text only for the tagged target).
	rows, err := pool.Query(ctx, `
		SELECT s.segment_key, h.kind::text, coalesce(h.text, ''), h.rich_text IS NOT NULL, h.created_by
		FROM translation_history h
		JOIN translations t ON t.id = h.translation_id
		JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.target_language = 'es'`, resp.Data.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var key, kind, text string
		var rich bool
		var createdBy *int64
		if err := rows.Scan(&key, &kind, &text, &rich, &createdBy); err != nil {
			t.Fatal(err)
		}
		if createdBy == nil || *createdBy != user.ID {
			t.Errorf("%s %s: created_by=%v, want the uploader (%d)", key, kind, createdBy, user.ID)
		}
		if kind != "file_import" || text != got[key].Text || rich != (key == "tagged") {
			t.Errorf("%s %s: text=%q rich=%v, want file_import %q rich=%v", key, kind, text, rich, got[key].Text, key == "tagged")
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}

	fr := testutil.TranslationsByKey(t, pool, resp.Data.ID, "fr")
	if len(fr) != len(want) {
		t.Errorf("fr rows = %d, want %d", len(fr), len(want))
	}
	for key, r := range fr {
		if r.Status != "needs_review" || r.Locked || r.EditedBy != nil || r.Text != "" || r.Origin != "" || len(r.History) != 0 {
			t.Errorf("fr %s: %+v, want an empty row with no history", key, r)
		}
	}

	// TM write-back takes no approval from a file.
	tm, err := q.ListApprovedForTM(ctx, db.ListApprovedForTMParams{FileID: resp.Data.ID, TargetLanguage: "es"})
	if err != nil {
		t.Fatal(err)
	}
	if len(tm) != 0 {
		t.Errorf("TM-eligible rows = %d, want none", len(tm))
	}
}

const statusSDLXLIFF = `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.docx" source-language="en-US" target-language="es-ES" datatype="x-sdlfilterframework2"><body>
    <trans-unit id="tu1">
      <source>First sentence. Second sentence.</source>
      <seg-source><mrk mtype="seg" mid="1">First sentence.</mrk> <mrk mtype="seg" mid="2">Second sentence.</mrk></seg-source>
      <target><mrk mtype="seg" mid="1">Primera frase.</mrk> <mrk mtype="seg" mid="2">Segunda frase.</mrk></target>
      <sdl:seg-defs><sdl:seg id="1" conf="Translated"/><sdl:seg id="2" conf="Draft"/></sdl:seg-defs>
    </trans-unit>
    <trans-unit id="tu2">
      <source>Third sentence.</source>
      <seg-source><mrk mtype="seg" mid="3">Third sentence.</mrk></seg-source>
      <target><mrk mtype="seg" mid="3">Tercera frase.</mrk></target>
      <sdl:seg-defs><sdl:seg id="3" conf="ApprovedSignOff"/></sdl:seg-defs>
    </trans-unit>
  </body></file>
</xliff>`

// An SDLXLIFF confirmed at translator level arrives Approved, a draft needs
// review, and Signed Off arrives Approved: a review level confirms, it does
// not lock.
func TestIntegrationUploadSDLXLIFFConfirmationLevels(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "SDLXLIFFStatus")
	user := testutil.SeedUser(t, q, tenant.ID, "owner@sdlxliff-status.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "SDLXLIFF upload", "en", []string{"es"})

	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "a.docx.sdlxliff", "application/octet-stream", statusSDLXLIFF, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)

	got := testutil.TranslationsByKey(t, pool, resp.Data.ID, "es")
	for key, w := range map[string]struct {
		status string
		locked bool
	}{
		"tu1:1": {"approved", false},
		"tu1:2": {"needs_review", false},
		"tu2":   {"approved", false},
	} {
		if r := got[key]; r.Status != w.status || r.Locked != w.locked {
			t.Errorf("%s: status=%s locked=%v, want %s locked=%v", key, r.Status, r.Locked, w.status, w.locked)
		}
	}
}

// The translation insert goes out in batches of 500 rows. An upload across
// that boundary (300 units × 2 languages) stores every row once, with the
// file's targets and their history on the file's language only.
func TestIntegrationUploadBilingual_InsertBatchBoundary(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BatchBoundary")
	user := testutil.SeedUser(t, q, tenant.ID, "owner@batch-boundary.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Batch boundary", "en", []string{"de", "fr"})

	units := scaleUnits(300)
	rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID),
		"boundary.xliff", []byte(buildXLIFF(t, "en", "de", units)), nil, user.ID, tenant.ID, "")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)

	if n := testutil.CountRows(t, pool, `
		SELECT count(*) FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1`, resp.Data.ID); n != 600 {
		t.Fatalf("translations = %d, want 600 (300 units × 2 languages)", n)
	}
	de := testutil.TranslationsByKey(t, pool, resp.Data.ID, "de")
	fr := testutil.TranslationsByKey(t, pool, resp.Data.ID, "fr")
	for _, u := range units {
		d, f := de[u.Key], fr[u.Key]
		hasTarget := u.Target != ""
		wantHistory := 0
		if hasTarget {
			wantHistory = 1
		}
		if d.Status != "needs_review" || (d.Text != "") != hasTarget || (d.Origin == "file_import") != hasTarget || len(d.History) != wantHistory {
			t.Errorf("de %s: %+v, want target=%v", u.Key, d, hasTarget)
		}
		if f.Status != "needs_review" || f.Text != "" || f.Origin != "" || len(f.History) != 0 {
			t.Errorf("fr %s: %+v, want an empty row with no history", u.Key, f)
		}
	}
}
