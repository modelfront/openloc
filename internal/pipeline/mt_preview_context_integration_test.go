package pipeline_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// contextStub is an AI integration double that answers every segment with a
// fixed translation. The returned func reads the segments of the last request.
func contextStub(t *testing.T) (*testutil.FakeEngines, func() []map[string]any) {
	t.Helper()
	engines := usageStub(t, func(string) string { return `"target":"Voir les détails."` })
	return engines, func() []map[string]any {
		calls := engines.Calls()
		if len(calls) == 0 {
			return nil
		}
		var segs []map[string]any
		if err := json.Unmarshal([]byte(calls[len(calls)-1].Request.User), &segs); err != nil {
			t.Errorf("user message is not a segment array: %v", err)
		}
		return segs
	}
}

// taggedHelloWorld is the env segment's source with an inline tag; its plain
// source is "Hello world".
const taggedHelloWorld = `<g id="1" ctype="bold">Hello</g> world`

// newTMContextEnv is the usage env with an AI MT engine whose prompt asks for
// the TM match, a TM holding the env segment's source, and the fuzzy TM index. A non-empty
// sourceRichText tags the segment.
func newTMContextEnv(t *testing.T, sourceRichText string) (*aiUsageEnv, func() []map[string]any) {
	t.Helper()
	engines, lastSegments := contextStub(t)
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()
	engine := e.engine(t, "GPT translator", "mt", false)
	if _, err := e.pool.Exec(ctx,
		`UPDATE ai_prompts SET segment_context = '{tm_match}' WHERE tenant_id = $1`, e.tenant.ID); err != nil {
		t.Fatalf("set segment_context: %v", err)
	}
	if sourceRichText != "" {
		if _, err := e.pool.Exec(ctx,
			`UPDATE segments SET source_rich_text = $1 WHERE file_id = $2`, sourceRichText, e.file.ID); err != nil {
			t.Fatalf("tag the segment: %v", err)
		}
	}
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)
	tm := testutil.SeedTMWithLangs(t, e.q, e.tenant.ID, "Main TM", "en", []string{"fr"})
	testutil.SeedTMAssignment(t, e.q, e.project.SettingsProfileID, tm.ID, "read_write", 0)
	testutil.SeedTMEntry(t, e.q, tm.ID, "en", "fr", "Hello world", "Bonjour le monde")
	ts := tmSearch(t, e.pool)
	e.svc.SetTMSearch(ts.ForPipeline())
	// MT preview searches the index as it is, without waiting for it.
	ts.Sync(t)
	return e, lastSegments
}

// assertSentTMMatch checks the one segment sent carries the TM entry with
// score 100, and — for a tagged segment — that the model read the chip labels,
// so the score proves the lookup matched on the plain source.
func assertSentTMMatch(t *testing.T, segs []map[string]any, tagged bool) {
	t.Helper()
	if len(segs) != 1 {
		t.Fatalf("want one segment sent, got %v", segs)
	}
	if source, _ := segs[0]["source"].(string); tagged != strings.Contains(source, "<1>") {
		t.Fatalf("source sent = %q, want chip labels only for a tagged segment", source)
	}
	matches, ok := segs[0]["tm_matches"].([]any)
	if !ok || len(matches) != 1 {
		t.Fatalf("the request must carry the TM match the prompt asks for, sent: %v", segs[0])
	}
	match, _ := matches[0].(map[string]any)
	if match["source"] != "Hello world" || match["target"] != "Bonjour le monde" || match["score"] != float64(100) {
		t.Errorf("tm_matches[0] = %v, want the TM entry with score 100", match)
	}
}

// The editor's MT suggestion sends the same per-segment context as a pipeline
// run: a prompt that asks for the TM match gets it, with its score. A tagged
// segment matches on its plain source, so the chip labels do not lower the
// score. Its tokens count toward the project, like a pipeline run's.
func TestIntegrationMTPreview_SendsPromptContext(t *testing.T) {
	for _, tc := range []struct{ name, rich string }{
		{"plain segment", ""},
		{"tagged segment", taggedHelloWorld},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e, lastSegments := newTMContextEnv(t, tc.rich)

			out, err := e.svc.MTPreview(context.Background(), e.tenant.ID, e.file.ID, "en", "fr", "Hello world", tc.rich, e.tr.ID)
			if err != nil {
				t.Fatalf("MTPreview: %v", err)
			}
			if out.Text != "Voir les détails." {
				t.Fatalf("preview text = %q, want the stub's translation", out.Text)
			}
			assertSentTMMatch(t, lastSegments(), tc.rich != "")

			usage := e.usageRows(t)
			if len(usage) != 1 || usage[0].projectID == nil || *usage[0].projectID != e.project.ID {
				t.Errorf("preview usage = %+v, want one row on project %d", usage, e.project.ID)
			}
		})
	}
}

// A pipeline MT run looks a tagged segment's TM match up by its plain source,
// while the model reads the chip labels.
func TestIntegrationTranslateFile_TaggedSegmentTMMatchUsesPlainSource(t *testing.T) {
	e, lastSegments := newTMContextEnv(t, taggedHelloWorld)

	if _, err := e.svc.TranslateFile(context.Background(), e.tenant.ID, e.file.ID, "en", "fr", nil,
		pipeline.TranslatePhases{UseMT: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	assertSentTMMatch(t, lastSegments(), true)
}

// A glossary concept's definition and domain, and the target term's notes,
// reach the model beside the term, so it can tell two senses of one source
// term apart.
func TestIntegrationMTPreview_TermsCarrySenseInfo(t *testing.T) {
	engines, lastSegments := contextStub(t)
	e := newAIUsageEnv(t, engines)
	ctx := context.Background()
	engine := e.engine(t, "GPT translator", "mt", false)
	if _, err := e.pool.Exec(ctx,
		`UPDATE ai_prompts SET segment_context = '{terms}' WHERE tenant_id = $1`, e.tenant.ID); err != nil {
		t.Fatalf("set segment_context: %v", err)
	}
	testutil.SeedMTRouterForProfile(t, e.q, e.tenant.ID, e.project.SettingsProfileID, nil, &engine.ID)

	tb := testutil.SeedTermBase(t, e.q, e.tenant.ID, "Main glossary", "en", "fr")
	if _, err := e.q.CreateSettingsTermAssignment(ctx, db.CreateSettingsTermAssignmentParams{
		SettingsProfileID: e.project.SettingsProfileID, TermBaseID: tb.ID,
		SourceLanguage: "en", TargetLanguage: "fr", Mode: "read", Priority: 1,
	}); err != nil {
		t.Fatalf("assign term base: %v", err)
	}
	concept, err := e.q.CreateTermConcept(ctx, db.CreateTermConceptParams{
		TermBaseID: tb.ID, Definition: "a planet", Domain: "astronomy",
	})
	if err != nil {
		t.Fatalf("CreateTermConcept: %v", err)
	}
	for _, term := range []db.CreateTermParams{
		{ConceptID: concept.ID, Language: "en", Text: "world", Status: "approved"},
		{ConceptID: concept.ID, Language: "fr", Text: "monde", Status: "approved", Notes: "masculine"},
	} {
		if _, err := e.q.CreateTerm(ctx, term); err != nil {
			t.Fatalf("CreateTerm: %v", err)
		}
	}

	if _, err := e.svc.MTPreview(ctx, e.tenant.ID, e.file.ID, "en", "fr", "Hello world", "", e.tr.ID); err != nil {
		t.Fatalf("MTPreview: %v", err)
	}
	segs := lastSegments()
	if len(segs) != 1 {
		t.Fatalf("want one segment sent, got %v", segs)
	}
	terms, ok := segs[0]["terms"].([]any)
	if !ok || len(terms) != 1 {
		t.Fatalf("the request must carry the glossary term, sent: %v", segs[0])
	}
	got, _ := terms[0].(map[string]any)
	if got["source"] != "world" || got["target"] != "monde" || got["definition"] != "a planet" ||
		got["domain"] != "astronomy" || got["notes"] != "masculine" {
		t.Errorf("terms[0] = %v, want world/monde with definition, domain and notes", got)
	}
}
