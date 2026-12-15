package extension_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

func seedAIRow(t *testing.T, pool *pgxpool.Pool, engineID, tokenID int64) {
	t.Helper()
	if _, err := pool.Exec(context.Background(),
		`INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, token_id, model) VALUES ($1, 'en', '{de}', $2, '')`,
		engineID, tokenID); err != nil {
		t.Fatal(err)
	}
}

func seedMTEngine(t *testing.T, pool *pgxpool.Pool, tenantID int64, engineType, settings string, tokenID *int64) int64 {
	t.Helper()
	var id int64
	if err := pool.QueryRow(context.Background(),
		`INSERT INTO mt_engines (tenant_id, name, engine_type, enabled, settings, token_id) VALUES ($1, $2, $2, true, $3::jsonb, $4) RETURNING id`,
		tenantID, engineType, settings, tokenID).Scan(&id); err != nil {
		t.Fatal(err)
	}
	return id
}

// The check counts, per provider, engines whose integration is missing,
// whose options the manifest rejects and whose key cannot be decrypted; the
// live check calls each key once.
func TestIntegrationCheckEngines(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	store := file.NewMemoryStore()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	other, err := secrets.NewEncryptor("another-secrets-key")
	if err != nil {
		t.Fatal(err)
	}
	good, err := enc.Encrypt("good-key")
	if err != nil {
		t.Fatal(err)
	}
	lost, err := other.Encrypt("lost-key")
	if err != nil {
		t.Fatal(err)
	}
	var hints []string // X-Key-Hint of each mock MT call
	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if _, mockMT := r.Header["X-Key-Hint"]; mockMT {
			hints = append(hints, r.URL.Path+" "+r.Header.Get("X-Key-Hint"))
		}
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer vendor.Close()

	acme := testutil.SeedTenant(t, q, "Acme")
	beta := testutil.SeedTenant(t, q, "Beta")

	// MT: DeepL has no pre-installed integration yet; Beta's key is sealed
	// with another secrets key.
	acmeDeepL := testutil.SeedAIVendorToken(t, q, acme.ID, "deepl", "k", good).ID
	betaDeepL := testutil.SeedAIVendorToken(t, q, beta.ID, "deepl", "k", lost).ID
	seedMTEngine(t, pool, acme.ID, "deepl", `{"formality":"more"}`, &acmeDeepL)
	seedMTEngine(t, pool, beta.ID, "deepl", `{}`, &betaDeepL)
	// AI: Acme has its own mock integration, installed before the server's of
	// the same id.
	apptest.InstallMockExtension(t, q, store, acme.ID)

	// MT on a pre-installed integration whose manifest defines no options.
	svc := serverService(q, store)
	if _, err := svc.InstallPreinstalled(ctx, pinDir(t, apptest.MockExtensionID, "1.0.0", preinstalledZip(t, "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	seedMTEngine(t, pool, acme.ID, apptest.MockExtensionID, `{"unknown":1}`, nil)
	// MT on the pre-installed mock MT integration, with a key whose vendor
	// refuses it.
	mockMT := exttest.SignedZipOf(t, exttest.MTManifest(t), exttest.MTWasm(t), "1.0.0", storeDev, storeKey,
		extsign.Statement{Preinstalled: true, DeveloperName: "Example Inc."}, "store1")
	if _, err := svc.InstallPreinstalled(ctx, pinDir(t, "mockmt", "1.0.0", mockMT)); err != nil {
		t.Fatal(err)
	}
	acmeMT := testutil.SeedAIVendorTokenBase(t, q, acme.ID, "mockmt", "k", good, vendor.URL).ID
	mockMTEngine := seedMTEngine(t, pool, acme.ID, "mockmt", `{"formality":"more"}`, &acmeMT)

	// AI: two Acme rows on one key whose vendor refuses it; Beta's row names
	// an integration Beta does not have.
	acmeExt := testutil.SeedAIVendorTokenBase(t, q, acme.ID, extension.Provider(apptest.MockExtensionID), "k", good, vendor.URL).ID
	betaExt := testutil.SeedAIVendorToken(t, q, beta.ID, extension.Provider(apptest.MockExtensionID), "k", good).ID
	acmeEngine := testutil.SeedAIEngine(t, q, acme.ID, "QE", "qe_ape")
	betaEngine := testutil.SeedAIEngine(t, q, beta.ID, "QE", "qe_ape")
	seedAIRow(t, pool, acmeEngine.ID, acmeExt)
	seedAIRow(t, pool, acmeEngine.ID, acmeExt)
	seedAIRow(t, pool, betaEngine.ID, betaExt)
	// A row whose key was deleted before rows kept their vendor: no provider.
	if _, err := pool.Exec(ctx, `INSERT INTO ai_engine_rows (engine_id, source_lang, target_langs, model) VALUES ($1, 'en', '{de}', '')`, betaEngine.ID); err != nil {
		t.Fatal(err)
	}

	check := extension.NewService(q, store, enc, extension.NewRuntime(vendor.Client(), nil))
	res, err := check.CheckEngines(ctx, false)
	if err != nil {
		t.Fatal(err)
	}
	if res.OK() || res.Organizations != 2 {
		t.Fatalf("OK = %v, organizations = %d; want failures in 2", res.OK(), res.Organizations)
	}
	want := map[string]extension.ProviderCheck{
		"deepl":                   {Engines: 2, Failed: map[string]int{extension.CheckIntegrationMissing: 2, extension.CheckKeyUnreadable: 1}},
		apptest.MockExtensionID:   {Engines: 1, Failed: map[string]int{extension.CheckOptionsRejected: 1}},
		"mockmt":                  {Engines: 1, Failed: map[string]int{}},
		extension.OrgIntegrations: {Engines: 3, Failed: map[string]int{extension.CheckIntegrationMissing: 1}},
		// The app shows these as "no key"; no integration to look for.
		extension.KeyDeletedVendorUnknown: {Engines: 1, Failed: map[string]int{}},
	}
	assertChecks(t, "MT", res.MT, want, "deepl", "mockmt", apptest.MockExtensionID)
	assertChecks(t, "AI", res.AI, want, extension.KeyDeletedVendorUnknown, extension.OrgIntegrations)

	live, err := check.CheckEngines(ctx, true)
	if err != nil {
		t.Fatal(err)
	}
	if ai := live.AI[1]; ai.Keys != 1 || ai.Failed[extension.CheckKeyFailed] != 1 || ai.Failed[extension.CheckModelsFailed] != 0 {
		t.Fatalf("live AI = %+v; want one key called, check_key failed once, models not exported", ai)
	}
	if mt := live.MT[1]; mt.Provider != "mockmt" || mt.Keys != 1 || mt.Failed[extension.CheckKeyFailed] != 1 || mt.Failed[extension.CheckLanguagesFailed] != 1 {
		t.Fatalf("live MT = %+v; want the mock MT key called once, check_key and languages failed", mt)
	}
	// Each failed call is one line with ids and the error's kind: the AI key
	// once, for its first row, and the mock MT key's two calls.
	var lines []string
	for _, f := range live.Failures {
		lines = append(lines, fmt.Sprintf("%d %s %s %s", f.TenantID, f.Engine, f.Function, f.Kind))
	}
	wantLines := []string{
		fmt.Sprintf("%d MT engine %d check_key auth", acme.ID, mockMTEngine),
		fmt.Sprintf("%d MT engine %d languages auth", acme.ID, mockMTEngine),
		fmt.Sprintf("%d AI engine %d check_key auth", acme.ID, acmeEngine.ID),
	}
	if got, want := strings.Join(lines, "\n"), strings.Join(wantLines, "\n"); got != want {
		t.Fatalf("failures:\n%s\nwant:\n%s", got, want)
	}
	// A pre-installed integration gets the key's last 4 characters, as in a
	// translation: DeepL picks its Free or Pro address from them.
	if got := strings.Join(hints, ", "); got != "/check -key, /languages -key" {
		t.Fatalf("the mock MT vendor saw %q; want the key hint -key on both calls", got)
	}
}

func assertChecks(t *testing.T, kind string, got []extension.ProviderCheck, want map[string]extension.ProviderCheck, providers ...string) {
	t.Helper()
	if len(got) != len(providers) {
		t.Fatalf("%s providers = %+v, want %v", kind, got, providers)
	}
	for i, p := range providers {
		w := want[p]
		g := got[i]
		if g.Provider != p || g.Engines != w.Engines {
			t.Errorf("%s %d = %s with %d, want %s with %d", kind, i, g.Provider, g.Engines, p, w.Engines)
		}
		for name, n := range w.Failed {
			if g.Failed[name] != n {
				t.Errorf("%s %s: %s = %d, want %d", kind, p, name, g.Failed[name], n)
			}
		}
		total, wantTotal := 0, 0
		for _, n := range g.Failed {
			total += n
		}
		for _, n := range w.Failed {
			wantTotal += n
		}
		if total != wantTotal {
			t.Errorf("%s %s: failures %v, want only %v", kind, p, g.Failed, w.Failed)
		}
	}
}
