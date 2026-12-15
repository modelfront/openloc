package ai_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type deploymentResp struct {
	Name      string `json:"name"`
	BaseModel string `json:"base_model"`
}

type azureConnResp struct {
	Data struct {
		ID          int64            `json:"id"`
		BaseURL     string           `json:"base_url"`
		Deployments []deploymentResp `json:"deployments"`
		Models      []struct {
			ID     string `json:"id"`
			Params []struct {
				Key string `json:"key"`
			} `json:"params"`
		} `json:"models"`
	} `json:"data"`
}

// An Azure connection carries the deployments its resource serves: they are
// validated, stored with the connection, listed back only to its own tenant,
// and an engine can only run one its key's connection lists.
func TestIntegrationAzureConnectionDeployments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	router := apptest.NewTestRouter(pool)
	tenantA := testutil.SeedTenant(t, q, "AzureA")
	tenantB := testutil.SeedTenant(t, q, "AzureB")
	ownerA := testutil.SeedUserWithRole(t, q, tenantA.ID, "owner@azurea.test", "pass", "owner")
	pmA := testutil.SeedUserWithRole(t, q, tenantA.ID, "pm@azurea.test", "pass", "project_manager")
	ownerB := testutil.SeedUserWithRole(t, q, tenantB.ID, "owner@azureb.test", "pass", "owner")
	asOwnerA := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, ownerA.ID, tenantA.ID, "owner")
	}

	// Azure has no public default: the endpoint is required and must be an
	// Azure resource, because the key would otherwise go to another host.
	for _, base := range []string{"", "https://example.com"} {
		rec := asOwnerA("POST", "/api/ai/vendors/azure/connections", map[string]any{"base_url": base})
		testutil.AssertStatus(t, rec, http.StatusBadRequest)
	}
	rec := asOwnerA("POST", "/api/ai/vendors/azure/connections", map[string]any{
		"base_url": "https://acme.openai.azure.com", "deployments": []map[string]string{{"name": "x", "base_model": "claude-opus-5"}},
	})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	// Only Azure lists deployments.
	rec = asOwnerA("POST", "/api/ai/vendors/openai/connections", map[string]any{
		"deployments": []map[string]string{{"name": "x", "base_model": "gpt-5"}},
	})
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	// Writing a connection is owner/admin.
	pmRec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/azure/connections",
		map[string]any{"base_url": "https://acme.openai.azure.com"}, pmA.ID, tenantA.ID, "project_manager")
	testutil.AssertStatus(t, pmRec, http.StatusForbidden)

	rec = asOwnerA("POST", "/api/ai/vendors/azure/connections", map[string]any{
		"name": "Acme", "base_url": "https://acme.openai.azure.com",
		"deployments": []map[string]string{{"name": "prod-gpt5", "base_model": "gpt-5"}, {"name": "cheap", "base_model": "gpt-4o-mini"}},
	})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created azureConnResp
	testutil.DecodeJSON(t, rec, &created)
	connID := created.Data.ID
	if created.Data.BaseURL != "https://acme.openai.azure.com/openai" {
		t.Errorf("base_url = %q, want the normalized /openai root", created.Data.BaseURL)
	}
	if len(created.Data.Models) != 2 || created.Data.Models[0].ID != "prod-gpt5" {
		t.Fatalf("models = %+v, want the deployments in order", created.Data.Models)
	}

	// The manager-level list carries the deployments; tenant B sees none of them
	// and cannot write tenant A's connection.
	pmList := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors/connections", nil, pmA.ID, tenantA.ID, "project_manager")
	testutil.AssertStatus(t, pmList, http.StatusOK)
	if !strings.Contains(pmList.Body.String(), `"name":"prod-gpt5","base_model":"gpt-5"`) {
		t.Errorf("connection list lacks the deployments: %s", pmList.Body.String())
	}
	bList := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, ownerB.ID, tenantB.ID, "owner")
	testutil.AssertStatus(t, bList, http.StatusOK)
	if strings.Contains(bList.Body.String(), "prod-gpt5") {
		t.Errorf("tenant B sees tenant A's deployments: %s", bList.Body.String())
	}
	bPatch := testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/azure/connections/%d", connID),
		map[string]any{"deployments": []map[string]string{}}, ownerB.ID, tenantB.ID, "owner")
	testutil.AssertStatus(t, bPatch, http.StatusBadRequest)

	// A key on the connection, and an engine on one of its deployments.
	conn, err := q.GetAIConnection(ctx, db.GetAIConnectionParams{ID: connID, TenantID: tenantA.ID})
	if err != nil {
		t.Fatal(err)
	}
	tok, err := q.CreateVendorToken(ctx, db.CreateVendorTokenParams{
		Purpose:  "engine",
		VendorID: conn.VendorID, Name: "Default", ApiKeyEncrypted: "enc", ConnectionID: connID, KeyLast4: "abcd",
	})
	if err != nil {
		t.Fatal(err)
	}
	engine := engineOn(t, asOwnerA, tok.ID)
	// Not a deployment of this connection.
	testutil.AssertStatus(t, engine("gpt-5", nil), http.StatusBadRequest)
	// The base model decides the settings: GPT-5 takes no temperature.
	testutil.AssertStatus(t, engine("prod-gpt5", map[string]any{"temperature": 0.2}), http.StatusBadRequest)
	testutil.AssertStatus(t, engine("prod-gpt5", map[string]any{"effort": "low"}), http.StatusCreated)

	path := fmt.Sprintf("/api/ai/vendors/azure/connections/%d", connID)
	// The deployment the engine runs cannot be dropped.
	rec = asOwnerA("PATCH", path, map[string]any{"deployments": []map[string]string{{"name": "cheap", "base_model": "gpt-4o-mini"}}})
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "prod-gpt5") {
		t.Errorf("409 must name the deployment in use: %s", rec.Body.String())
	}
	// Keeping it while replacing the rest is fine, and the order is kept.
	rec = asOwnerA("PATCH", path, map[string]any{"deployments": []map[string]string{
		{"name": "fast", "base_model": "gpt-5-mini"}, {"name": "prod-gpt5", "base_model": "gpt-5"},
	}})
	testutil.AssertStatus(t, rec, http.StatusOK)
	// A rename without a deployments key keeps the stored list.
	rec = asOwnerA("PATCH", path, map[string]any{"name": "Acme EU"})
	testutil.AssertStatus(t, rec, http.StatusOK)
	var renamed azureConnResp
	testutil.DecodeJSON(t, rec, &renamed)
	got := renamed.Data.Deployments
	if len(got) != 2 || got[0].Name != "fast" || got[1].Name != "prod-gpt5" {
		t.Errorf("deployments after rename = %+v, want [fast prod-gpt5]", got)
	}
}

// An Azure key cannot move to a connection that does not list a deployment
// one of its engines runs: the engine would be left on a model its new
// resource does not serve. A connection that lists it takes the key.
func TestIntegrationAzureKeyMoveKeepsEngineDeployments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "AzureMove")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@azuremove.test", "pass", "owner")
	as := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}
	tok := testutil.SeedAIVendorTokenBase(t, q, tenant.ID, "azure", "Default", "enc", "https://a.openai.azure.com/openai")
	other := testutil.SeedAIVendorTokenBase(t, q, tenant.ID, "azure", "Other", "enc", "https://b.openai.azure.com/openai")
	same := testutil.SeedAIVendorTokenBase(t, q, tenant.ID, "azure", "Same", "enc", "https://c.openai.azure.com/openai")
	for _, conn := range []int64{tok.ConnectionID, same.ConnectionID} {
		if err := q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{ConnectionID: conn, Name: "prod-gpt5", BaseModel: "gpt-5"}); err != nil {
			t.Fatal(err)
		}
	}
	if err := q.InsertAIDeployment(ctx, db.InsertAIDeploymentParams{ConnectionID: other.ConnectionID, Name: "cheap", BaseModel: "gpt-4o-mini"}); err != nil {
		t.Fatal(err)
	}
	testutil.AssertStatus(t, engineOn(t, as, tok.ID)("prod-gpt5", nil), http.StatusCreated)

	path := fmt.Sprintf("/api/ai/vendors/azure/tokens/%d", tok.ID)
	connectionOf := func() int64 {
		t.Helper()
		cur, err := q.GetVendorToken(ctx, db.GetVendorTokenParams{ID: tok.ID, TenantID: tenant.ID})
		if err != nil {
			t.Fatal(err)
		}
		return cur.ConnectionID
	}
	rec := as("PATCH", path, map[string]any{"name": "Default", "connection_id": other.ConnectionID})
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "prod-gpt5") {
		t.Errorf("409 must name the deployment the engine runs: %s", rec.Body.String())
	}
	if got := connectionOf(); got != tok.ConnectionID {
		t.Errorf("a refused move left the key on connection %d, want %d", got, tok.ConnectionID)
	}
	rec = as("PATCH", path, map[string]any{"name": "Default", "connection_id": same.ConnectionID})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := connectionOf(); got != same.ConnectionID {
		t.Errorf("the allowed move left the key on connection %d, want %d", got, same.ConnectionID)
	}
}

// Only an Azure connection has deployments, so an empty list sent to any
// other vendor's connection changes nothing and is not checked against the
// models its engines run.
func TestIntegrationNonAzureConnectionIgnoresEmptyDeployments(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "OpenAIEmpty")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@openaiempty.test", "pass", "owner")
	as := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, tenant.ID, "owner")
	}
	tok := testutil.SeedAIVendorToken(t, q, tenant.ID, "openai", "Default", "enc")
	testutil.AssertStatus(t, engineOn(t, as, tok.ID)("gpt-4o", nil), http.StatusCreated)

	rec := as("PATCH", fmt.Sprintf("/api/ai/vendors/openai/connections/%d", tok.ConnectionID), map[string]any{"deployments": []map[string]string{}})
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// engineOn creates a review prompt as the caller and returns a function that
// creates an AI engine with one row on tokenID running model.
func engineOn(t *testing.T, as func(method, path string, body any) *httptest.ResponseRecorder, tokenID int64) func(model string, settings map[string]any) *httptest.ResponseRecorder {
	t.Helper()
	rec := as("POST", "/api/ai/prompts", map[string]any{"name": "Review", "prompt_text": "Review it.", "out_status": true})
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var prompt struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &prompt)
	return func(model string, settings map[string]any) *httptest.ResponseRecorder {
		return as("POST", "/api/ai/engines", map[string]any{"name": "Engine " + model, "rows": []map[string]any{{
			"source_lang": "en", "target_langs": []string{"fr"}, "system_prompt_id": prompt.Data.ID,
			"token_id": tokenID, "model": model, "settings": settings, "bad_output_action": "reject",
		}}})
	}
}
