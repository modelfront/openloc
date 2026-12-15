package portal_test

import (
	"context"
	"testing"

	"openloc/internal/pipeline"
	"openloc/internal/portal"
)

// stubTranslator stands for the pipeline: it panics for one language, and
// cancels the request after it has translated another.
type stubTranslator struct {
	panicFor string
	cancel   context.CancelFunc
}

func (s stubTranslator) TranslateText(_ context.Context, in pipeline.TextInput) (pipeline.TextOutput, error) {
	if in.TargetLang == s.panicFor {
		panic("engine blew up")
	}
	if s.cancel != nil {
		s.cancel()
	}
	return pipeline.TextOutput{Text: "[" + in.TargetLang + "] " + in.Text, Segments: 1}, nil
}

// A panic in one language's engine fails that language only; the process
// and the other language go on.
func TestIntegrationPortalTextPanicFailsOneLanguage(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	res, err := svc.TranslateText(t.Context(), stubTranslator{panicFor: "de"}, f.tenant, f.req, portal.TextInput{
		Source: "en", Targets: []string{"fr", "de"}, Text: "Hello.",
	})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, tr := range res.Translations {
		got[tr.Language] = tr.Status
	}
	if got["fr"] != portal.StatusDone || got["de"] != portal.StatusFailed {
		t.Fatalf("statuses = %v, want fr done and de failed", got)
	}
	if n := f.count(`SELECT count(*) FROM portal_text_usage`); n != 1 {
		t.Errorf("usage rows = %d, want only the language that was translated", n)
	}
}

// The usage row of a translated language is written even when the client
// has gone away by then: the engine has done the work.
func TestIntegrationPortalTextUsageOutlivesTheRequest(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	if _, err := svc.TranslateText(ctx, stubTranslator{cancel: cancel}, f.tenant, f.req, portal.TextInput{
		Source: "en", Targets: []string{"fr"}, Text: "Hello.",
	}); err != nil {
		t.Fatal(err)
	}
	if n := f.count(`SELECT count(*) FROM portal_text_usage WHERE user_id = $1`, f.req); n != 1 {
		t.Errorf("usage rows = %d, want 1 though the request was cancelled", n)
	}
}
