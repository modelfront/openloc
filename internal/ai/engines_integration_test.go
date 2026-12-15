package ai_test

import (
	"context"
	"sync"

	"openloc/internal/extension"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
)

// vendorRefusal is a vendor refusing a key, as an integration reports it. Its
// message stands for the vendor's own words, which must never reach a client.
func vendorRefusal() error {
	return &extension.CallError{Kind: extsdk.ErrorAuth, VendorStatus: 401,
		Msg: `{"error":{"message":"invalid x-api-key","org":"acme-corp"}}`}
}

// modelEngines lists a fixed catalog per vendor and remembers which key each
// list call carried, so a test can assert WHICH credential a tenant's catalog
// came from. A key refuse matches is refused as a vendor refuses a dead key.
// Safe for concurrent use: the catalog lists concurrently.
type modelEngines struct {
	testutil.FakeEngines
	refuse func(extension.EngineKey) bool

	mu     sync.Mutex
	models map[string][]extsdk.Model
	listed map[string]bool // provider|token
}

func newModelEngines(refuse func(extension.EngineKey) bool) *modelEngines {
	return &modelEngines{
		refuse: refuse,
		listed: map[string]bool{},
		models: map[string][]extsdk.Model{
			"openai": {{ID: "gpt-5", Label: "GPT-5"}, {ID: "gpt-4o", Label: "GPT-4o"}},
			"claude": {{ID: "claude-opus-5", Label: "Claude Opus 5"}},
		},
	}
}

func (e *modelEngines) Models(_ context.Context, _ int64, provider string, key extension.EngineKey, _ []extsdk.Deployment) ([]extsdk.Model, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.listed[provider+"|"+key.Token] = true
	if e.refuse != nil && e.refuse(key) {
		return nil, vendorRefusal()
	}
	return append([]extsdk.Model(nil), e.models[provider]...), nil
}

// add ships a model at provider.
func (e *modelEngines) add(provider string, m extsdk.Model) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.models[provider] = append(e.models[provider], m)
}

// calls returns the provider|token pairs listed so far.
func (e *modelEngines) calls() map[string]bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	out := make(map[string]bool, len(e.listed))
	for k := range e.listed {
		out[k] = true
	}
	return out
}

// keyEngines accepts only the keys in good and answers every other with
// refusal, remembering each key it was asked to check.
type keyEngines struct {
	testutil.FakeEngines
	good    map[string]bool
	refusal error

	mu      sync.Mutex
	checked []checkedKey
}

type checkedKey struct {
	provider string
	key      extension.EngineKey
}

func (e *keyEngines) CheckEngineKey(_ context.Context, _ int64, provider string, key extension.EngineKey) error {
	e.mu.Lock()
	e.checked = append(e.checked, checkedKey{provider, key})
	e.mu.Unlock()
	if e.good[key.Token] {
		return nil
	}
	return e.refusal
}

// checks returns the keys checked so far.
func (e *keyEngines) checks() []checkedKey {
	e.mu.Lock()
	defer e.mu.Unlock()
	return append([]checkedKey(nil), e.checked...)
}

func (*keyEngines) IsOwnLanguageModel(context.Context, int64, string) (bool, error) {
	return false, nil
}
