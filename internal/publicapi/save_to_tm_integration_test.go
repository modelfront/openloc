package publicapi_test

import (
	"context"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// Save to TM through v1: a person-approved segment lands in the project's
// write TM as a confirmed entry, by job and by file (for the chosen target
// languages); a linguist is refused.
func TestIntegrationV1_SaveToTM(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "SaveToTM")
	ctx := context.Background()
	if _, err := q.CreateSettingsTMAssignment(ctx, db.CreateSettingsTMAssignmentParams{
		SettingsProfileID: f.project.SettingsProfileID, TmID: f.ids["tmID"], Mode: "read_write", Priority: 1,
	}); err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `UPDATE translations SET active_text = 'Hallo Welt.', status = 'approved', confirmed_via = 'user' WHERE id = $1`,
		f.ids["translationID"])

	for _, path := range []string{f.path("/jobs/{jobID}/save-to-tm"), f.path("/files/{fileID}/save-to-tm")} {
		rec := f.client.do(http.MethodPost, path, nil, f.keys["linguist"])
		wantStatus(t, rec, http.StatusForbidden)
	}
	var n int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND source_text = 'Hello world.'`, f.ids["tmID"]).Scan(&n); err != nil || n != 0 {
		t.Fatalf("TM entries after the refused calls: %d (%v), want 0", n, err)
	}

	rec := f.client.do(http.MethodPost, f.path("/jobs/{jobID}/save-to-tm"), map[string]any{"include_unconfirmed": false}, f.keys["project_manager"])
	wantStatus(t, rec, http.StatusOK)
	if sum := testutil.DecodeData[pipeline.TMSaveSummary](t, rec); sum.Written != 1 || sum.TMWrites != 1 {
		t.Fatalf("job summary = %+v, want one segment written once", sum)
	}
	var status string
	if err := pool.QueryRow(ctx, `SELECT status::text FROM translation_memory WHERE tm_id = $1 AND source_text = 'Hello world.' AND target_text = 'Hallo Welt.'`,
		f.ids["tmID"]).Scan(&status); err != nil || status != "confirmed" {
		t.Fatalf("TM entry status = %q (%v), want confirmed", status, err)
	}

	// A target language with no job in the file is refused.
	rec = f.client.do(http.MethodPost, f.path("/files/{fileID}/save-to-tm"), map[string]any{"target_languages": []string{"fr"}}, f.keys["owner"])
	wantStatus(t, rec, http.StatusBadRequest)

	rec = f.client.do(http.MethodPost, f.path("/files/{fileID}/save-to-tm"), map[string]any{"target_languages": []string{"de"}}, f.keys["owner"])
	wantStatus(t, rec, http.StatusOK)
	// The job call already wrote the segment: the file call finds it unchanged.
	if sum := testutil.DecodeData[pipeline.TMSaveSummary](t, rec); sum.Written != 0 || sum.Unchanged != 1 {
		t.Fatalf("file summary = %+v, want the one segment, unchanged", sum)
	}
}
