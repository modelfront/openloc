package testutil

import (
	"context"
	"errors"
	"strings"
	"sync"

	"openloc/internal/extension"
	"openloc/internal/llmdebug"
	"openloc/pkg/extsdk"
)

// FakeEngines stands in for the AI vendors' integrations, so core and
// pipeline tests run without a module or a vendor. The vendor rules
// themselves are tested in the integrations' own golden tests.
//
// Models answers a fixed catalog; Complete answers through Reply. Calls
// records every complete request in order. Safe for concurrent use.
type FakeEngines struct {
	// Reply answers complete; nil fails every call.
	Reply func(provider string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error)
	// ModelsErr fails every models call when set.
	ModelsErr error
	// KeyErr is what check_key answers.
	KeyErr error
	// SettingsMsg is what check_settings answers.
	SettingsMsg string

	mu    sync.Mutex
	calls []EngineCall
}

// EngineCall is one complete request FakeEngines received.
type EngineCall struct {
	TenantID int64
	Provider string
	Key      extension.EngineKey
	Request  extsdk.CompleteRequest
	Log      llmdebug.Entry
	// LogTenantID is the org whose LLM call log the call lands in, read
	// from the context the way the integrations' runtime reads it.
	LogTenantID int64
}

// Calls returns the complete requests so far.
func (f *FakeEngines) Calls() []EngineCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]EngineCall(nil), f.calls...)
}

func (f *FakeEngines) Complete(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, in extsdk.CompleteRequest, log llmdebug.Entry) (extsdk.CompleteResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, EngineCall{TenantID: tenantID, Provider: provider, Key: key, Request: in, Log: log,
		LogTenantID: llmdebug.MetaFromContext(ctx).TenantID})
	f.mu.Unlock()
	if f.Reply == nil {
		return extsdk.CompleteResponse{}, errors.New("fake engines: no reply set")
	}
	return f.Reply(provider, in)
}

func (f *FakeEngines) Models(_ context.Context, _ int64, provider string, _ extension.EngineKey, deployments []extsdk.Deployment) ([]extsdk.Model, error) {
	if f.ModelsErr != nil {
		return nil, f.ModelsErr
	}
	if provider == "azure" {
		var out []extsdk.Model
		for _, d := range deployments {
			if m, ok := findModel(fakeCatalog["openai"], d.BaseModel); ok {
				m.ID, m.Label = d.Name, d.Name+" ("+d.BaseModel+")"
				out = append(out, m)
			}
		}
		return out, nil
	}
	return fakeCatalog[provider], nil
}

func (f *FakeEngines) CheckSettings(context.Context, int64, string, string, string, map[string]any) (string, error) {
	return f.SettingsMsg, nil
}

func (f *FakeEngines) CheckEngineKey(context.Context, int64, string, extension.EngineKey) error {
	return f.KeyErr
}

func findModel(ms []extsdk.Model, id string) (extsdk.Model, bool) {
	for _, m := range ms {
		if m.ID == strings.ToLower(strings.TrimSpace(id)) {
			return m, true
		}
	}
	return extsdk.Model{}, false
}

func fp(v float64) *float64 { return &v }

// The fake catalog's parameters: one sampling knob and an output cap, and a
// thinking dial on the models that think.
var (
	fakeTemperature = extsdk.ParamDef{Key: "temperature", Label: "Temperature", Type: extsdk.ParamNumber, Min: fp(0), Max: fp(2)}
	fakeMaxTokens   = extsdk.ParamDef{Key: "max_tokens", Label: "Max output tokens", Type: extsdk.ParamInteger, Min: fp(1), Max: fp(128000)}
	fakeEffort      = extsdk.ParamDef{Key: "effort", Label: "Effort", Type: extsdk.ParamEnum,
		Options: []extsdk.ParamOption{{Value: "low", Label: "Low"}, {Value: "high", Label: "High"}}}
)

func fakeModel(id, label string, structured bool, params ...extsdk.ParamDef) extsdk.Model {
	return extsdk.Model{ID: id, Label: label, StructuredOutput: structured, Chat: true, Params: params}
}

// fakeCatalog is the models FakeEngines lists, real ids per vendor, newest
// first.
var fakeCatalog = map[string][]extsdk.Model{
	"openai": {
		fakeModel("gpt-5", "GPT-5", true, fakeEffort, fakeMaxTokens),
		fakeModel("gpt-5-mini", "GPT-5 mini", true, fakeEffort, fakeMaxTokens),
		fakeModel("gpt-4o", "GPT-4o", true, fakeTemperature, fakeMaxTokens),
		fakeModel("gpt-4o-mini", "GPT-4o mini", true, fakeTemperature, fakeMaxTokens),
		fakeModel("gpt-4-turbo", "GPT-4 Turbo", false, fakeTemperature, fakeMaxTokens),
	},
	"claude": {
		fakeModel("claude-opus-5", "Opus 5", true, fakeEffort, fakeMaxTokens),
		fakeModel("claude-sonnet-5", "Sonnet 5", true, fakeEffort, fakeMaxTokens),
		fakeModel("claude-haiku-4-5-20251001", "Haiku 4.5", true, fakeTemperature, fakeMaxTokens),
		fakeModel("claude-fable-5", "Fable 5", true, fakeEffort, fakeMaxTokens),
	},
	"gemini": {
		fakeModel("gemini-3-pro-preview", "Gemini 3 Pro Preview", true, fakeMaxTokens),
		fakeModel("gemini-2.5-pro", "Gemini 2.5 Pro", true, fakeTemperature, fakeMaxTokens),
		fakeModel("gemini-2.5-flash", "Gemini 2.5 Flash", true, fakeTemperature, fakeMaxTokens),
	},
	"langdock": {
		fakeModel("gpt-5-mini", "gpt-5-mini", true, fakeEffort, fakeMaxTokens),
		fakeModel("claude-sonnet-4-6-default", "claude-sonnet-4-6-default", false, fakeTemperature, fakeMaxTokens),
		fakeModel("mistral-large-latest", "mistral-large-latest", false, fakeTemperature, fakeMaxTokens),
	},
}

func (*FakeEngines) IsOwnLanguageModel(context.Context, int64, string) (bool, error) {
	return false, nil
}
