package flowtest

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// mcpList sends tools/list to /mcp with a raw bearer token.
func mcpList(f *vendorFixture, token string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json, text/event-stream")
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	return rec
}

// storedAIAccess is the vendor's AI access as the client's Vendors list
// shows it.
func storedAIAccess(t *testing.T, f *vendorFixture) auth.VendorAIAccess {
	t.Helper()
	rec := testutil.DoRequest(t, f.router, http.MethodGet, "/api/vendor-orgs", nil, f.clientOwner.ID, f.client.ID)
	var list struct {
		Data []struct {
			AIAccess auth.VendorAIAccess `json:"ai_access"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Data) != 1 {
		t.Fatalf("vendor list = %d %s", rec.Code, rec.Body.String())
	}
	return list.Data[0].AIAccess
}

// The client's owner switches a vendor org's AI channels off and on; the
// vendor org's next request reads them, every other route stays as it was,
// and nobody else may change them.
func TestIntegrationVendorAIAccessSwitches(t *testing.T) {
	f := newVendorFixture(t)
	path := fmt.Sprintf("/api/vendor-orgs/%d/ai-access", f.vendor.ID)
	key := testutil.SeedAPIToken(t, f.q, f.vendor.ID, f.vendorAdmin.ID, "write", time.Hour)

	// On by default, as the Vendors list shows it.
	if got := storedAIAccess(t, f); got != (auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true}) {
		t.Errorf("default AI access = %+v, want all on", got)
	}
	if rec := mcpList(f, key); rec.Code != http.StatusOK {
		t.Fatalf("MCP with every switch on = %d %s", rec.Code, rec.Body.String())
	}

	// Each switch is stored on its own, except that edits needs a channel:
	// with MCP and the assistant both off it is stored off. The answer and the
	// list both say what was stored.
	putStores := func(sent, want auth.VendorAIAccess) {
		t.Helper()
		body := map[string]bool{"mcp": sent.MCP, "assistant": sent.Assistant, "edits": sent.Edits}
		rec := testutil.DoRequest(t, f.router, http.MethodPut, path, body, f.clientOwner.ID, f.client.ID)
		var got struct {
			Data auth.VendorAIAccess `json:"data"`
		}
		if rec.Code != http.StatusOK || json.Unmarshal(rec.Body.Bytes(), &got) != nil || got.Data != want {
			t.Fatalf("PUT %+v = %d %s, want %+v", sent, rec.Code, rec.Body.String(), want)
		}
		if stored := storedAIAccess(t, f); stored != want {
			t.Fatalf("after PUT %+v the Vendors list shows %+v, want %+v", sent, stored, want)
		}
	}
	put := func(access auth.VendorAIAccess) { t.Helper(); putStores(access, access) }
	put(auth.VendorAIAccess{MCP: true, Assistant: true, Edits: false})
	put(auth.VendorAIAccess{MCP: false, Assistant: true, Edits: true})
	put(auth.VendorAIAccess{MCP: true, Assistant: false, Edits: true})
	putStores(auth.VendorAIAccess{MCP: false, Assistant: false, Edits: true}, auth.VendorAIAccess{})
	// The vendor's own app learns them from /api/auth/me, to hide the
	// assistant its client switched off.
	rec := f.asVendor(t, http.MethodGet, "/api/auth/me", nil)
	var me struct {
		Data struct {
			AI *auth.VendorAIAccess `json:"vendor_ai_access"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &me); err != nil || me.Data.AI == nil || *me.Data.AI != (auth.VendorAIAccess{}) {
		t.Errorf("the vendor's /api/auth/me = %d %s, want its AI access all off", rec.Code, rec.Body.String())
	}
	if rec := testutil.DoRequest(t, f.router, http.MethodGet, "/api/auth/me", nil, f.clientOwner.ID, f.client.ID); strings.Contains(rec.Body.String(), "vendor_ai_access") {
		t.Errorf("the client's /api/auth/me carries a vendor's AI access: %s", rec.Body.String())
	}
	if rec := mcpList(f, key); rec.Code != http.StatusForbidden || errorCode(t, rec) != "vendor_mcp_off" {
		t.Errorf("MCP switched off = %d %s, want 403 vendor_mcp_off", rec.Code, rec.Body.String())
	}
	if rec := f.asVendor(t, http.MethodGet, "/api/chat/conversations", nil); rec.Code != http.StatusForbidden || errorCode(t, rec) != "vendor_assistant_off" {
		t.Errorf("assistant switched off = %d %s, want 403 vendor_assistant_off", rec.Code, rec.Body.String())
	}
	if rec := f.asVendor(t, http.MethodGet, "/api/tasks", nil); rec.Code != http.StatusOK {
		t.Errorf("the vendor's tasks with its AI channels off = %d %s", rec.Code, rec.Body.String())
	}

	// Only the client's owners and admins set them, all three at once.
	if rec := testutil.DoRequest(t, f.router, http.MethodPut, path, map[string]bool{"mcp": true}, f.clientOwner.ID, f.client.ID); rec.Code != http.StatusBadRequest {
		t.Errorf("a partial update = %d %s, want 400", rec.Code, rec.Body.String())
	}
	allOn := map[string]bool{"mcp": true, "assistant": true, "edits": true}
	if rec := f.asVendor(t, http.MethodPut, path, allOn); rec.Code != http.StatusForbidden || errorCode(t, rec) != "vendor_org_restricted" {
		t.Errorf("the vendor switching itself on = %d %s, want 403 vendor_org_restricted", rec.Code, rec.Body.String())
	}
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.example.com", "pass", "project_manager")
	if rec := testutil.DoRequestWithRole(t, f.router, http.MethodPut, path, allOn, pm.ID, f.client.ID, "project_manager"); rec.Code != http.StatusForbidden {
		t.Errorf("the client's project manager = %d %s, want 403", rec.Code, rec.Body.String())
	}
	other := testutil.SeedTenant(t, f.q, "Other Co")
	otherOwner := testutil.SeedUserWithRole(t, f.q, other.ID, "owner@other.example.com", "pass", "owner")
	if rec := testutil.DoRequest(t, f.router, http.MethodPut, path, allOn, otherOwner.ID, other.ID); rec.Code != http.StatusNotFound {
		t.Errorf("another client's owner = %d %s, want 404", rec.Code, rec.Body.String())
	}
	if rec := mcpList(f, key); rec.Code != http.StatusForbidden {
		t.Errorf("after the refused updates MCP = %d, want still off", rec.Code)
	}

	put(auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true})
	if rec := mcpList(f, key); rec.Code != http.StatusOK {
		t.Errorf("MCP switched back on = %d %s", rec.Code, rec.Body.String())
	}
}

// A vendor org keeps AI keys for its assistant only: it sees and adds only
// the assistant's providers, never MT, extensions or engines.
func TestIntegrationVendorOrgOwnAIKeysAreChatOnly(t *testing.T) {
	f := newVendorFixture(t)
	rec := f.asVendor(t, http.MethodGet, "/api/ai/vendors", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("vendor providers = %d %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Data []struct {
			Provider string `json:"provider"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode %s: %v", rec.Body.String(), err)
	}
	var providers []string
	for _, v := range body.Data {
		providers = append(providers, v.Provider)
	}
	slices.Sort(providers)
	if want := []string{"azure", "claude", "gemini", "langdock", "openai"}; !slices.Equal(providers, want) {
		t.Errorf("vendor providers = %v, want %v", providers, want)
	}
	if rec := f.asVendor(t, http.MethodPost, "/api/ai/vendors/deepl/connections", map[string]string{"name": "DeepL"}); rec.Code != http.StatusBadRequest {
		t.Errorf("a vendor adding a DeepL endpoint = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if rec := f.asVendor(t, http.MethodPost, "/api/ai/vendors/openai/connections", map[string]string{"name": "Ours"}); rec.Code >= 300 {
		t.Errorf("a vendor adding an OpenAI endpoint = %d %s", rec.Code, rec.Body.String())
	}

	// Its keys serve the assistant: a key with no purpose is an assistant
	// key, and an engine key is refused, as the vendor org runs no engines.
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) }))
	t.Cleanup(provider.Close)
	rec = f.asVendor(t, http.MethodPost, "/api/ai/vendors/claude/connections", map[string]string{"base_url": provider.URL})
	var conn struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &conn) != nil {
		t.Fatalf("a vendor adding a Claude endpoint = %d %s", rec.Code, rec.Body.String())
	}
	key := func(purpose string) *httptest.ResponseRecorder {
		body := map[string]any{"name": "Ours " + purpose, "api_key": "sk-test", "connection_id": conn.Data.ID}
		if purpose != "" {
			body["purpose"] = purpose
		}
		return f.asVendor(t, http.MethodPost, "/api/ai/vendors/claude/tokens", body)
	}
	if rec := key(""); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"purpose":"assistant"`) {
		t.Errorf("a vendor's key with no purpose = %d %s, want an assistant key", rec.Code, rec.Body.String())
	}
	if rec := key("engine"); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "purpose") {
		t.Errorf("a vendor's engine key = %d %s, want 400 on purpose", rec.Code, rec.Body.String())
	}

	// The client keeps every provider.
	rec = testutil.DoRequest(t, f.router, http.MethodGet, "/api/ai/vendors", nil, f.clientOwner.ID, f.client.ID)
	if !strings.Contains(rec.Body.String(), `"deepl"`) {
		t.Errorf("the client's providers lost DeepL: %s", rec.Body.String())
	}
}
