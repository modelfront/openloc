// The model catalog against a real database: the key lookup
// that decides WHICH credential a tenant's list comes from, per-tenant
// isolation, and the fallback past a dead key. The provider itself is stubbed —
// no external calls.
//
// The periodic refresher barely appears here: it reads the CACHE, not the
// database, so its work-list behaviour is covered by unit tests. Everything that
// touches SQL runs through the catalog's key loader.
package ai_test

import (
	"context"
	"testing"
	"time"

	"openloc/internal/ai"
	"openloc/internal/extension"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
)

func newEncryptor(t *testing.T) *secrets.Encryptor {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

func encryptKey(t *testing.T, enc *secrets.Encryptor, plain string) string {
	t.Helper()
	out, err := enc.Encrypt(plain)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestIntegrationCatalogFetchesPerTenant(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	enc := newEncryptor(t)
	tenantA := testutil.SeedTenant(t, q, "CatalogA")
	tenantB := testutil.SeedTenant(t, q, "CatalogB")
	tenantC := testutil.SeedTenant(t, q, "CatalogC") // no AI vendor at all

	testutil.SeedAIVendorToken(t, q, tenantA.ID, "openai", "prod", encryptKey(t, enc, "sk-a-openai"))
	testutil.SeedAIVendorToken(t, q, tenantA.ID, "claude", "prod", encryptKey(t, enc, "sk-a-claude"))
	testutil.SeedAIVendorToken(t, q, tenantB.ID, "openai", "prod", encryptKey(t, enc, "sk-b-openai"))
	// An MT vendor is a credential too, but it publishes no model list — the
	// catalog must not try to fetch one.
	testutil.SeedAIVendorToken(t, q, tenantB.ID, "deepl", "prod", encryptKey(t, enc, "dl-key"))

	engines := newModelEngines(nil)
	catalog := ai.NewCatalog(engines, ai.NewDBKeyLoader(q, enc), ai.DefaultModelLimit)
	ctx := context.Background()

	gotA := modelIDs(catalog.Models(ctx, tenantA.ID, ai.ProviderOpenAI))
	if len(gotA) != 2 || gotA[0] != "gpt-5" || gotA[1] != "gpt-4o" {
		t.Errorf("tenant A openai models = %v, want [gpt-5 gpt-4o]", gotA)
	}
	if got := catalog.Models(ctx, tenantA.ID, ai.ProviderClaude); len(got) != 1 {
		t.Errorf("tenant A claude models = %v, want 1", modelIDs(got))
	}
	catalog.Models(ctx, tenantB.ID, ai.ProviderOpenAI)
	catalog.Models(ctx, tenantB.ID, ai.ProviderDeepL)
	catalog.Models(ctx, tenantC.ID, ai.ProviderOpenAI)

	calls := engines.calls()
	// Each tenant's catalog is fetched with that tenant's own key.
	if _, ok := calls["openai|sk-a-openai"]; !ok {
		t.Error("tenant A's OpenAI catalog was not fetched with tenant A's key")
	}
	if _, ok := calls["openai|sk-b-openai"]; !ok {
		t.Error("tenant B's OpenAI catalog was not fetched with tenant B's key")
	}
	if _, ok := calls["deepl|dl-key"]; ok {
		t.Error("DeepL has no model list — the catalog must not call it")
	}

	// Tenant B never connected Claude, so it gets no Claude models — not
	// tenant A's.
	if got := catalog.Models(ctx, tenantB.ID, ai.ProviderClaude); len(got) != 0 {
		t.Errorf("tenant B sees claude models it has no key for: %v", modelIDs(got))
	}
	// A tenant with no AI vendor at all is a normal state.
	if got := catalog.Models(ctx, tenantC.ID, ai.ProviderOpenAI); len(got) != 0 {
		t.Errorf("tenant C has no key and should see no models, got %v", modelIDs(got))
	}
}

// A tenant can hold engine and assistant keys for one vendor. The shared
// catalog asks with an engine key first, even when an assistant key is older:
// engines are validated against it.
func TestIntegrationCatalogPrefersEngineKeys(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	enc := newEncryptor(t)
	tenant := testutil.SeedTenant(t, q, "ChatKey")
	testutil.SeedAIAssistantToken(t, q, tenant.ID, "openai", "first", encryptKey(t, enc, "sk-assistant"), "")
	testutil.SeedAIVendorToken(t, q, tenant.ID, "openai", "second", encryptKey(t, enc, "sk-chosen"))

	engines := newModelEngines(nil)
	catalog := ai.NewCatalog(engines, ai.NewDBKeyLoader(q, enc), ai.DefaultModelLimit)
	catalog.Models(context.Background(), tenant.ID, ai.ProviderOpenAI)

	calls := engines.calls()
	if _, ok := calls["openai|sk-chosen"]; !ok {
		t.Errorf("catalog fetched with the wrong key; calls: %v", calls)
	}
	// The preferred key answered, so no other key is tried.
	if len(calls) != 1 {
		t.Errorf("a working preferred key should end the search, got %d calls: %v", len(calls), calls)
	}
}

// Pins that the catalog falls back past a key that 401s: a
// tenant whose seeded placeholder key is OLDER than the real key they just
// added. The preferred-key rule picks the placeholder, it 401s, and the working
// key next to it must still list the vendor's models.
func TestIntegrationCatalogFallsBackPastAStaleKey(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	enc := newEncryptor(t)
	tenant := testutil.SeedTenant(t, q, "StaleSeed")
	// Order matters: the placeholder is created first, so it wins the "oldest"
	// tie-break that decides the preferred key.
	testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "Default", encryptKey(t, enc, "sk-placeholder"))
	testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "CLD", encryptKey(t, enc, "sk-real"))

	engines := newModelEngines(func(k extension.EngineKey) bool { return k.Token == "sk-placeholder" })
	catalog := ai.NewCatalog(engines, ai.NewDBKeyLoader(q, enc), ai.DefaultModelLimit)

	got := modelIDs(catalog.Models(context.Background(), tenant.ID, ai.ProviderClaude))
	if len(got) != 1 || got[0] != "claude-opus-5" {
		t.Fatalf("the working key was never tried; models = %v, calls = %v", got, engines.calls())
	}
	calls := engines.calls()
	if _, ok := calls["claude|sk-placeholder"]; !ok {
		t.Error("the preferred key should be tried first")
	}
	if _, ok := calls["claude|sk-real"]; !ok {
		t.Error("the fallback key was never tried")
	}
	// A pair that recovered reports no failure to the UI.
	if reason := catalog.FailureReason(tenant.ID, ai.ProviderClaude); reason != "" {
		t.Errorf("FailureReason = %q, want empty after a successful fallback", reason)
	}
}

// End to end over a real database: a warm entry is renewed in place, so a model
// the vendor ships between passes appears without anyone reloading.
func TestIntegrationRefreshRenewsWarmEntries(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	enc := newEncryptor(t)
	tenant := testutil.SeedTenant(t, q, "Warm")
	testutil.SeedAIVendorToken(t, q, tenant.ID, "claude", "prod", encryptKey(t, enc, "sk-warm"))

	engines := newModelEngines(nil)
	catalog := ai.NewCatalog(engines, ai.NewDBKeyLoader(q, enc), ai.DefaultModelLimit)
	ctx := context.Background()
	if got := catalog.Models(ctx, tenant.ID, ai.ProviderClaude); len(got) != 1 {
		t.Fatalf("setup: got %v", modelIDs(got))
	}

	// The vendor ships a model.
	engines.add(ai.ProviderClaude, extsdk.Model{ID: "claude-opus-6", Label: "Claude Opus 6"})

	ai.NewRefresher(catalog, time.Hour, time.Hour).RefreshAll(ctx)

	if got := modelIDs(catalog.Models(ctx, tenant.ID, ai.ProviderClaude)); len(got) != 2 {
		t.Errorf("refresh did not pick up the new model: %v", got)
	}
}

func modelIDs(models []ai.Model) []string {
	out := make([]string, len(models))
	for i, m := range models {
		out[i] = m.ID
	}
	return out
}
