package ai

import (
	"context"
	"reflect"
	"testing"

	"openloc/pkg/extsdk"
)

// An engine row's model parameters reach the integration as saved; the
// integration checks them against the model and maps them onto the vendor's
// request. The host's batch limits never travel.
func TestSettings_ModelParamsReachTheRequest(t *testing.T) {
	fe := answering(t, targetsX)
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-opus-5", APIKey: "sk-ant",
		Settings: Settings{"effort": "xhigh", "max_tokens": float64(2048), ParamKeyBatchSegments: float64(5)},
	}, texts("hello")); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"effort": "xhigh", "max_tokens": float64(2048)}
	if got := fe.requests()[0].in.ModelSettings; !reflect.DeepEqual(got, want) {
		t.Errorf("model settings = %v, want %v", got, want)
	}
}

// A row with no model parameters, or only batch limits, sends none.
func TestSettings_NoModelParamsSendNone(t *testing.T) {
	for name, s := range map[string]Settings{
		"unset":             nil,
		"batch limits only": {ParamKeyBatchSegments: float64(5), ParamKeyBatchChars: float64(5000)},
	} {
		fe := answering(t, targetsX)
		if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
			Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk", Settings: s,
		}, texts("hello")); err != nil {
			t.Fatal(err)
		}
		if got := fe.requests()[0].in.ModelSettings; got != nil {
			t.Errorf("%s: model settings = %v, want none", name, got)
		}
	}
}

// The QE+APE path shares the transport, so settings must apply there too.
func TestSettings_ReachThePredictRequest(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		return resultsReply(`{"id":"` + segs[0].ID + `","approved":true,"score":90,"postedit":null,"postedit_approved":null,"postedit_score":null,"comment":null}`)
	})
	if _, err := newTestClient(fe).PredictBatch(context.Background(), PredictConfig{
		Provider: ProviderClaude, Model: "claude-opus-5", APIKey: "sk-ant",
		SourceLang: "en", TargetLang: "de", Mode: ModeQEAPE,
		Settings: Settings{"effort": "low"},
	}, []PredictInput{{ID: "1", Source: "Hello", Translation: "Hallo"}}); err != nil {
		t.Fatal(err)
	}
	if got := fe.requests()[0].in.ModelSettings; !reflect.DeepEqual(got, map[string]any{"effort": "low"}) {
		t.Errorf("want effort=low on the predict request, got %v", got)
	}
}

func TestParseSettings(t *testing.T) {
	if s := ParseSettings(t.Context(), nil); s != nil {
		t.Errorf("nil column → nil settings, got %v", s)
	}
	if s := ParseSettings(t.Context(), []byte(`{}`)); len(s) != 0 {
		t.Errorf("empty object → empty settings, got %v", s)
	}
	if s := ParseSettings(t.Context(), []byte(`{"effort":"high"}`)); s["effort"] != "high" {
		t.Errorf("want effort=high, got %v", s)
	}
	// A corrupt blob must not stop a file from being translated.
	if s := ParseSettings(t.Context(), []byte(`{not json`)); s != nil {
		t.Errorf("unparseable settings → nil, got %v", s)
	}
}
