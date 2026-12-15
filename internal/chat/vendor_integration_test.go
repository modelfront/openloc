package chat_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/chat"
)

// In a vendor org the assistant runs on the vendor org's own key and offers
// the model the vendor tier: no client-only tools, no highlights or tours,
// navigation over the vendor app's pages.
func TestIntegrationChatInAVendorOrg(t *testing.T) {
	f := newChatFixture(t, []*chat.Turn{{Text: "ok", StopReason: "end_turn"}})
	req := httptest.NewRequest("POST", "/api/chat", strings.NewReader(`{"message":"hi","allow_writes":true,"page_path":"/tasks/queue"}`))
	// Tenant A holds the Claude key the fixture's model checks for: here it
	// stands for the vendor org, which spends its own key.
	ctx := auth.WithVendorOrgForTest(req.Context(), auth.VendorOrg{VendorTenantID: f.tenantA.ID, ClientTenantID: f.tenantB.ID,
		AI: auth.VendorAIAccess{MCP: true, Assistant: true, Edits: true}})
	req = req.WithContext(auth.WithClaims(ctx, &auth.Claims{TenantID: f.tenantA.ID, UserID: f.ownerA.ID, Role: auth.RoleAdmin}))
	rec := httptest.NewRecorder()
	f.router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK || len(f.llm.seen) == 0 {
		t.Fatalf("vendor chat = %d %s", rec.Code, rec.Body.String())
	}
	offered := map[string]bool{}
	for _, tool := range f.llm.seen[0].Tools {
		offered[tool.Name] = true
	}
	for _, name := range []string{"openloc_list_vendor_tasks", "openloc_list_my_tasks", "navigate_to"} {
		if !offered[name] {
			t.Errorf("vendor assistant lacks %s", name)
		}
	}
	for _, name := range []string{"openloc_apply_mt", "openloc_list_projects", "openloc_create_project", "highlight", "start_tour"} {
		if offered[name] {
			t.Errorf("vendor assistant offers %s", name)
		}
	}
	system := f.llm.seen[0].FullSystem()
	if !strings.Contains(system, "vendor organization") || !strings.Contains(system, "their Tasks page") {
		t.Errorf("vendor system prompt: %s", system)
	}
}
