package pipeline_test

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/segmentprompt"
	"openloc/internal/testutil"
	"openloc/internal/tmsearch"
	"openloc/internal/translationmemory"
)

// A QE+APE prompt that carries <tm_match> looks up a batch's TM matches in
// one search of the index and one read of the rows, not one per segment, and
// every segment's prompt still carries its scored match.
func TestIntegrationRunAIStep_TMMatchLookupsAreOneSearchPerBatch(t *testing.T) {
	engines := usageStub(t, func(string) string { return `"approved":true,"score":95` })
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()

	for i := 1; i <= 4; i++ {
		seg := testutil.SeedSegment(t, e.q, e.file.ID, "Hello world.", int32(i))
		testutil.SeedTranslation(t, e.q, seg.ID, "fr", db.TranslationStatusNeedsReview)
	}
	if _, err := e.pool.Exec(ctx, `
		UPDATE translations t SET active_text = 'MT text', origin = 'mt'
		FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`, e.file.ID); err != nil {
		t.Fatalf("seed MT text: %v", err)
	}
	tm := testutil.SeedTMWithLangs(t, e.q, e.tenant.ID, "Prompt TM", "en", []string{"fr"})
	testutil.SeedTMAssignment(t, e.q, e.project.SettingsProfileID, tm.ID, "read", 0)
	testutil.SeedTMEntry(t, e.q, tm.ID, "en", "fr", "Hello world", "Bonjour le monde")

	prompt, err := e.q.CreateAIPrompt(ctx, db.CreateAIPromptParams{
		TenantID: e.tenant.ID, Name: "TM-aware reviewer", PromptText: "Review.", OutStatus: true,
		SegmentContext: []string{segmentprompt.KeyTMMatch},
	})
	if err != nil {
		t.Fatal(err)
	}
	engine, err := e.q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: e.tenant.ID, Name: "TM-aware", Purpose: "qe_ape"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.q.CreateAIEngineRow(ctx, db.CreateAIEngineRowParams{
		EngineID: engine.ID, SourceLang: "en", TargetLangs: []string{"fr"},
		SystemPromptID: &prompt.ID, TokenID: &e.tokenID, Model: "gpt-4o-mini", Settings: []byte("{}"),
	}); err != nil {
		t.Fatal(err)
	}
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)

	ts := tmSearch(t, e.pool)
	finder := &countingFinder{inner: ts.Client}
	cpool, log := testutil.CountingPool(t)
	svc := pipeline.NewService(db.New(cpool), pipeline.NewPgxTxRunner(cpool), nil).SetTMSearch(finder, ts.Index)
	if _, err := svc.ConfigureAI(testutil.TestAISecretsKey, engines, testutil.TestAICatalogWith(e.pool, engines), nil, nil); err != nil {
		t.Fatalf("ConfigureAI: %v", err)
	}
	log.Reset()
	res, err := svc.RunAIStep(ctx, e.tenant.ID, job.ID, nil)
	if err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	if res.Total != 5 {
		t.Fatalf("reviewed %d segments, want 5", res.Total)
	}
	if finder.calls != 1 || finder.lookups != 5 {
		t.Fatalf("%d searches with %d lookups for one batch of 5 segments, want 1 search of 5", finder.calls, finder.lookups)
	}
	if n := log.Count("GetTMEntriesByIDs"); n != 1 {
		t.Errorf("candidate rows read %d times for one batch, want once", n)
	}
	var sent strings.Builder
	for _, c := range engines.Calls() {
		sent.WriteString(c.Request.User)
	}
	if n := strings.Count(sent.String(), "Bonjour le monde"); n != 5 {
		t.Errorf("the TM match reached %d of 5 segment prompts", n)
	}
	if n := strings.Count(sent.String(), `Bonjour le monde","score":`); n != 5 {
		t.Errorf("%d of 5 TM matches carry a score: %s", n, sent.String())
	}
}

// countingFinder counts the searches and lookups that reach the index.
type countingFinder struct {
	inner          translationmemory.CandidateFinder
	calls, lookups int
}

func (f *countingFinder) Find(ctx context.Context, lookups []tmsearch.Lookup) ([][]tmsearch.Hit, error) {
	f.calls++
	f.lookups += len(lookups)
	return f.inner.Find(ctx, lookups)
}
