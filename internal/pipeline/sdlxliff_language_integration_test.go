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

// A project with both "de" and "de-de" downloads its "de" SDLXLIFF in the
// project's own code: "de-DE" names the other target, so Update from file
// would refuse the file. The "de-de" file names its own region, and both come
// back with Update from file.
func TestIntegration_SDLXLIFFExport_RegionalFormOfAnotherTarget(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	userID, tenantID := testutil.RegisterUser(t, db.New(pool), "sdl-lang")
	rec := testutil.DoRequest(t, router, "POST", "/api/projects", map[string]any{
		"name": "Two Germans", "source_language": "en", "target_languages": []string{"de", "de-de"},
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
	if _, err := pool.Exec(ctx, `
		WITH s AS (INSERT INTO segments (file_id, source_text, segment_key, position, context, word_count)
			VALUES ($1, 'Hello', 'p:1', 0, '', 1) RETURNING id)
		INSERT INTO translations (segment_id, target_language, status, active_text)
		SELECT id, lang, 'needs_review', 'Hallo' FROM s, unnest(ARRAY['de', 'de-de']) AS lang`, fileID); err != nil {
		t.Fatalf("seed segments: %v", err)
	}

	for lang, header := range map[string]string{"de": `target-language="de"`, "de-de": `target-language="de-DE"`} {
		rec = testutil.DoRequest(t, router, "GET", fmt.Sprintf("/api/files/%d/export?lang=%s&format=sdlxliff", fileID, lang), nil, userID, tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		doc := rec.Body.String()
		if !strings.Contains(doc, `source-language="en-US"`) || !strings.Contains(doc, header) {
			t.Errorf("%s download lacks source-language=\"en-US\" or %s:\n%.400s", lang, header, doc)
		}
		rec = testutil.DoFileUploadWithRole(t, router, fmt.Sprintf("/api/files/%d/reimport?lang=%s", fileID, lang),
			"manual_"+lang+".sdlxliff", doc, userID, tenantID, "admin")
		if rec.Code != http.StatusOK {
			t.Errorf("Update from file refused the %s download: %d %s", lang, rec.Code, rec.Body.String())
		}
	}
}
