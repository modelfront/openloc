package pipeline_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A line break the translator typed in the editor is a tag the source does
// not have. Sent to Trados and brought back untouched, it is still that line
// break: the segment does not change and gets no history. The segment
// before it has tags of its own, so the file's tag-def ids differ from the
// stored ids.
func TestIntegration_SDLXLIFFExport_TypedLineBreakRoundTrip(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	userID, tenantID := testutil.RegisterUser(t, db.New(pool), "sdl-lb")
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
		`INSERT INTO files (project_id, name, format, storage_path) VALUES ($1, 'alarms.xlf', 'xliff', 'alarms.xlf') RETURNING id`,
		proj.Data.ID).Scan(&fileID); err != nil {
		t.Fatalf("seed file: %v", err)
	}
	const sourceRich = `<x id="1" ctype="x-xml-meta-ref"></x> <x id="2" ctype="lb"></x>Alarm tone for technical alarms`
	const targetRich = `<x id="1" ctype="x-xml-meta-ref"></x> <x id="2" ctype="lb"></x>Ton für<x id="3" ctype="lb" original_tag="br"/>technische Alarme`
	if _, err := pool.Exec(ctx, `
		WITH s AS (
			INSERT INTO segments (file_id, source_text, source_rich_text, segment_key, position, context, word_count)
			VALUES ($1, 'Intro', '<x id="1" ctype="lb"></x>In<x id="2" ctype="lb"></x>tro', 'u0', 0, '', 1),
			       ($1, ' Alarm tone for technical alarms', $2, 'u1', 1, '', 5)
			RETURNING id, segment_key)
		INSERT INTO translations (segment_id, target_language, status, active_text, active_rich_text)
		SELECT id, 'de', 'approved', ' Ton für' || chr(10) || 'technische Alarme', $3 FROM s WHERE segment_key = 'u1'`,
		fileID, sourceRich, targetRich); err != nil {
		t.Fatalf("seed segment: %v", err)
	}

	rec = testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/files/%d/export?lang=de&format=sdlxliff", fileID), nil, userID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	rec = testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport?lang=de", fileID), "alarms_de.sdlxliff", rec.Body.String(), userID, tenantID, "admin")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var result struct {
		Data struct {
			Unchanged     int  `json:"untouched_no_change"`
			ForceRequired bool `json:"force_required"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &result)
	if result.Data.Unchanged != 1 || result.Data.ForceRequired {
		t.Errorf("import result %+v, want the segment unchanged and no force asked", result.Data)
	}

	var rich string
	var history int
	if err := pool.QueryRow(ctx, `
		SELECT t.active_rich_text, (SELECT count(*) FROM translation_history h WHERE h.translation_id = t.id)
		FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.segment_key = 'u1' AND t.target_language = 'de'`, fileID,
	).Scan(&rich, &history); err != nil {
		t.Fatalf("read segment: %v", err)
	}
	if !parser.XLIFFRichTextEqual(rich, targetRich) {
		t.Errorf("target after Update from file\n %s\nwant\n %s", rich, targetRich)
	}
	if history != 0 {
		t.Errorf("Update from file wrote %d history rows for the untouched segment", history)
	}
}
