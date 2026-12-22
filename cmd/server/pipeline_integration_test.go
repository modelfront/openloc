package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/featureuse"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// A run of the worker, such as the pre-translation of a new project, counts
// in the organization's feature use.
func TestIntegrationWorkerPipeline_CountsFeatureUse(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	p := testutil.SeedProject(t, q, acme.ID, "Brochure", "en", []string{"de"})
	engine := testutil.SeedMTEngine(t, q, acme.ID, "Mock", "mock")
	testutil.SeedMTRouterForProfile(t, q, acme.ID, p.SettingsProfileID, &engine.ID, nil)
	f := testutil.SeedFile(t, q, p.ID, "a.txt", db.FileFormatTxt)
	testutil.SeedTranslation(t, q, testutil.SeedSegment(t, q, f.ID, "Hello", 0).ID, "de", db.TranslationStatusNeedsReview)

	uses := featureuse.New(db.New(pool),
		func(context.Context, int64) (bool, error) { return true, nil },
		func(context.Context) (bool, error) { return true, nil })
	svc := newWorkerPipeline(db.New(pool), pool, nil, nil, uses).SetMTIntegrations(mttest.Integrations{})
	if _, err := svc.TranslateFile(ctx, acme.ID, f.ID, "en", "de", nil, pipeline.TranslatePhases{UseMT: true}); err != nil {
		t.Fatal(err)
	}
	if err := uses.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	var got string
	if err := pool.QueryRow(ctx, `SELECT coalesce(string_agg(feature || ' ' || uses, ', '), 'nothing') FROM feature_use_daily WHERE tenant_id = $1`, acme.ID).Scan(&got); err != nil {
		t.Fatal(err)
	}
	if want := featureuse.MT + " 1"; got != want {
		t.Fatalf("the run counted %s, want %s", got, want)
	}
}
