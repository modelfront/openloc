package auth

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func gateCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var env struct {
		Error struct{ Code string } `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatalf("body %q: %v", rec.Body.String(), err)
	}
	return env.Error.Code
}

func TestVendorRequestAllowed(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{"POST", "/api/auth/dev-role", true},
		{"GET", "/api/members", true},
		{"GET", "/api/members/page", true},
		{"GET", "/api/members/facets", true},
		{"GET", "/api/invites/accepted", true},
		{"PUT", "/api/members/7/role", true},
		{"DELETE", "/api/members/7", true},
		{"POST", "/api/members", false},
		{"GET", "/api/invites", true},
		{"GET", "/api/invites/", true},
		{"POST", "/api/invites/", true},
		{"DELETE", "/api/invites/3", true},
		{"POST", "/api/invites/3/resend", true},
		{"GET", "/api/users/7/language-pairs", true},
		{"PUT", "/api/users/7/language-pairs", true},
		{"GET", "/api/users/by-language-pair", false},
		{"GET", "/api/languages", true},
		{"GET", "/api/about", true},
		{"POST", "/api/about", false},
		{"POST", "/api/languages", false},
		{"GET", "/api/tasks", true},
		{"GET", "/api/tasks/steps", true},
		{"POST", "/api/tasks", false},
		{"GET", "/api/projects", true},
		{"GET", "/api/projects/", true},
		{"POST", "/api/projects/", false},
		{"GET", "/api/projects/1", false},
		{"GET", "/api/projects/1/tasks", false},
		{"GET", "/api/notifications/", true},
		{"GET", "/api/notifications/count", true},
		{"GET", "/api/notifications/stream", true},
		{"POST", "/api/notifications/read-all", true},
		{"PATCH", "/api/notifications/4/read", true},
		{"GET", "/api/notification-preferences", true},
		{"PUT", "/api/notification-preferences", true},
		{"GET", "/api/appearance", true},
		{"PUT", "/api/appearance", true},
		{"GET", "/api/datetime-format", true},
		{"PUT", "/api/datetime-format/me", true},
		{"PUT", "/api/org/datetime-format", false},
		{"GET", "/api/docs/", true},
		{"GET", "/api/docs/guides/customers-and-vendors", true},
		{"GET", "/api/api-docs/openapi.json", true},
		{"GET", "/api/issues", false},
		{"POST", "/mcp", true},
		{"GET", "/mcp", true},
		{"DELETE", "/mcp", true},
		{"PUT", "/mcp", false},
		{"POST", "/mcp/extra", false},
		{"GET", "/api/api-tokens", true},
		{"POST", "/api/api-tokens/", true},
		{"DELETE", "/api/api-tokens/12", true},
		{"PUT", "/api/api-tokens/12", false},
		{"GET", "/api/oauth/connections", true},
		{"DELETE", "/api/oauth/connections/0b8e7c52-2f4e-4e0b-9d3c-6f1f8d2a1b33", true},
		{"POST", "/api/oauth/connections", false},
		{"GET", "/api/v1/projects", false},
		{"POST", "/api/issues", true},
		{"POST", "/api/issues/embed-pass", true},
		{"PATCH", "/api/issues/2", false},
		{"GET", "/api/issues/2/attachments/3", false},
		{"POST", "/api/chat/", true},
		{"GET", "/api/chat/models", true},
		{"GET", "/api/chat/ready", true},
		{"POST", "/api/chat/confirm", true},
		{"GET", "/api/chat/conversations/9/messages", true},
		{"DELETE", "/api/chat/conversations/9", true},
		{"GET", "/api/chat/uploads/0b8e7c52-2f4e-4e0b-9d3c-6f1f8d2a1b33", true},
		{"GET", "/api/chat/playbooks", false},
		{"GET", "/api/ai/vendors", true},
		{"POST", "/api/ai/vendors/openai/tokens", true},
		{"PATCH", "/api/ai/vendors/claude/connections/3", true},
		{"POST", "/api/ai/vendors/ext:mockqe/tokens", false},
		{"GET", "/api/ai/vendors/openai/tokens/3/keyless-engines", false},
		{"POST", "/api/ai/vendors/openai/tokens/3/attach", false},
		{"POST", "/api/ai/extensions", false},
		{"GET", "/api/v1/projects/", false},
		{"GET", "/api/tms", false},
		{"GET", "/api/org/settings", false},
		{"GET", "/api/membersx", false},
		{"GET", "/api/tasksx", false},
		// The check reads the path chi routes on, so an encoded twin of an
		// allowed path is refused rather than judged by its decoded form.
		{"GET", "/api/%74asks", false},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if got := vendorRequestAllowed(req); got != tc.want {
			t.Errorf("%s %s allowed = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

func TestCheckTenantActiveVendorOrg(t *testing.T) {
	gate := func(g TenantGate) TenantActive {
		return func(context.Context, int64, int64) (TenantGate, error) { return g, nil }
	}
	allOn := VendorAIAccess{MCP: true, Assistant: true, Edits: true}
	vendor := TenantGate{Kind: TenantKindVendor, ClientActive: true, AI: allOn}
	noMCP := TenantGate{Kind: TenantKindVendor, ClientActive: true, AI: VendorAIAccess{Assistant: true, Edits: true}}
	for _, tc := range []struct {
		name     string
		gate     TenantGate
		method   string
		path     string
		wantOK   bool
		wantCode string
	}{
		{"vendor on the allow-list", vendor, "GET", "/api/tasks", true, ""},
		{"vendor off the allow-list", vendor, "POST", "/api/tms", false, "vendor_org_restricted"},
		{"vendor on mcp", vendor, "POST", "/mcp", true, ""},
		{"vendor making an access key", vendor, "POST", "/api/api-tokens", true, ""},
		{"vendor on the assistant", vendor, "POST", "/api/chat/", true, ""},
		{"client turned the assistant off", TenantGate{Kind: TenantKindVendor, ClientActive: true, AI: VendorAIAccess{MCP: true, Edits: true}}, "GET", "/api/chat/conversations", false, "vendor_assistant_off"},
		{"vendor on api v1", vendor, "GET", "/api/v1/projects", false, "vendor_org_restricted"},
		{"inactive client on mcp", TenantGate{Kind: TenantKindVendor}, "POST", "/mcp", false, "client_inactive"},
		{"disabled member on mcp", TenantGate{Kind: TenantKindVendor, ClientActive: true, MemberDisabled: true, AI: allOn}, "POST", "/mcp", false, "membership_disabled"},
		{"disabled vendor on mcp", TenantGate{Kind: TenantKindVendor, ClientActive: true, VendorDisabled: true, AI: allOn}, "POST", "/mcp", false, "vendor_org_disabled"},
		{"disabled vendor, allowed route", TenantGate{Kind: TenantKindVendor, ClientActive: true, VendorDisabled: true, AI: allOn}, "GET", "/api/tasks", false, "vendor_org_disabled"},
		{"client turned mcp off", noMCP, "POST", "/mcp", false, "vendor_mcp_off"},
		{"mcp off leaves the rest", noMCP, "GET", "/api/tasks", true, ""},
		{"mcp off leaves access keys", noMCP, "GET", "/api/api-tokens", true, ""},
		{"inactive client, allowed route", TenantGate{Kind: TenantKindVendor}, "GET", "/api/tasks", false, "client_inactive"},
		{"inactive client, restricted route", TenantGate{Kind: TenantKindVendor}, "POST", "/api/tms", false, "client_inactive"},
		{"customer org", TenantGate{Kind: TenantKindCustomer}, "POST", "/api/tms", true, ""},
		{"customer org on mcp", TenantGate{Kind: TenantKindCustomer}, "POST", "/mcp", true, ""},
		{"demo read", TenantGate{Kind: TenantKindDemo}, "GET", "/api/tms", true, ""},
		{"demo write", TenantGate{Kind: TenantKindDemo}, "POST", "/api/tms", false, "demo_read_only"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			_, ok := checkTenantActive(rec, req, gate(tc.gate), &Claims{TenantID: 1, UserID: 2, Role: RoleOwner}, false, false, nil)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (%d %s)", ok, tc.wantOK, rec.Code, rec.Body.String())
			}
			if tc.wantOK {
				return
			}
			if rec.Code != http.StatusForbidden || gateCode(t, rec) != tc.wantCode {
				t.Errorf("answer = %d %s, want 403 %s", rec.Code, rec.Body.String(), tc.wantCode)
			}
		})
	}
}

// A member of a vendor org its client turned off gets no editor grant in the
// client's org, even for a task the resolver would grant: the grant branch
// runs before the vendor gate, so it checks the vendor on its own.
func TestCheckTenantActiveDisabledVendorGetsNoGrant(t *testing.T) {
	gate := func(context.Context, int64, int64) (TenantGate, error) {
		return TenantGate{Kind: TenantKindVendor, ClientActive: true, VendorDisabled: true, AI: VendorAIAccess{MCP: true, Assistant: true, Edits: true}}, nil
	}
	granted := false
	work := func(context.Context, int64, int64, *http.Request) (ActingVendor, error) {
		granted = true
		return ActingVendor{ClientTenantID: 9}, nil
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/jobs/1/editor/index", nil)
	if !vendorWorkRequest(req) {
		t.Fatal("the test route is not an editor work route")
	}
	if _, ok := checkTenantActive(rec, req, gate, &Claims{TenantID: 1, UserID: 2, Role: RoleLinguist}, false, false, work); ok {
		t.Fatal("a member of a disabled vendor got through")
	}
	if granted {
		t.Error("the work grant was asked for a disabled vendor")
	}
	if rec.Code != http.StatusForbidden || gateCode(t, rec) != "vendor_org_disabled" {
		t.Errorf("answer = %d %s, want 403 vendor_org_disabled", rec.Code, rec.Body.String())
	}
}

// Every download route an online-only vendor org is refused is an editor
// route the acting request may take; nothing else of the editor is refused.
func TestVendorDownloadRoutesAreActingRoutes(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		download     bool
	}{
		{"GET", "/api/jobs/1/export", true},
		{"GET", "/api/files/1/export", true},
		{"GET", "/api/files/1/download", true},
		{"POST", "/api/files/1/reimport", true},
		{"POST", "/api/files/1/reimport-xliff", true},
		{"POST", "/api/jobs/1/qa-report/export", true},
		{"POST", "/api/projects/1/editor/qa-report/export", true},
		{"GET", "/api/jobs/1/editor/rows", false},
		{"GET", "/api/jobs/1/qa-report", false},
		{"POST", "/api/jobs/1/run-qa", false},
		{"GET", "/api/files/1/translations", false},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if !vendorWorkRequest(req) {
			t.Errorf("%s %s is no acting route", tc.method, tc.path)
		}
		if got := routeAllowed(vendorDownloadRoutes, req); got != tc.download {
			t.Errorf("%s %s download = %v, want %v", tc.method, tc.path, got, tc.download)
		}
	}
}
