package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
)

// The document preview demo stores a file of each previewed kind as a real
// upload, with its segments and a few drafts, so the preview has something
// to render in a fresh dev database.
func TestCreatePreviewDemo_StoresEachFileWithDrafts(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	_, userID := seedCoreData(ctx, q)
	seedSecondOrg(ctx, q, userID)
	acme, err := q.GetTenantBySlug(ctx, "acme")
	if err != nil {
		t.Fatal(err)
	}
	store := file.NewMemoryStore()
	if err := createPreviewDemo(ctx, q, pool, store, acme.ID, userID); err != nil {
		t.Fatalf("createPreviewDemo: %v", err)
	}

	rows, err := pool.Query(ctx, `
		SELECT f.name, f.format::text, f.storage_path, count(s.id),
		       count(t.id) FILTER (WHERE t.active_text IS NOT NULL)
		FROM files f JOIN projects p ON p.id = f.project_id
		JOIN segments s ON s.file_id = f.id
		JOIN translations t ON t.segment_id = s.id AND t.target_language = 'fr'
		WHERE p.tenant_id = $1 AND p.name = $2
		GROUP BY f.name, f.format, f.storage_path ORDER BY f.name`, acme.ID, previewDemoProjectName)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	formats := map[string]string{}
	for rows.Next() {
		var name, format, path string
		var segments, drafts int
		if err := rows.Scan(&name, &format, &path, &segments, &drafts); err != nil {
			t.Fatal(err)
		}
		formats[name] = format
		if segments == 0 || drafts == 0 {
			t.Errorf("%s: %d segments, %d drafts; want both", name, segments, drafts)
		}
		if _, err := store.Download(ctx, path); err != nil {
			t.Errorf("%s: not stored: %v", name, err)
		}
	}
	want := map[string]string{
		"app-strings.xlsx": "xlsx", "garden-chair.html": "html", "getting-started.md": "markdown",
		"quarterly-review.pptx": "pptx", "messages.xml": "xml",
	}
	for name, format := range want {
		if formats[name] != format {
			t.Errorf("files = %v, want %v", formats, want)
			break
		}
	}
}
