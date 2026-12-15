package ai

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/segmentprompt"
	"openloc/pkg/extsdk"
)

// The AI review path sends the document context the same way as MT: the
// request's document, explained by the system prompt, marked for the cache.
func TestPredictBatch_SendsDocumentContext(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		objects := make([]string, len(segs))
		for i, s := range segs {
			objects[i] = `{"id":"` + s.ID + `","approved":true,"score":90,"comment":null}`
		}
		return resultsReply(objects...)
	})
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(4))
	if _, err := newTestClient(fe).PredictBatch(context.Background(), PredictConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Mode: ModeQE, Document: document,
	}, []PredictInput{{ID: "1", Source: "src 1", Translation: "t 1"}}); err != nil {
		t.Fatal(err)
	}
	in := fe.requests()[0].in
	if fmt.Sprint(contextIDs(t, in.Document)) != "[0 1 2 3]" {
		t.Errorf("context message ids %v, want the whole file", contextIDs(t, in.Document))
	}
	if !strings.Contains(in.System, `"document_context"`) {
		t.Errorf("system prompt must explain the context message:\n%s", in.System)
	}
	if !in.CacheDocument {
		t.Error("the whole-file context must be marked for the cache")
	}
}

// The project and file tokens reach the model as the job's values, on both
// paths; no token is left for the model to read literally.
func TestSystemPrompt_SubstitutesProjectAndFileTokens(t *testing.T) {
	const prompt = "Project <project_name> (<project_description>) for <customer>, <domain>. File <file_name>.\n<labels>"
	vars := PromptVars{
		ProjectName: "Spring launch", ProjectDescription: "Web copy", FileName: "home.html",
		Customer: "Acme", Domain: "Retail", Labels: "Tier: Gold\nRegion: EU",
	}
	want := "Project Spring launch (Web copy) for Acme, Retail. File home.html.\nTier: Gold\nRegion: EU"

	mt := answering(t, targetsX)
	if _, err := newTestClient(mt).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "k",
		PromptText: prompt, Vars: vars,
	}, texts("hello")); err != nil {
		t.Fatal(err)
	}
	if got := mt.requests()[0].in.System; !strings.HasPrefix(got, want) {
		t.Errorf("MT system prompt:\n%s\nwant it to start with:\n%s", got, want)
	}

	review := answering(t, func([]reqSegment, extsdk.CompleteRequest) string {
		return resultsReply(`{"id":"1","approved":true,"score":90,"comment":null}`)
	})
	if _, err := newTestClient(review).PredictBatch(context.Background(), PredictConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "k",
		PromptText: prompt, Vars: vars, Mode: ModeQE,
	}, []PredictInput{{ID: "1", Source: "a", Translation: "b"}}); err != nil {
		t.Fatal(err)
	}
	if got := review.requests()[0].in.System; !strings.HasPrefix(got, want) {
		t.Errorf("review system prompt:\n%s\nwant it to start with:\n%s", got, want)
	}
}
