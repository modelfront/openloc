package ai

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

func fp(v float64) *float64 { return &v }

// engineModels is a vendor list the way an integration answers it: one model
// with a sampling knob and an output cap that takes the schema, one without.
func engineModels() *fakeEngines {
	return &fakeEngines{models: map[string][]extsdk.Model{
		ProviderOpenAI: {
			{ID: "gpt-4o", Label: "GPT-4o", StructuredOutput: true, Params: []extsdk.ParamDef{
				{Key: "temperature", Label: "Temperature", Type: extsdk.ParamNumber, Min: fp(0), Max: fp(2)},
				{Key: "max_tokens", Label: "Max output tokens", Type: extsdk.ParamInteger, Min: fp(1), Max: fp(128000)},
				{Key: "verbosity", Label: "Verbosity", Type: extsdk.ParamEnum, Options: []extsdk.ParamOption{{Value: "low"}, {Value: "high"}}},
			}},
			{ID: "gpt-4-turbo", Label: "GPT-4 Turbo"},
		},
	}}
}

// A model's settings are checked on save against the parameters its
// integration lists: unknown keys, wrong types and out-of-range values are
// refused with a message that names the model, and the batch limits are
// accepted beside the model's own.
func TestValidateModelConfig_ChecksTheListedParams(t *testing.T) {
	ctx := context.Background()
	c := NewCatalog(engineModels(), stubKeys{}, DefaultModelLimit)
	for _, tc := range []struct {
		name    string
		cfg     map[string]any
		wantErr string
	}{
		{"empty is valid", nil, ""},
		{"in range", map[string]any{"temperature": 0.7, "max_tokens": float64(500)}, ""},
		{"batch limits beside the model's own", map[string]any{"temperature": 0.7, ParamKeyBatchSegments: float64(5)}, ""},
		{"unknown key", map[string]any{"top_k": 5.0}, `"top_k" is not a setting the GPT-4o model accepts`},
		{"over the max", map[string]any{"temperature": 3.0}, "Temperature must be ≤ 2"},
		{"under the min", map[string]any{"temperature": -1.0}, "Temperature must be ≥ 0"},
		{"wrong type", map[string]any{"temperature": "hot"}, "Temperature must be a number"},
		{"not a whole number", map[string]any{"max_tokens": 1.5}, "Max output tokens must be a whole number"},
		{"not an option", map[string]any{"verbosity": "max"}, "Verbosity has an invalid value"},
		{"batch size over the max", map[string]any{ParamKeyBatchSegments: float64(MaxBatchSegments + 1)}, "Segments per request must be ≤"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			msg, err := c.ValidateModelConfig(ctx, 1, ProviderOpenAI, testOpenAIModel, "", tc.cfg)
			if err != nil {
				t.Fatal(err)
			}
			if tc.wantErr == "" && msg != "" {
				t.Errorf("want valid, got %q", msg)
			}
			if tc.wantErr != "" && !strings.Contains(msg, tc.wantErr) {
				t.Errorf("message %q, want it to contain %q", msg, tc.wantErr)
			}
		})
	}
	if msg, _ := c.ValidateModelConfig(ctx, 1, ProviderOpenAI, "gpt-4-turbo", "", map[string]any{"temperature": 0.5}); msg == "" {
		t.Error("a listed model with no parameters must refuse a sampling setting")
	}
}

// The combinations a model refuses are the integration's to know: its
// check_settings gets the model and the settings without the batch limits,
// and its message is what the user sees.
func TestValidateModelConfig_AsksTheIntegration(t *testing.T) {
	fe := engineModels()
	fe.settingsMsg = "GPT-4o can't do that"
	c := NewCatalog(fe, stubKeys{}, DefaultModelLimit)
	msg, err := c.ValidateModelConfig(context.Background(), 1, ProviderOpenAI, "gpt-4o", "",
		map[string]any{"temperature": 0.5, ParamKeyBatchSegments: float64(5)})
	if err != nil {
		t.Fatal(err)
	}
	if msg != "GPT-4o can't do that" {
		t.Errorf("message = %q, want the integration's", msg)
	}
	want := []settingsCheck{{provider: ProviderOpenAI, model: "gpt-4o", settings: map[string]any{"temperature": 0.5}}}
	if !reflect.DeepEqual(fe.settings, want) {
		t.Errorf("check_settings got %+v, want %+v", fe.settings, want)
	}

	// A setting the types already refuse never reaches the integration.
	fe.settings = nil
	if msg, _ := c.ValidateModelConfig(context.Background(), 1, ProviderOpenAI, "gpt-4o", "", map[string]any{"temperature": 9.0}); !strings.Contains(msg, "Temperature") {
		t.Errorf("message = %q, want the range error", msg)
	}
	if len(fe.settings) != 0 {
		t.Errorf("a refused setting reached check_settings: %+v", fe.settings)
	}
}

// With no list known (no key yet, or the vendor down) an id cannot be proven
// wrong, so only the batch limits are checked here; the integration still
// checks the rest.
func TestValidateModelConfig_WithoutAListChecksTheBatchLimits(t *testing.T) {
	fe := &fakeEngines{}
	c := NewCatalog(fe, stubKeys{missing: map[int64]bool{1: true}}, DefaultModelLimit)
	msg, err := c.ValidateModelConfig(context.Background(), 1, ProviderOpenAI, "gpt-9", "",
		map[string]any{"temperature": 0.5, ParamKeyBatchSegments: float64(5)})
	if err != nil || msg != "" {
		t.Fatalf("want valid, got %q, %v", msg, err)
	}
	if len(fe.settings) != 1 || fe.settings[0].model != "gpt-9" {
		t.Errorf("check_settings got %+v, want one call for gpt-9", fe.settings)
	}
	if msg, _ := c.ValidateModelConfig(context.Background(), 1, ProviderOpenAI, "gpt-9", "",
		map[string]any{ParamKeyBatchSegments: float64(MaxBatchSegments + 1)}); msg == "" {
		t.Error("a batch size over the max must be refused even with no list")
	}
}

// A server without integrations runs no AI engine: the check stops at types
// and ranges.
func TestValidateModelConfig_NoEngines(t *testing.T) {
	c := NewCatalog(nil, nil, DefaultModelLimit)
	if msg, err := c.ValidateModelConfig(context.Background(), 1, ProviderOpenAI, "gpt-4o", "", map[string]any{ParamKeyBatchSegments: float64(5)}); msg != "" || err != nil {
		t.Errorf("want valid, got %q, %v", msg, err)
	}
}

// Whether a model takes the reply schema is what its integration listed; a
// model the list does not have gets the prose contract.
func TestCatalogSchemaEnforced(t *testing.T) {
	ctx := context.Background()
	c := NewCatalog(engineModels(), stubKeys{}, DefaultModelLimit)
	for model, want := range map[string]bool{"gpt-4o": true, "gpt-4-turbo": false, "gpt-unknown": false} {
		if got := c.SchemaEnforced(ctx, 1, ProviderOpenAI, model, ""); got != want {
			t.Errorf("SchemaEnforced(%s) = %v, want %v", model, got, want)
		}
	}
}

// A new key is checked through its integration, with the endpoint it will
// be used on; the integration's verdict is the answer.
func TestCatalogCheckKey(t *testing.T) {
	fe := &fakeEngines{}
	c := NewCatalog(fe, nil, DefaultModelLimit)
	if err := c.CheckKey(context.Background(), 1, ProviderLangdock, "ld-key", "https://api.langdock.com/openai/eu"); err != nil {
		t.Fatal(err)
	}
	if len(fe.keys) != 1 || fe.keys[0].Token != "ld-key" || fe.keys[0].BaseURL != "https://api.langdock.com/openai/eu" {
		t.Errorf("check_key got %+v, want the key and its endpoint", fe.keys)
	}
	fe.keyErr = errors.New("rejected")
	if err := c.CheckKey(context.Background(), 1, ProviderLangdock, "bad", ""); !errors.Is(err, fe.keyErr) {
		t.Errorf("err = %v, want the integration's", err)
	}
	if err := NewCatalog(nil, nil, DefaultModelLimit).CheckKey(context.Background(), 1, ProviderOpenAI, "k", ""); !errors.Is(err, errNoEngines) {
		t.Errorf("without integrations err = %v, want errNoEngines", err)
	}
}

// ProviderOf finds the provider whose list has a model, and "" for a model
// no list has.
func TestCatalogProviderOf(t *testing.T) {
	c, _ := newTestCatalog(map[string][]extsdk.Model{
		ProviderOpenAI: {{ID: "gpt-5"}},
		ProviderClaude: {{ID: "claude-sonnet-5"}},
	}, 10)
	ctx := context.Background()
	for model, want := range map[string]string{"claude-sonnet-5": ProviderClaude, "gpt-5": ProviderOpenAI, "unknown": ""} {
		if got := c.ProviderOf(ctx, 1, model); got != want {
			t.Errorf("ProviderOf(%q) = %q, want %q", model, got, want)
		}
	}
}

// A model the vendor retires is not offered, but an engine already on it
// still validates.
func TestCatalogHidesADeprecatedModelButAcceptsIt(t *testing.T) {
	c, _ := newTestCatalog(map[string][]extsdk.Model{ProviderOpenAI: {
		{ID: "gpt-5"}, {ID: "gpt-4-0314", Deprecated: true},
	}}, 10)
	if got := ids(c.Models(context.Background(), 1, ProviderOpenAI)); !slices.Equal(got, []string{"gpt-5"}) {
		t.Errorf("offered %v, want only gpt-5", got)
	}
	if !c.Valid(context.Background(), 1, ProviderOpenAI, "gpt-4-0314") {
		t.Error("an engine on a deprecated model must still validate")
	}
}
