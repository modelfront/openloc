package ai

import (
	"context"
	"encoding/json"
	"errors"
	"sync"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/llmdebug"
	"openloc/pkg/extsdk"
)

// fakeEngines stands in for the vendors' integrations in this package's
// tests (testutil.FakeEngines is the same for other packages; importing it
// here would be a cycle). reply answers complete; models answers models per
// provider. Every complete request is recorded in order.
type fakeEngines struct {
	reply     func(ctx context.Context, provider string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error)
	models    map[string][]extsdk.Model
	modelsErr error
	// rejectKeys names the keys models answers with a vendor 401.
	rejectKeys map[string]bool
	// beforeModels runs at the start of every models call.
	beforeModels func()
	keyErr       error
	settingsMsg  string

	mu       sync.Mutex
	calls    []fakeCall
	listings int
	settings []settingsCheck
	keys     []extension.EngineKey
}

type fakeCall struct {
	tenantID int64
	provider string
	key      extension.EngineKey
	in       extsdk.CompleteRequest
	log      llmdebug.Entry
}

// settingsCheck is one check_settings call.
type settingsCheck struct {
	provider, model, baseModel string
	settings                   map[string]any
}

func (f *fakeEngines) Complete(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, in extsdk.CompleteRequest, log llmdebug.Entry) (extsdk.CompleteResponse, error) {
	f.mu.Lock()
	f.calls = append(f.calls, fakeCall{tenantID: tenantID, provider: provider, key: key, in: in, log: log})
	f.mu.Unlock()
	if f.reply == nil {
		return extsdk.CompleteResponse{}, errors.New("fake engines: no reply set")
	}
	return f.reply(ctx, provider, in)
}

func (f *fakeEngines) Models(_ context.Context, _ int64, provider string, key extension.EngineKey, deployments []extsdk.Deployment) ([]extsdk.Model, error) {
	if f.beforeModels != nil {
		f.beforeModels()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.listings++
	if f.modelsErr != nil {
		return nil, f.modelsErr
	}
	if f.rejectKeys[key.Token] {
		return nil, &extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: 401, Msg: "invalid API key"}
	}
	if provider != ProviderAzure {
		return f.models[provider], nil
	}
	var out []extsdk.Model
	for _, d := range deployments {
		for _, m := range f.models[ProviderOpenAI] {
			if m.ID == d.BaseModel {
				m.ID = d.Name
				out = append(out, m)
			}
		}
	}
	return out, nil
}

func (f *fakeEngines) CheckSettings(_ context.Context, _ int64, provider, model, baseModel string, settings map[string]any) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.settings = append(f.settings, settingsCheck{provider: provider, model: model, baseModel: baseModel, settings: settings})
	return f.settingsMsg, nil
}

func (f *fakeEngines) CheckEngineKey(_ context.Context, _ int64, _ string, key extension.EngineKey) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.keys = append(f.keys, key)
	return f.keyErr
}

// requests returns the complete requests so far.
func (f *fakeEngines) requests() []fakeCall {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]fakeCall(nil), f.calls...)
}

// listed is how many models calls were made.
func (f *fakeEngines) listed() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.listings
}

// setModelsErr changes what models answers, for a test that changes it
// between calls.
func (f *fakeEngines) setModelsErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.modelsErr = err
}

// textReply is a complete answer that stopped normally with text.
func textReply(text string) extsdk.CompleteResponse {
	return extsdk.CompleteResponse{Text: text, Finish: extsdk.FinishStop}
}

// answering is a fake that answers every request, finished normally, with
// respond's text for the request's segments.
func answering(t *testing.T, respond func(segs []reqSegment, in extsdk.CompleteRequest) string) *fakeEngines {
	t.Helper()
	return &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return textReply(respond(segsOf(t, in), in)), nil
	}}
}

// targetsX answers every segment of a batch with the target "x".
func targetsX(segs []reqSegment, _ extsdk.CompleteRequest) string {
	objects := make([]string, len(segs))
	for i, s := range segs {
		objects[i] = `{"id":"` + s.ID + `","target":"x"}`
	}
	return resultsReply(objects...)
}

// segsOf reads the batched segments out of a request's user message.
func segsOf(t *testing.T, in extsdk.CompleteRequest) []reqSegment {
	t.Helper()
	var segs []reqSegment
	if err := json.Unmarshal([]byte(in.User), &segs); err != nil {
		t.Errorf("user message must be a flat [{\"id\",…}] array, got %q (err %v)", in.User, err)
	}
	return segs
}

// newTestClient is an EngineClient on engines with no model list: every
// model gets the prose contract.
func newTestClient(engines Engines) *EngineClient {
	return NewEngineClient(engines, nil)
}

// schemaInfo is a model list that says the same of every model.
type schemaInfo bool

func (s schemaInfo) SchemaEnforced(context.Context, int64, string, string, string) bool {
	return bool(s)
}

// stubKeys reports credentials for every tenant except those in `missing`.
// `keys` overrides the default single credential when a test needs several.
type stubKeys struct {
	missing map[int64]bool
	keys    []Credential
}

func (k stubKeys) KeysFor(_ context.Context, tenantID int64, _ string) ([]Credential, error) {
	if k.missing[tenantID] {
		return nil, ErrNoCredential
	}
	if len(k.keys) > 0 {
		return k.keys, nil
	}
	return []Credential{{TokenID: 1, APIKey: "sk-test"}}, nil
}

func (*fakeEngines) IsOwnLanguageModel(context.Context, int64, string) (bool, error) {
	return false, nil
}
