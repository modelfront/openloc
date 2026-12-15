// An MT engine is a configuration: a key from AI settings plus the request
// options that key's provider supports. These cover what a
// user can build through the HTTP surface, and the two ways a form can be wrong
// that only the server can catch.
package mtengine_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mtdefaults"
	"openloc/internal/mtengine"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

type engineResp struct {
	Data struct {
		ID            int64          `json:"id"`
		Name          string         `json:"name"`
		EngineType    string         `json:"engine_type"`
		TokenID       *int64         `json:"token_id"`
		Settings      map[string]any `json:"settings"`
		HasAPIKey     bool           `json:"has_api_key"`
		ProvisionedBy string         `json:"provisioned_by"`
	} `json:"data"`
}

// Pins that one key can back two engines that translate differently. If the second create were refused, or the two shared a settings
// row, the formal/informal split a router exists to express would be impossible.
func TestIntegrationTwoEnginesOnOneKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TwoEngineTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@twoengine.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl")
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "deepl", "EU", "ENC(dk-eu)")

	create := func(name, formality string) engineResp {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", map[string]any{
			"name": name, "engine_type": "deepl", "token_id": tok.ID,
			"settings": map[string]any{"formality": formality},
		}, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var out engineResp
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("decode engine: %v", err)
		}
		return out
	}

	formal := create("DeepL formal", "more")
	casual := create("DeepL casual", "less")

	if formal.Data.ID == casual.Data.ID {
		t.Fatal("both creates returned the same engine")
	}
	for _, e := range []engineResp{formal, casual} {
		if e.Data.TokenID == nil || *e.Data.TokenID != tok.ID {
			t.Errorf("%s does not spend the key it was given: %v", e.Data.Name, e.Data.TokenID)
		}
		// The credential belongs to the key. A copy on the engine would be a
		// second thing to rotate, and the list endpoint would have to hide it.
		if e.Data.HasAPIKey {
			t.Errorf("%s carries its own key — it should authenticate through the AI settings key", e.Data.Name)
		}
		if e.Data.ProvisionedBy != "" {
			t.Errorf("%s reads as managed_by %q — a configured engine is the user's", e.Data.Name, e.Data.ProvisionedBy)
		}
	}
	if formal.Data.Settings["formality"] != "more" || casual.Data.Settings["formality"] != "less" {
		t.Errorf("the two engines share options: %v vs %v", formal.Data.Settings, casual.Data.Settings)
	}

	// Both must be listed — a router picks between them by name.
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/mt-engines", nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var listed struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &listed)
	if len(listed.Data) != 2 {
		t.Errorf("listed %d engines, want 2", len(listed.Data))
	}
}

// A key from the wrong provider passes every other check and then fails on
// every translation with an authentication error nobody can trace back to the
// form. Same for a key belonging to another tenant, which must not even be
// nameable.
func TestIntegrationEngineRejectsTheWrongKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "WrongKeyTenant")
	other := testutil.SeedTenant(t, q, "OtherKeyTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@wrongkey.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl", "google")
	googleTok := testutil.SeedAIVendorToken(t, q, tenant.ID, "google", "GCP", "ENC(g-key)")
	foreignTok := testutil.SeedAIVendorToken(t, q, other.ID, "deepl", "Theirs", "ENC(dk-theirs)")

	post := func(body map[string]any) *string {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", body, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		s := rec.Body.String()
		return &s
	}

	// A Google key on a DeepL engine.
	if msg := post(map[string]any{
		"name": "Mismatched", "engine_type": "deepl", "token_id": googleTok.ID,
	}); !strings.Contains(*msg, "Google") {
		t.Errorf("refusal %q should name the provider the key actually belongs to", *msg)
	}

	// Another tenant's key is indistinguishable from one that does not exist —
	// deliberately, so this cannot be used to probe for ids.
	if msg := post(map[string]any{
		"name": "Cross tenant", "engine_type": "deepl", "token_id": foreignTok.ID,
	}); !strings.Contains(*msg, "does not exist") {
		t.Errorf("cross-tenant key refused with %q, want the same answer as a missing key", *msg)
	}

	// No key at all.
	if msg := post(map[string]any{
		"name": "Keyless", "engine_type": "deepl",
	}); !strings.Contains(*msg, "key") {
		t.Errorf("refusal %q should say a key is needed", *msg)
	}

	if engines, err := q.ListMTEngines(context.Background(), tenant.ID); err != nil || len(engines) != 0 {
		t.Errorf("a rejected create left %v behind (err %v)", engines, err)
	}
}

// Options are a per-provider set, so the server has to reject one provider's
// knob on another's engine and a value outside the enum. Neither is catchable
// on the client alone, and both are a 400 from the provider at translate time.
func TestIntegrationEngineRejectsBadOptions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BadOptTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@badopt.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl")
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "deepl", "EU", "ENC(dk-eu)")

	cases := []struct {
		name     string
		settings map[string]any
		want     string
	}{
		// `model` is Google's; DeepL calls the same idea `model_type`.
		{"another provider's option", map[string]any{"model": "nmt"}, "not a setting"},
		{"a value outside the enum", map[string]any{"formality": "very"}, "invalid value"},
		{"the wrong type", map[string]any{"preserve_formatting": "yes"}, "true or false"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", map[string]any{
				"name": "Engine", "engine_type": "deepl", "token_id": tok.ID, "settings": c.settings,
			}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if !strings.Contains(rec.Body.String(), c.want) {
				t.Errorf("refused with %q, want it to mention %q", rec.Body.String(), c.want)
			}
		})
	}

	// ...and a valid set goes through, so the checks above are a filter rather
	// than a wall.
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", map[string]any{
		"name": "Engine", "engine_type": "deepl", "token_id": tok.ID,
		"settings": map[string]any{"formality": "prefer_more", "glossary_id": "gl-1", "preserve_formatting": true},
	}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
}

// An update REPLACES the options, so clearing one is sending the object without
// it. A merge would make a cleared option unclearable through the form.
func TestIntegrationEngineUpdateReplacesOptions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "UpdateOptTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@updateopt.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl")
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "deepl", "EU", "ENC(dk-eu)")

	engine, err := q.CreateMTEngine(context.Background(), db.CreateMTEngineParams{
		Name: "DeepL", EngineType: "deepl", Enabled: true, TenantID: tenant.ID,
		TokenID: &tok.ID, Settings: []byte(`{"formality":"more","glossary_id":"gl-1"}`),
	})
	if err != nil {
		t.Fatalf("seed engine: %v", err)
	}

	rec := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/mt-engines/%d", engine.ID),
		map[string]any{"settings": map[string]any{"formality": "less"}}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out engineResp
	testutil.DecodeJSON(t, rec, &out)
	if out.Data.Settings["formality"] != "less" {
		t.Errorf("formality = %v, want the new value", out.Data.Settings["formality"])
	}
	if _, still := out.Data.Settings["glossary_id"]; still {
		t.Error("glossary_id survived an update that omitted it — the form could never clear it")
	}

	// An update with no settings at all keeps what is stored, so a rename does
	// not silently wipe the options.
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/mt-engines/%d", engine.ID),
		map[string]any{"name": "Renamed"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	testutil.DecodeJSON(t, rec, &out)
	if out.Data.Settings["formality"] != "less" {
		t.Errorf("a rename lost the options: %v", out.Data.Settings)
	}
}

// catalog reads GET /api/mt-engines/catalog as the tenant's owner.
func catalog(t *testing.T, router http.Handler, tenantID, ownerID int64) map[string]mtengine.Type {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/mt-engines/catalog", nil, ownerID, tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []mtengine.Type `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	byType := map[string]mtengine.Type{}
	for _, c := range out.Data {
		byType[c.EngineType] = c
	}
	return byType
}

// The catalog is what the create form renders its fields from, and what a
// create is validated against. It offers the installed MT integrations, minus
// the deployment-run ones this deployment does not supply: an entry a user
// cannot build is a form that fails on save.
func TestIntegrationCatalogFollowsWhatTheDeploymentSupplies(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "CatalogTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@catalog.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl", "google", "mock")
	t.Setenv("ENV", "development")

	byType := catalog(t, router, tenant.ID, owner.ID)
	for _, want := range []string{"deepl", "google", "mock"} {
		if _, ok := byType[want]; !ok {
			t.Errorf("%s missing from the catalog on a dev deployment that supplies it", want)
		}
	}
	// The key-backed ones ask for a key and offer options; the supplied one does
	// neither — that pairing is what the form renders from.
	for _, c := range byType {
		switch c.EngineType {
		case "deepl", "google":
			if !c.NeedsToken || len(c.Params) == 0 {
				t.Errorf("%s: needs_token %v, %d options — want a key and options", c.EngineType, c.NeedsToken, len(c.Params))
			}
		default:
			if c.NeedsToken {
				t.Errorf("%s asks for a key it cannot use", c.EngineType)
			}
		}
	}

	// A deployment that does not supply the mock does not offer it. Production
	// is that deployment: an engine which fabricates translations must not be
	// one request from live work. The key-backed types stay.
	t.Setenv("ENV", "production")
	byType = catalog(t, router, tenant.ID, owner.ID)
	if _, ok := byType["mock"]; ok {
		t.Error("mock is offered in production")
	}
	for _, want := range []string{"deepl", "google"} {
		if _, ok := byType[want]; !ok {
			t.Errorf("%s missing from the catalog in production", want)
		}
	}
}

// The type list, its options and the create-time check come from the
// installed manifest, not from a list in OpenLoc: an organization's own MT
// integration with an option no built-in vendor has is offered to it alone,
// and validated by its manifest. A type nobody installed is refused.
func TestIntegrationCatalogAndCreateFollowTheManifest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "OwnMTTenant")
	other := testutil.SeedTenant(t, q, "OtherMTTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@ownmt.test", "pass", "owner")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@othermt.test", "pass", "owner")
	manifest := `{"id": "acme-mt", "name": "Acme MT", "capabilities": ["mt_engine"],
		"settings": [{"key": "token", "label": "API key", "secret": true}],
		"mt": {"options": [{"key": "max_chars", "label": "Most characters", "type": "integer", "min": 1, "max": 5000, "description": "Longest text."}]}}`
	if _, err := q.UpsertExtension(context.Background(), db.UpsertExtensionParams{
		TenantID: tenant.ID, ExtID: "acme-mt", Name: "Acme MT", Version: "1.0.0", ApiVersion: 1,
		Capabilities: []string{"mt_engine"}, Manifest: []byte(manifest), StorageKey: "k", Sha256: "s", Tier: extsign.TierSideloaded,
	}); err != nil {
		t.Fatalf("install the integration: %v", err)
	}
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "ext:acme-mt", "Acme", "ENC(acme)")

	acme, ok := catalog(t, router, tenant.ID, owner.ID)["ext:acme-mt"]
	if !ok || acme.Name != "Acme MT" || !acme.NeedsToken || len(acme.Params) != 1 || acme.Params[0].Key != "max_chars" {
		t.Fatalf("catalog entry = %+v (listed %v), want Acme MT with a key and its max_chars option", acme, ok)
	}
	if _, leaked := catalog(t, router, other.ID, otherOwner.ID)["ext:acme-mt"]; leaked {
		t.Error("another organization is offered this organization's own integration")
	}

	post := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", body, owner.ID, tenant.ID, "owner")
	}
	rec := post(map[string]any{"name": "Too long", "engine_type": "ext:acme-mt", "token_id": tok.ID,
		"settings": map[string]any{"max_chars": 6000}})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "Most characters") {
		t.Errorf("refused with %q, want the manifest's limit on Most characters", rec.Body.String())
	}
	testutil.AssertStatus(t, post(map[string]any{"name": "Acme", "engine_type": "ext:acme-mt", "token_id": tok.ID,
		"settings": map[string]any{"max_chars": 100}}), http.StatusCreated)

	rec = post(map[string]any{"name": "DeepL", "engine_type": "deepl"})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "no installed integration") {
		t.Errorf("an uninstalled type refused with %q", rec.Body.String())
	}

	// An engine whose integration is gone can be renamed and switched off,
	// but its options need the manifest.
	orphan, err := q.CreateMTEngine(context.Background(), db.CreateMTEngineParams{
		Name: "Old DeepL", EngineType: "deepl", Enabled: true, TenantID: tenant.ID, Settings: []byte(`{}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	patch := func(body map[string]any) *httptest.ResponseRecorder {
		t.Helper()
		return testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/mt-engines/%d", orphan.ID), body, owner.ID, tenant.ID, "owner")
	}
	testutil.AssertStatus(t, patch(map[string]any{"name": "Retired DeepL", "enabled": false}), http.StatusOK)
	testutil.AssertStatus(t, patch(map[string]any{"settings": map[string]any{"formality": "more"}}), http.StatusBadRequest)
}

// ...and the create path refuses it, not just the form. A UI constraint is not
// a constraint.
func TestIntegrationCreateRefusesATypeTheDeploymentDoesNotSupply(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "NoMockTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@nomock.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "mock")
	t.Setenv("ENV", "production")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines",
		map[string]any{"name": "Sneaky mock", "engine_type": "mock"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "not available") {
		t.Errorf("refused with %q — it should say the deployment does not supply it", rec.Body.String())
	}
}

// A supplied engine built by hand gets its endpoint from the environment. The
// request cannot carry one — a deployment's address must never be a field — so
// without this the engine would be created unable to reach anything.
func TestIntegrationCreatedBuiltInTakesTheDeploymentEndpoint(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "RebuildTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@rebuild.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "mock")
	const url = "http://localhost:18080" + mtdefaults.MockVendorPath
	t.Setenv("ENV", "development")
	t.Setenv("PORT", "18080")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", map[string]any{
		"name": "Our mock", "engine_type": "mock",
		// Ignored on purpose: an endpoint a user supplies is exactly what the
		// standing rule forbids.
		"api_url": "http://evil.example.com",
	}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var out engineResp
	testutil.DecodeJSON(t, rec, &out)

	made, err := q.GetMTEngine(context.Background(), db.GetMTEngineParams{ID: out.Data.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("reload engine: %v", err)
	}
	if made.ApiUrl == nil || *made.ApiUrl != url {
		t.Errorf("api_url = %v, want the deployment's %q", made.ApiUrl, url)
	}
	if made.TokenID != nil {
		t.Errorf("a built-in took a key (%v) — it needs none", made.TokenID)
	}
	// Built by hand, so it reads as the user's rather than as provisioned.
	if out.Data.ProvisionedBy != "" {
		t.Errorf("provisioned_by = %q, want the hand-made engine to read as the user's", out.Data.ProvisionedBy)
	}
}

// The update path owes the same two guarantees the create path gives, and for
// the same reason: a UI constraint is not a constraint, and an endpoint or a
// type that arrives in a request is one PATCH away from live work.
//
// A deployment engine is the org's to rename, switch off and delete.
// Its TYPE and its ENDPOINT are not the org's —
// both come from the deployment.

// seedBuiltIn creates a mock engine through the API, as a user builds one.
func seedBuiltIn(t *testing.T, router http.Handler, tenantID, userID int64) int64 {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/mt-engines", map[string]any{
		"name": "Our mock", "engine_type": "mock",
	}, userID, tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var out engineResp
	testutil.DecodeJSON(t, rec, &out)
	return out.Data.ID
}

// Retyping an engine to something the deployment does not supply is the create
// refusal's twin. Production supplies no mock, and a mock fabricates its
// translations — reaching one by PATCH would put canned text into live jobs.
func TestIntegrationUpdateRefusesATypeTheDeploymentDoesNotSupply(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "RetypeTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@retype.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl", "mock")
	engine := testutil.SeedMTEngine(t, q, tenant.ID, "Our DeepL", "deepl")

	t.Setenv("ENV", "production")

	rec := testutil.DoRequestWithRole(t, router, "PATCH",
		fmt.Sprintf("/api/mt-engines/%d", engine.ID),
		map[string]any{"engine_type": "mock"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "not available") {
		t.Errorf("refused with %q — it should say the deployment does not supply it", rec.Body.String())
	}

	after, err := q.GetMTEngine(context.Background(), db.GetMTEngineParams{ID: engine.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("reload engine: %v", err)
	}
	if after.EngineType != "deepl" || after.ApiUrl != nil {
		t.Errorf("engine_type = %q, api_url = %v — a refused update must change nothing", after.EngineType, after.ApiUrl)
	}
}

// An engine whose provider has no integration in OpenLoc cannot run, so it
// cannot be switched on: its routers keep showing an engine that is off. It
// can still be renamed.
func TestIntegrationUpdateRefusesSwitchingOnAnEngineWithNoIntegration(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "NoIntegrationTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@nointegration.test", "pass", "owner")
	engine := testutil.SeedMTEngine(t, q, tenant.ID, "Old engine", "libretranslate")
	if _, err := pool.Exec(context.Background(), `UPDATE mt_engines SET enabled = FALSE WHERE id = $1`, engine.ID); err != nil {
		t.Fatalf("switch the engine off: %v", err)
	}
	patch := func(body map[string]any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, "PATCH",
			fmt.Sprintf("/api/mt-engines/%d", engine.ID), body, owner.ID, tenant.ID, "owner")
	}

	// The switch alone, and the whole form as the editor sends it.
	for _, body := range []map[string]any{
		{"enabled": true},
		{"name": "Old engine", "engine_type": "libretranslate", "token_id": nil, "settings": map[string]any{}, "enabled": true},
	} {
		rec := patch(body)
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
		if !strings.Contains(rec.Body.String(), "OpenLoc has no integration for this engine's provider") {
			t.Errorf("refused with %q, want it to say OpenLoc has no integration for the provider", rec.Body.String())
		}
	}
	testutil.AssertStatus(t, patch(map[string]any{"name": "Renamed"}), http.StatusOK)

	after, err := q.GetMTEngine(context.Background(), db.GetMTEngineParams{ID: engine.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("reload engine: %v", err)
	}
	if after.Enabled || after.Name != "Renamed" {
		t.Errorf("enabled = %v, name = %q, want switched off and renamed", after.Enabled, after.Name)
	}
}

// An endpoint in an update request is ignored, exactly as it is on create.
// Honouring one would let a manager aim the deployment's engine at a host of
// their choosing: the pipeline POSTs the tenant's source text to it, and
// GET /{id}/languages fetches it from the server and hands back what it finds.
func TestIntegrationUpdateIgnoresAnApiUrlFromTheRequest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "EndpointTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@endpoint.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "mock")
	const url = "http://localhost:18080" + mtdefaults.MockVendorPath
	t.Setenv("ENV", "development")
	t.Setenv("PORT", "18080")
	engineID := seedBuiltIn(t, router, tenant.ID, owner.ID)

	rec := testutil.DoRequestWithRole(t, router, "PATCH",
		fmt.Sprintf("/api/mt-engines/%d", engineID),
		map[string]any{"name": "Renamed", "api_url": "http://evil.example.com"},
		owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	after, err := q.GetMTEngine(context.Background(), db.GetMTEngineParams{ID: engineID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("reload engine: %v", err)
	}
	if after.ApiUrl == nil || *after.ApiUrl != url {
		t.Errorf("api_url = %v, want the deployment's %q — a request may not set it", after.ApiUrl, url)
	}
	// The rename still lands: the name IS the org's.
	if after.Name != "Renamed" {
		t.Errorf("name = %q, want %q — renaming a deployment engine is allowed", after.Name, "Renamed")
	}
}

// A retype moves the endpoint with the type: a row retyped to a type the
// deployment supplies takes the deployment's address.
func TestIntegrationUpdateRetypeTakesTheNewTypesEndpoint(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "RetypeOKTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@retypeok.test", "pass", "owner")
	testutil.PreinstallMT(t, q, "deepl", "mock")
	const url = "http://localhost:18080" + mtdefaults.MockVendorPath
	t.Setenv("ENV", "development")
	t.Setenv("PORT", "18080")
	engine := testutil.SeedMTEngine(t, q, tenant.ID, "Our engine", "deepl")

	rec := testutil.DoRequestWithRole(t, router, "PATCH",
		fmt.Sprintf("/api/mt-engines/%d", engine.ID), map[string]any{"engine_type": "mock"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	after, err := q.GetMTEngine(context.Background(), db.GetMTEngineParams{ID: engine.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("reload engine: %v", err)
	}
	if after.EngineType != "mock" {
		t.Fatalf("engine_type = %q, want mock", after.EngineType)
	}
	if after.ApiUrl == nil || *after.ApiUrl != url {
		t.Errorf("api_url = %v, want the mock's own address %q", after.ApiUrl, url)
	}
}
