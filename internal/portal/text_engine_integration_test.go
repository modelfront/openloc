package portal_test

import (
	"context"
	"testing"

	"openloc/internal/pipeline"
	"openloc/internal/portal"
)

// engineStub stands for the pipeline and answers with a fixed engine.
type engineStub struct{ out pipeline.TextOutput }

func (e engineStub) TranslateText(_ context.Context, in pipeline.TextInput) (pipeline.TextOutput, error) {
	out := e.out
	out.Text = in.Text
	return out, nil
}

// A text's usage row says which kind of engine made it: "mt", "ai", or none
// when the TMs covered the whole text.
func TestIntegrationPortalTextUsageNamesTheEngineKind(t *testing.T) {
	f := newFixture(t)
	f.enable(nil)
	svc := portal.NewService(f.q, f.pool, nil)
	for _, out := range []pipeline.TextOutput{
		{EngineName: "DeepL", Segments: 1},
		{EngineName: "GPT", AIEngine: true, Segments: 1},
		{Segments: 1, TMSegments: 1},
	} {
		if _, err := svc.TranslateText(t.Context(), engineStub{out}, f.tenant, f.req, portal.TextInput{
			Source: "en", Targets: []string{"fr"}, Text: "Hello.",
		}); err != nil {
			t.Fatal(err)
		}
	}
	for cond, want := range map[string]int{"engine = 'mt'": 1, "engine = 'ai'": 1, "engine IS NULL": 1} {
		if n := f.count(`SELECT count(*) FROM portal_text_usage WHERE ` + cond); n != want {
			t.Errorf("usage rows with %s = %d, want %d", cond, n, want)
		}
	}
}
