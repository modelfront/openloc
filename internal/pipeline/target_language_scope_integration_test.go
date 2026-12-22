package pipeline_test

import (
	"context"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt/mttest"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// otherTargets are the extra target languages seeded next to the one under
// test. A phase runs for one target language, so their rows must never leave
// the database.
var otherTargets = []string{"de", "es", "it"}

// The TM and MT phases of a file with four target languages read only the rows
// of the language they translate.
func TestIntegrationTranslateFile_ReadsOnlyItsTargetLanguage(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	sources := []string{"One", "Two", "Three", "Four", "Five"}
	tenantID, fileID, _ := seedTranslateContext(t, q, sources)
	segs, err := q.ListSegmentSourcesByFile(ctx, db.ListSegmentSourcesByFileParams{FileID: fileID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range segs {
		for _, lang := range otherTargets {
			testutil.SeedTranslation(t, q, s.ID, lang, db.TranslationStatusNeedsReview)
		}
	}

	cpool, log := testutil.CountingPool(t)
	svc := pipeline.NewService(db.New(cpool), pipeline.NewPgxTxRunner(cpool), nil).SetMTIntegrations(mttest.Integrations{}).SetTMSearch(tmSearchForPipeline(t, pool))
	log.Reset()
	if _, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.FullPipeline); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}

	for _, name := range []string{"ListTMTargetableByFile", "ListUntranslatedByFile"} {
		if log.Count(name) == 0 {
			t.Fatalf("%s did not run", name)
		}
		if got := log.Rows(name); got > int64(len(sources)) {
			t.Errorf("%s read %d rows, want at most %d (the fr rows only)", name, got, len(sources))
		}
	}
}

// The QE+APE step of a file with four target languages reads only the rows of
// the job's language.
func TestIntegrationRunAIStep_ReadsOnlyItsTargetLanguage(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"approved":true,"score":95` })
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()

	// The env seeds one fr segment; add two more, every segment MT-filled in
	// fr and in the other languages.
	for i := 1; i <= 2; i++ {
		seg := testutil.SeedSegment(t, e.q, e.file.ID, "More text", int32(i))
		testutil.SeedTranslation(t, e.q, seg.ID, "fr", db.TranslationStatusNeedsReview)
	}
	segs, err := e.q.ListSegmentSourcesByFile(ctx, db.ListSegmentSourcesByFileParams{FileID: e.file.ID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range segs {
		for _, lang := range otherTargets {
			testutil.SeedTranslation(t, e.q, s.ID, lang, db.TranslationStatusNeedsReview)
		}
	}
	if _, err := e.pool.Exec(ctx, `
		UPDATE translations t SET active_text = 'MT text', origin = 'mt'
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, e.file.ID); err != nil {
		t.Fatalf("seed MT text: %v", err)
	}

	engine := e.engine(t, "GPT reviewer", "qe_ape", true)
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)

	cpool, log := testutil.CountingPool(t)
	svc := pipeline.NewService(db.New(cpool), pipeline.NewPgxTxRunner(cpool), nil).SetMTIntegrations(mttest.Integrations{})
	if _, err := svc.ConfigureAI(testutil.TestAISecretsKey, engines, testutil.TestAICatalogWith(e.pool, engines), nil, nil); err != nil {
		t.Fatalf("ConfigureAI: %v", err)
	}
	log.Reset()
	res, err := svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
	if err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if res.Total != len(segs) {
		t.Fatalf("reviewed %d segments, want %d", res.Total, len(segs))
	}
	if got := log.Rows("ListPreTranslatedByFile"); got != int64(len(segs)) {
		t.Errorf("ListPreTranslatedByFile read %d rows, want %d (the fr rows only)", got, len(segs))
	}
}

// The TM phase looks up a whole window of segments in one search of the
// index, not one search per segment and TM, and reads no candidate rows
// when nothing matches.
func TestIntegrationTranslateFile_FuzzyLookupsAreOneSearchPerWindow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	sources := make([]string, 60)
	for i := range sources {
		// Unlike each other and the TM entry, so every lookup misses.
		sources[i] = fmt.Sprintf("zq%dxv kw%dpj", i*7919, i*104729)
	}
	tenantID, fileID, tmID := seedTranslateContext(t, q, sources)
	if _, err := q.InsertTM(ctx, db.InsertTMParams{
		TmID: tmID, SourceLanguage: "en", TargetLanguage: "fr",
		SourceText: "Reset your password", TargetText: "Phrase", CreatedBy: "test",
	}); err != nil {
		t.Fatal(err)
	}

	ts := tmSearch(t, pool)
	finder := &countingFinder{inner: ts.Client}
	cpool, log := testutil.CountingPool(t)
	svc := pipeline.NewService(db.New(cpool), pipeline.NewPgxTxRunner(cpool), nil).SetMTIntegrations(mttest.Integrations{}).SetTMSearch(finder, ts.Index)
	log.Reset()
	if _, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseTM: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if finder.calls != 1 || finder.lookups != len(sources) {
		t.Fatalf("%d searches with %d lookups, want 1 search with one lookup per segment (%d)", finder.calls, finder.lookups, len(sources))
	}
	if c := log.Count("GetTMEntriesByIDs"); c != 0 {
		t.Errorf("read candidate rows %d times though nothing matched", c)
	}
}
