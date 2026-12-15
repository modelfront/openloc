package pipeline_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The SDLXLIFF for Trados round-trips through Update from file: a segment
// Trados left alone (tags included) stays as it was, and what the
// translator changed in Trados — text, confirmation, lock and the match
// Trados filled — lands on the segment.
func TestIntegration_SDLXLIFFExport_HTTPRoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	userID, tenantID := testutil.RegisterUser(t, db.New(pool), "sdl")
	rec := testutil.DoRequest(t, router, "POST", "/api/projects", map[string]any{
		"name": "Trados Project", "source_language": "en", "target_languages": []string{"de"},
		"workflow_id": testutil.LibraryWorkflow(t, q, tenantID),
	}, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var proj struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &proj)

	var fileID int64
	if err := pool.QueryRow(ctx,
		`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1, 'manual.docx', 'docx', 'manual.docx') RETURNING id`,
		proj.Data.ID).Scan(&fileID); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	const sourceRich = `Press <g id="1" ctype="bold">Start</g>.`
	const targetRich = `Drücken Sie <g id="1" ctype="bold">Start</g>.`
	if _, err := pool.Exec(ctx, `
		WITH s AS (
			INSERT INTO segments (file_id, source_text, source_rich_text, segment_key, position, context, word_count) VALUES
			($1, 'Press Start.', $2, 'p:1', 0, '', 2),
			($1, 'Hello', NULL, 'p:2', 1, '', 1),
			($1, 'World', NULL, 'p:3', 2, '', 1)
			RETURNING id, segment_key)
		INSERT INTO translations (segment_id, target_language, status, active_text, active_rich_text, origin, tm_match_percent)
		SELECT id, 'de',
			CASE segment_key WHEN 'p:1' THEN 'approved' ELSE 'needs_review' END::translation_status,
			CASE segment_key WHEN 'p:1' THEN 'Drücken Sie Start.' WHEN 'p:2' THEN 'Hallo' END,
			CASE segment_key WHEN 'p:1' THEN $3 END,
			CASE segment_key WHEN 'p:1' THEN 'tm' WHEN 'p:2' THEN 'mt' END::translation_origin,
			CASE segment_key WHEN 'p:1' THEN 87 END
		FROM s`, fileID, sourceRich, targetRich); err != nil {
		t.Fatalf("seed segments: %v", err)
	}

	rec = testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/files/%d/export?lang=de&format=sdlxliff", fileID), nil, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := rec.Header().Get("Content-Disposition"); !strings.Contains(got, "manual_de.sdlxliff") {
		t.Errorf("Content-Disposition %q, want manual_de.sdlxliff", got)
	}
	doc := rec.Body.String()
	for _, want := range []string{`sdl:version="1.0"`, `<trans-unit id="p:1"`, `conf="Translated" origin="tm" percent="87"`, `<g id="1">Start</g>`} {
		if !strings.Contains(doc, want) {
			t.Fatalf("SDLXLIFF lacks %s:\n%s", want, doc)
		}
	}

	// What Trados writes back: p:2 edited and confirmed, p:3 filled from a
	// 100% TM match and locked, p:1 untouched.
	edited := doc
	for _, r := range [][2]string{
		{`<mrk mtype="seg" mid="2">Hallo</mrk></target>`, `<mrk mtype="seg" mid="2">Hallo Welt</mrk></target>`},
		{`<sdl:seg id="2" conf="Draft" origin="mt"/>`, `<sdl:seg id="2" conf="Translated" origin="interactive"/>`},
		{`<target><mrk mtype="seg" mid="3"/></target>`, `<target><mrk mtype="seg" mid="3">Welt</mrk></target>`},
		{`<sdl:seg id="3"/>`, `<sdl:seg id="3" conf="Translated" locked="true" origin="tm" percent="100"/>`},
	} {
		if !strings.Contains(edited, r[0]) {
			t.Fatalf("Trados edit: %s not found in\n%s", r[0], edited)
		}
		edited = strings.Replace(edited, r[0], r[1], 1)
	}

	rec = testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport?lang=de", fileID), "manual_de.sdlxliff", edited, userID, tenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)

	type row struct {
		text, rich, status, origin string
		pct                        *int16
		locked                     bool
	}
	read := func(key string) row {
		var r row
		var text, rich, origin *string
		if err := pool.QueryRow(ctx, `
			SELECT t.active_text, t.active_rich_text, t.status::text, t.origin::text, t.tm_match_percent, t.locked
			FROM translations t JOIN segments s ON s.id = t.segment_id
			WHERE s.file_id = $1 AND s.segment_key = $2 AND t.target_language = 'de'`, fileID, key,
		).Scan(&text, &rich, &r.status, &origin, &r.pct, &r.locked); err != nil {
			t.Fatalf("read %s: %v", key, err)
		}
		for dst, src := range map[*string]*string{&r.text: text, &r.rich: rich, &r.origin: origin} {
			if src != nil {
				*dst = *src
			}
		}
		return r
	}

	if r := read("p:1"); r.rich != targetRich || r.status != "approved" || r.origin != "tm" || r.pct == nil || *r.pct != 87 {
		t.Errorf("untouched tagged segment changed: %+v", r)
	}
	if r := read("p:2"); r.text != "Hallo Welt" || r.status != "approved" || r.locked {
		t.Errorf("p:2 = %+v, want the edited text, approved, unlocked", r)
	}
	if r := read("p:3"); r.text != "Welt" || r.status != "approved" || !r.locked || r.origin != "tm" || r.pct == nil || *r.pct != 100 {
		t.Errorf("p:3 = %+v, want Welt, approved, locked, tm 100", r)
	}
	var history int
	if err := pool.QueryRow(ctx, `
		SELECT count(*) FROM translation_history h JOIN translations t ON t.id = h.translation_id
		JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1 AND s.segment_key = 'p:1'`, fileID).Scan(&history); err != nil {
		t.Fatal(err)
	}
	if history != 0 {
		t.Errorf("Update from file wrote %d history rows for the untouched segment", history)
	}
}

// A linguist may download only the SDLXLIFF of a task assigned to them.
func TestIntegration_SDLXLIFFExport_LinguistNotAssigned(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := setupBilingualExportFixture(t, q, "sdl-ling", "en", []string{"de"})
	seedSegmentWithKey(t, q, f.FileID, "line:1", "Hello", 0)
	linguist := testutil.SeedUserWithRole(t, q, f.TenantID, "ling-sdl@test.com", "pass", "linguist")
	router := apptest.NewTestRouter(pool)

	rec := testutil.DoRequestWithRole(t, router, "GET", fmt.Sprintf("/api/files/%d/export?lang=de&format=sdlxliff", f.FileID), nil, linguist.ID, f.TenantID, "linguist")
	if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
		t.Fatalf("an unassigned linguist must be refused the SDLXLIFF with 403 or 404, got %d: %s", rec.Code, rec.Body.String())
	}
}
