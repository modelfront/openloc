package mt

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// deeplLists is DeepL's real list shape: source and target lists that differ,
// with uppercase codes and regional targets.
var deeplLists = extsdk.LanguagesResponse{
	Sources: []string{"EN", "DE", "PT"},
	Targets: []string{"EN-GB", "EN-US", "DE", "PT-BR", "PT-PT"},
}

// deeplEngine is a "deepl" integration engine publishing deeplLists at
// endpoint.
func deeplEngine(endpoint string) Engine {
	return newIntegrationEngine("deepl", 1, &fakeIntegration{endpoint: endpoint, langs: deeplLists})
}

// sourceCodes and targetCodes index a catalog's two halves. Tests name the half
// they mean — the shape's whole point is that they are different lists.
func sourceCodes(cat Catalog) map[string]bool { return codeSet(cat.Sources) }
func targetCodes(cat Catalog) map[string]bool { return codeSet(cat.Targets) }

// The vendor's codes are normalized, and the two lists stay apart: EN is a
// source and never a target; EN-GB the reverse.
func TestIntegrationFetchLanguages_KeepsTheTwoLists(t *testing.T) {
	cache := NewLanguageCache(languageTTL, languageFetchTimeout)
	cat, fromEngine := cache.Languages(context.Background(), deeplEngine("https://deepl.example"))
	if !fromEngine {
		t.Fatal("a published list must count as the engine's own word")
	}
	src, tgt := sourceCodes(cat), targetCodes(cat)
	if !src["en"] || !src["de"] || src["en-gb"] {
		t.Errorf("sources: want en and de and no en-gb, got %v", src)
	}
	for _, want := range []string{"en-gb", "en-us", "pt-br", "pt-pt"} {
		if !tgt[want] {
			t.Errorf("target %q missing from %v", want, tgt)
		}
	}
	if tgt["EN-GB"] {
		t.Error("codes must be normalized to lowercase")
	}
	// DeepL publishes no bare EN target; without the base code a project
	// targeting plain "en" would be refused.
	if !tgt["en"] || !tgt["pt"] {
		t.Errorf("base targets en and pt must be derived: %v", tgt)
	}
	if cat.Targets[0].Name == "" {
		t.Error("a language must carry a display name")
	}
}

// A project targeting en-gb reaches DeepL as en-gb rather than collapsing to
// the base code, and a source of en-gb resolves against the source list.
func TestResolveLocalePair_RegionalTargetAndBaseSource(t *testing.T) {
	engine := deeplEngine("https://deepl-pair.example")
	ctx := context.Background()
	if src, tgt := ResolveLocalePair(ctx, "en", "en-gb", engine); src != "en" || tgt != "en-gb" {
		t.Errorf("got %s→%s, want en→en-gb", src, tgt)
	}
	// en-ca is not offered, so a catalog that really carries the English
	// variants falls back to the base code, while an empty one would pass
	// "en-ca" straight through.
	if _, tgt := ResolveLocalePair(ctx, "en", "en-ca", engine); tgt != "en" {
		t.Errorf("en-ca: got %q, want the base code en", tgt)
	}
	if src, tgt := ResolveLocalePair(ctx, "en-gb", "de", engine); src != "en" || tgt != "de" {
		t.Errorf("got %s→%s, want en→de", src, tgt)
	}
}

// An integration with no languages function falls back to its provider's
// static table: the mock's own, nothing for a provider without one.
func TestIntegrationFetchLanguages_NoListUsesTheStaticTable(t *testing.T) {
	cache := NewLanguageCache(languageTTL, languageFetchTimeout)
	ctx := context.Background()
	noList := func(provider string) Engine {
		return newIntegrationEngine(provider, 1, &fakeIntegration{endpoint: "http://localhost:1/" + provider,
			langErr: fmt.Errorf("%w: languages", extension.ErrNoFunction)})
	}

	cat, fromEngine := cache.Languages(ctx, noList("mock"))
	if fromEngine || len(cat.Sources) != len(mockLanguages().Sources) {
		t.Errorf("mock: got %d languages (from engine %v), want the %d-entry static table", len(cat.Sources), fromEngine, len(mockLanguages().Sources))
	}
	cat, fromEngine = cache.Languages(ctx, noList("ext:acme"))
	if fromEngine || !cat.Empty() {
		t.Errorf("ext:acme: got %+v (from engine %v), want no static table", cat, fromEngine)
	}
	if got := ResolveLocale(ctx, "es-ar", noList("ext:acme")); got != "es-ar" {
		t.Errorf("an engine with no list must take the locale as asked, got %q", got)
	}
}

// Two engines reaching different endpoints never share a list.
func TestLanguageCache_KeyedByEndpoint(t *testing.T) {
	cache := NewLanguageCache(languageTTL, languageFetchTimeout)
	ctx := context.Background()
	cache.Languages(ctx, deeplEngine("https://direct.example"))
	gateway := newIntegrationEngine("deepl", 1, &fakeIntegration{endpoint: "https://gateway.example",
		langs: extsdk.LanguagesResponse{Sources: []string{"FI"}, Targets: []string{"SV"}}})
	viaGateway, _ := cache.Languages(ctx, gateway)

	if !sourceCodes(viaGateway)["fi"] || sourceCodes(viaGateway)["en"] {
		t.Errorf("gateway engine read the wrong entry: %v", sourceCodes(viaGateway))
	}
}

// An organization's own integration is that organization's code, so two
// organizations reaching one address never share its list. A pre-installed
// integration is the same code for everyone and shares it.
func TestLanguageEndpoint_OwnIntegrationIsPerOrganization(t *testing.T) {
	at := func(provider string, tenant int64) string {
		return newIntegrationEngine(provider, tenant, &fakeIntegration{endpoint: "https://acme.example"}).(LanguageLister).LanguageEndpoint()
	}
	if at("ext:acme", 1) == at("ext:acme", 2) {
		t.Error("two organizations' own integrations share a language list")
	}
	if at("deepl", 1) != at("deepl", 2) {
		t.Error("a pre-installed integration's list is not shared")
	}
}

func TestLanguageCache_LLMNeverFetches(t *testing.T) {
	cache := NewLanguageCache(languageTTL, languageFetchTimeout)
	cat, fromEngine := cache.Languages(context.Background(), LLMEngine{EngineName: "ai:Acme"})
	if fromEngine || !cat.Empty() {
		t.Errorf("LLM engine: got %+v (from engine %v), want no list", cat, fromEngine)
	}
}

// The list is the vendor's, so its size is bounded by something other than
// the vendor's good manners.
func TestIntegrationFetchLanguages_RefusesOversizedInput(t *testing.T) {
	codes := func(n int) []string {
		out := make([]string, n)
		for i := range out {
			out[i] = fmt.Sprintf("x%d", i)
		}
		return out
	}
	for name, langs := range map[string]extsdk.LanguagesResponse{
		"too many sources": {Sources: codes(maxLanguageEntries + 1), Targets: []string{"de"}},
		"too many targets": {Sources: []string{"en"}, Targets: codes(maxLanguageEntries + 1)},
		"code too long":    {Sources: []string{"en"}, Targets: []string{strings.Repeat("a", maxLanguageCodeLen+1)}},
	} {
		e := newIntegrationEngine("deepl", 1, &fakeIntegration{langs: langs}).(LanguageLister)
		if _, err := e.FetchLanguages(context.Background()); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
	e := newIntegrationEngine("deepl", 1, &fakeIntegration{langs: extsdk.LanguagesResponse{
		Sources: codes(maxLanguageEntries), Targets: []string{strings.Repeat("a", maxLanguageCodeLen)},
	}}).(LanguageLister)
	if _, err := e.FetchLanguages(context.Background()); err != nil {
		t.Errorf("input at the limits refused: %v", err)
	}
}
