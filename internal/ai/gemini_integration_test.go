package ai_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A Gemini key goes in through the same API as any vendor's: checked live by
// the Gemini integration against the connection's endpoint, stored as an
// engine key or an assistant key, and refused with Gemini named when the
// integration says Google refused the key.
func TestIntegrationGeminiKeys(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	engines := &keyEngines{good: map[string]bool{"AIza-good": true}, refusal: vendorRefusal()}
	router := apptest.NewTestRouterWithCatalog(pool, nil, "", testutil.TestAICatalogWith(pool, engines))
	tenant := testutil.SeedTenant(t, q, "GeminiTenant")
	other := testutil.SeedTenant(t, q, "OtherTenant")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@gemini.test", "pass", "owner")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.test", "pass", "owner")
	const endpoint = "https://gemini-gateway.example.com"

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/gemini/connections",
		map[string]any{"base_url": endpoint}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &conn); err != nil {
		t.Fatalf("decode connection: %v", err)
	}
	add := func(key, purpose string) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/gemini/tokens",
			map[string]any{"name": purpose, "api_key": key, "connection_id": conn.Data.ID, "purpose": purpose},
			owner.ID, tenant.ID, "owner")
	}

	testutil.AssertStatus(t, add("AIza-good", "engine"), http.StatusCreated)
	testutil.AssertStatus(t, add("AIza-good", "assistant"), http.StatusCreated)

	rec = add("AIza-bad", "engine")
	if rec.Code < 400 || rec.Code >= 500 {
		t.Fatalf("a key Google calls invalid must be refused as the caller's problem, got %d: %s", rec.Code, rec.Body.String())
	}
	if !strings.Contains(rec.Body.String(), "Google Gemini rejected this API key") {
		t.Errorf("the refusal must say Gemini rejected the key: %s", rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "acme-corp") {
		t.Errorf("the vendor's words reached the client: %s", rec.Body.String())
	}
	checks := engines.checks()
	if len(checks) != 3 {
		t.Fatalf("want each of the 3 keys checked live, got %d checks", len(checks))
	}
	for _, c := range checks {
		if c.provider != "gemini" || c.key.BaseURL != endpoint {
			t.Errorf("key checked at %s %q, want gemini at the connection's endpoint", c.provider, c.key.BaseURL)
		}
	}

	toks, err := q.ListVendorTokens(t.Context(), tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	purposes := map[string]int{}
	for _, tok := range toks {
		if tok.Provider == "gemini" {
			purposes[tok.Purpose]++
		}
	}
	if purposes["engine"] != 1 || purposes["assistant"] != 1 {
		t.Errorf("want one engine and one assistant Gemini key, got %v", purposes)
	}

	// Another organization sees none of it.
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, otherOwner.ID, other.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var list struct {
		Data []struct {
			Provider string            `json:"provider"`
			Tokens   []json.RawMessage `json:"tokens"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &list)
	for _, v := range list.Data {
		if v.Provider == "gemini" && len(v.Tokens) != 0 {
			t.Errorf("another organization sees %d Gemini keys", len(v.Tokens))
		}
	}
}
