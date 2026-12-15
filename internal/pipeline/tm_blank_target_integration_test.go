package pipeline_test

import (
	"context"
	"testing"

	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// A TM entry with no target text fills nothing, exact or fuzzy: the segment
// keeps no target, and the run does not count it.
func TestIntegrationTranslateFile_BlankTMTargetFillsNothing(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenantID, fileID, tmID := seedTranslateContextLangs(t, q, []string{
		"Hello world",
		"The quick brown fox jumps over the lazy dog",
	}, "en", "fr")
	testutil.SeedTMEntry(t, q, tmID, "en", "fr", "Hello world", "   ")
	testutil.SeedTMEntry(t, q, tmID, "en", "fr", "The quick brown fox jumped over the lazy dog", "  ")

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetTMSearch(tmSearchForPipeline(t, pool))
	outcome, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseTM: true})
	if err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if outcome.TMExact != 0 || outcome.TMFuzzy != 0 {
		t.Errorf("outcome = %+v, want nothing filled", outcome)
	}
	var filled int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND t.active_text IS NOT NULL`, fileID).Scan(&filled); err != nil {
		t.Fatal(err)
	}
	if filled != 0 {
		t.Errorf("%d segments got a target from a blank TM entry, want 0", filled)
	}
}
