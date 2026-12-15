package ai_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A Langdock connection's endpoint is a region's, never a URL of the caller's
// choosing, on create and on edit; a key on it is checked live by the
// Langdock integration at that region.
func TestIntegrationLangdockConnection(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	engines := &keyEngines{good: map[string]bool{"ld-good": true}, refusal: vendorRefusal()}
	router := apptest.NewTestRouterWithCatalog(pool, nil, "", testutil.TestAICatalogWith(pool, engines))
	tenant := testutil.SeedTenant(t, q, "LangdockTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@langdock.test", "pass", "owner")
	do := func(method, path string, body map[string]any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}

	for _, bad := range []string{"", "https://evil.example.com/openai/eu", "https://api.langdock.com/openai/xx"} {
		rec := do("POST", "/api/ai/vendors/langdock/connections", map[string]any{"base_url": bad})
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	rec := do("POST", "/api/ai/vendors/langdock/connections", map[string]any{"base_url": "https://api.langdock.com/openai/us/v1/"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if !strings.Contains(rec.Body.String(), `"base_url":"https://api.langdock.com/openai/us"`) {
		t.Errorf("the region endpoint is stored without /v1: %s", rec.Body.String())
	}

	const eu = "https://api.langdock.com/openai/eu"
	rec = do("POST", "/api/ai/vendors/langdock/connections", map[string]any{"base_url": eu})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conn); err != nil {
		t.Fatal(err)
	}
	rec = do("PATCH", fmt.Sprintf("/api/ai/vendors/langdock/connections/%d", conn.Data.ID),
		map[string]any{"base_url": "https://evil.example.com/openai/eu"})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)

	add := func(key string) *httptest.ResponseRecorder {
		return do("POST", "/api/ai/vendors/langdock/tokens",
			map[string]any{"name": "Default", "api_key": key, "connection_id": conn.Data.ID, "purpose": "engine"})
	}
	testutil.AssertStatus(t, add("ld-good"), http.StatusCreated)
	rec = add("ld-bad")
	if rec.Code < 400 || rec.Code >= 500 || !strings.Contains(rec.Body.String(), "Langdock rejected this API key") {
		t.Errorf("a key Langdock refuses must be refused with Langdock named, got %d: %s", rec.Code, rec.Body.String())
	}
	for _, c := range engines.checks() {
		if c.provider != "langdock" || c.key.BaseURL != eu {
			t.Errorf("key checked at %s %q, want langdock at %s", c.provider, c.key.BaseURL, eu)
		}
	}
	if n := len(engines.checks()); n != 2 {
		t.Errorf("want both keys checked live, got %d checks", n)
	}
}

// Langdock serves Claude and Gemini in the EU and US regions only, so a
// connection whose keys run a Claude or Gemini engine cannot move to ch or
// global: every later call of that engine would be refused.
func TestIntegrationLangdockRegionKeepsClaudeAndGeminiEngines(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "LangdockRegionTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@langdock-region.test", "pass", "owner")
	do := func(method, path string, body map[string]any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}

	rec := do("POST", "/api/ai/vendors/langdock/connections", map[string]any{"base_url": "https://api.langdock.com/openai/eu"})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	conn, err := q.GetAIConnection(ctx, db.GetAIConnectionParams{ID: created.Data.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := q.CreateVendorToken(ctx, db.CreateVendorTokenParams{
		VendorID: conn.VendorID, Name: "Default", ApiKeyEncrypted: "enc", ConnectionID: conn.ID, KeyLast4: "abcd", Purpose: "engine",
	})
	if err != nil {
		t.Fatal(err)
	}
	engineOnModel := func(name, model string) int64 {
		t.Helper()
		e, err := q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: tenant.ID, Name: name, Purpose: "mt"})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := q.CreateAIEngineRow(ctx, db.CreateAIEngineRowParams{
			EngineID: e.ID, SourceLang: "*", TargetLangs: []string{"*"}, TokenID: &tok.ID, Model: model, Settings: []byte("{}"),
		}); err != nil {
			t.Fatal(err)
		}
		return e.ID
	}
	path := fmt.Sprintf("/api/ai/vendors/langdock/connections/%d", conn.ID)

	// A GPT engine alone does not hold the connection in EU or US.
	engineOnModel("GPT", "gpt-6-astra")
	rec = do("PATCH", path, map[string]any{"base_url": "https://api.langdock.com/openai/global"})
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = do("PATCH", path, map[string]any{"base_url": "https://api.langdock.com/openai/eu"})
	testutil.AssertStatus(t, rec, http.StatusOK)

	for _, model := range []string{"claude-sonnet-5-5", "gemini-4-argon"} {
		id := engineOnModel(model, model)
		rec = do("PATCH", path, map[string]any{"base_url": "https://api.langdock.com/openai/ch"})
		testutil.AssertStatus(t, rec, http.StatusConflict)
		if !strings.Contains(rec.Body.String(), model) {
			t.Errorf("409 must name the model in use: %s", rec.Body.String())
		}
		// US keeps the Claude and Gemini routes, so it stays allowed.
		rec = do("PATCH", path, map[string]any{"base_url": "https://api.langdock.com/openai/us"})
		testutil.AssertStatus(t, rec, http.StatusOK)
		if err := q.SoftDeleteAIEngine(ctx, db.SoftDeleteAIEngineParams{ID: id, TenantID: tenant.ID}); err != nil {
			t.Fatal(err)
		}
	}
}
