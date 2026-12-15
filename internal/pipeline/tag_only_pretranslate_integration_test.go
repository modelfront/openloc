package pipeline_test

import (
	"context"
	"testing"

	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// After Clear translations a tag-only segment has no target. Pre-translation
// gives it its source tags back, as the upload does (needs_review, origin
// file_import, a file_import history row), and leaves a locked row and one
// another user holds alone.
func TestIntegrationTranslateFile_RestoresTagOnlyTargets(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenantID, fileID, _ := seedTranslateContextLangs(t, q, []string{"", "", "", "Hello world"}, "en", "fr")
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	exec(`UPDATE segments SET source_rich_text = '<x id="' || position || '"></x>' WHERE file_id = $1 AND source_text = ''`, fileID)
	var ids [4]int64
	rows, err := pool.Query(ctx, `SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1 ORDER BY s.position`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; rows.Next(); i++ {
		if err := rows.Scan(&ids[i]); err != nil {
			t.Fatal(err)
		}
	}
	rows.Close()
	free, locked, held := ids[0], ids[1], ids[2]
	exec(`UPDATE translations SET locked = true WHERE id = $1`, locked)
	job := testutil.SeedJob(t, q, fileID, "fr")
	other := testutil.SeedUser(t, q, tenantID, "holder@test.com", "pass")
	testutil.SeedHold(t, q, tenantID, job.ID, held, other.ID)

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{})
	if _, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}

	type got struct {
		textNull     bool
		rich, origin string
		status       string
		history      int
	}
	read := func(id int64) got {
		t.Helper()
		var g got
		if err := pool.QueryRow(ctx, `SELECT t.active_text IS NULL, coalesce(t.active_rich_text, ''), coalesce(t.origin::text, ''), t.status::text,
			(SELECT count(*) FROM translation_history h WHERE h.translation_id = t.id AND h.kind = 'file_import')
			FROM translations t WHERE t.id = $1`, id).Scan(&g.textNull, &g.rich, &g.origin, &g.status, &g.history); err != nil {
			t.Fatal(err)
		}
		return g
	}
	if g := read(free); g != (got{rich: `<x id="1"></x>`, origin: "file_import", status: "needs_review", history: 1}) {
		t.Errorf("free tag-only row = %+v, want its source tags as a file_import draft", g)
	}
	for name, id := range map[string]int64{"locked": locked, "held": held} {
		if g := read(id); !g.textNull || g.history != 0 {
			t.Errorf("%s tag-only row = %+v, want left without a target", name, g)
		}
	}
}

// Pre-translating a selection restores the tags of the selected tag-only row
// only: the other keeps no target and gets no history row.
func TestIntegrationTranslateFile_SelectionRestoresOnlySelectedTagOnlyRow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenantID, fileID, _ := seedTranslateContextLangs(t, q, []string{"", ""}, "en", "fr")
	if _, err := pool.Exec(ctx, `UPDATE segments SET source_rich_text = '<x id="' || position || '"></x>' WHERE file_id = $1`, fileID); err != nil {
		t.Fatal(err)
	}
	var selected, other int64
	if err := pool.QueryRow(ctx, `SELECT min(t.id), max(t.id) FROM translations t JOIN segments s ON s.id = t.segment_id WHERE s.file_id = $1`, fileID).Scan(&selected, &other); err != nil {
		t.Fatal(err)
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mttest.Integrations{})
	if _, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true, TranslationIDs: []int64{selected}}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	state := func(id int64) (hasTarget bool, history int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT t.active_text IS NOT NULL,
			(SELECT count(*) FROM translation_history h WHERE h.translation_id = t.id AND h.kind = 'file_import')
			FROM translations t WHERE t.id = $1`, id).Scan(&hasTarget, &history); err != nil {
			t.Fatal(err)
		}
		return
	}
	if has, hist := state(selected); !has || hist != 1 {
		t.Errorf("selected row: target %v, history %d; want its tags and one file_import row", has, hist)
	}
	if has, hist := state(other); has || hist != 0 {
		t.Errorf("unselected row: target %v, history %d; want none", has, hist)
	}
}
