package auth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestCustomerRequestAllowed(t *testing.T) {
	for _, tc := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/api/auth/me", true},
		{"GET", "/api/languages", true},
		{"GET", "/api/about", true},
		{"POST", "/api/about", false},
		{"GET", "/api/portal/config", true},
		{"GET", "/api/portal/setups", true},
		{"GET", "/api/portal/parts", false},
		{"POST", "/api/portal/setups/mine", false},
		{"POST", "/api/portal/requests", true},
		{"GET", "/api/portal/requests", true},
		{"GET", "/api/portal/requests/7", true},
		{"GET", "/api/portal/requests/7/download", true},
		{"GET", "/api/portal/requests/7/text", false},
		{"POST", "/api/portal/translate", true},
		{"GET", "/api/portal/draft", true},
		{"POST", "/api/portal/requests/7/files", true},
		{"POST", "/api/portal/requests/7/send", true},
		{"POST", "/api/v1/portal/requests/7/files", true},
		{"POST", "/mcp", true},
		{"GET", "/mcp", true},
		{"DELETE", "/mcp", true},
		{"GET", "/api/oauth/connections", true},
		{"DELETE", "/api/oauth/connections/0f9a2b4c-1d2e-4f50-8a6b-7c8d9e0f1a2b", true},
		{"GET", "/api/portal/translate", false},
		{"GET", "/api/portal/requests/archive", true},
		{"POST", "/api/portal/requests/archive", false},
		{"GET", "/api/v1/portal/config", true},
		{"GET", "/api/v1/portal/setups", true},
		{"POST", "/api/v1/portal/requests", true},
		{"POST", "/api/v1/portal/translate", true},
		{"GET", "/api/v1/portal/requests/archive", true},
		{"GET", "/api/api-tokens/", true},
		{"POST", "/api/api-tokens/", true},
		{"DELETE", "/api/api-tokens/3", true},
		{"GET", "/api/appearance", true},
		{"GET", "/api/datetime-format", true},
		{"PUT", "/api/datetime-format/me", true},
		{"PUT", "/api/org/datetime-format", false},
		{"GET", "/api/docs/guides/customer-portal", true},
		{"POST", "/api/issues", true},
		{"POST", "/api/issues/embed-pass", true},
		{"GET", "/api/issues", false},
		{"GET", "/api/issues/2", false},
		// Their own requests as projects, and their tasks (each route then
		// checks the customer's own request).
		{"GET", "/api/projects", true},
		{"GET", "/api/projects/7", true},
		{"GET", "/api/projects/7/jobs", true},
		{"POST", "/api/projects/7/download", true},
		{"GET", "/api/tasks", true},
		{"GET", "/api/tasks/steps", true},
		{"GET", "/api/files/1/download", true},
		{"GET", "/api/v1/projects", true},
		{"GET", "/api/v1/projects/7", true},
		{"GET", "/api/v1/projects/7/jobs", true},
		{"GET", "/api/v1/files/1/source", true},
		{"POST", "/api/projects", false},
		{"PATCH", "/api/projects/7", false},
		{"DELETE", "/api/projects/7", false},
		{"GET", "/api/projects/creators", false},
		// The History, Analyses, Workflow and Settings tabs, read-only.
		{"GET", "/api/projects/7/events", true},
		{"GET", "/api/projects/7/settings", true},
		{"GET", "/api/projects/7/analyses", true},
		{"GET", "/api/analyses/3", true},
		{"GET", "/api/analyses/3/export", true},
		{"POST", "/api/projects/7/analyses", false},
		{"DELETE", "/api/analyses/3", false},
		{"GET", "/api/analyses/3/other", false},
		{"PATCH", "/api/projects/7/settings", false},
		{"PUT", "/api/projects/7/tms", false},
		{"PUT", "/api/projects/7/terminology", false},
		{"PUT", "/api/projects/7/workflow-steps", false},
		{"POST", "/api/projects/7/workflow/apply", false},
		{"GET", "/api/projects/7/settings/x", false},
		{"GET", "/api/projects/7/timings", false},
		{"GET", "/api/projects/7/labels", false},
		{"GET", "/api/projects/7/files", false},
		{"GET", "/api/projects/7/tasks", false},
		{"GET", "/api/projects/7/analysis", false},
		{"POST", "/api/v1/projects", false},
		{"PATCH", "/api/v1/projects/7", false},
		{"GET", "/api/v1/projects/7/files", false},
		// The CAT editor (each route then checks the customer's own request).
		{"GET", "/api/jobs/1", true},
		{"GET", "/api/jobs/1/editor/rows", true},
		{"GET", "/api/jobs/1/holds/stream", true},
		{"PUT", "/api/jobs/1/holds/9", true},
		{"PUT", "/api/files/1/translations/9", true},
		{"PUT", "/api/files/1/translations/9/draft", true},
		{"PUT", "/api/files/1/translations/batch-draft", true},
		{"POST", "/api/files/1/propagate", true},
		{"POST", "/api/jobs/1/translations/confirm-all", true},
		{"POST", "/api/jobs/1/translations/unconfirm", true},
		{"POST", "/api/files/1/translations/9/unconfirm", true},
		{"POST", "/api/jobs/1/workflow/advance", true},
		{"POST", "/api/jobs/1/complete", true},
		{"GET", "/api/jobs/1/export", true},
		{"GET", "/api/jobs/1/preview", true},
		{"POST", "/api/jobs/1/qa-report/export", true},
		{"POST", "/api/translations/9/qa/spelling/ignore", true},
		{"DELETE", "/api/translations/9/comments/4", true},
		{"GET", "/api/tms/concordance", true},
		{"GET", "/api/terminology/lookup", true},
		{"POST", "/api/spellcheck", true},
		// What only managers do in the editor, and the multi-file editor.
		{"POST", "/api/jobs/1/translations/lock", false},
		{"POST", "/api/jobs/1/translations/unlock", false},
		{"POST", "/api/files/1/translations/9/unlock", false},
		{"POST", "/api/jobs/1/ai-step", false},
		{"POST", "/api/jobs/1/rerun", false},
		{"POST", "/api/jobs/1/mt-apply", false},
		{"POST", "/api/jobs/1/terms", false},
		{"POST", "/api/jobs/1/workflow/reject", false},
		{"POST", "/api/jobs/1/assign", false},
		{"DELETE", "/api/jobs/1", false},
		{"GET", "/api/jobs/1/translations", false},
		{"POST", "/api/files/1/reimport-xliff", false},
		{"GET", "/api/files/1/segments", false},
		{"GET", "/api/projects/1/editor/rows", false},
		{"POST", "/api/projects/1/editor/qa-report/export", false},
		{"POST", "/api/projects/1/spellcheck-dictionary", false},
		// The admin side of the portal and everything outside it stay closed.
		{"GET", "/api/portal/settings", false},
		{"GET", "/api/store-terms", true},
		{"POST", "/api/store-terms/accept", false},
		{"POST", "/api/store-terms/start-trial", false},
		{"PUT", "/api/portal/settings", false},
		{"PUT", "/api/portal/config", false},
		{"GET", "/api/portal/requests/7/other", false},
		{"GET", "/api/files/1/export", false},
		{"POST", "/api/chat/", false},
		{"POST", "/api/oauth/connections", false},
		{"GET", "/api/notifications", false},
		{"GET", "/api/members", false},
		{"GET", "/api/%70ortal/config", false},
	} {
		req := httptest.NewRequest(tc.method, tc.path, nil)
		if got := customerRequestAllowed(req); got != tc.want {
			t.Errorf("%s %s allowed = %v, want %v", tc.method, tc.path, got, tc.want)
		}
	}
}

// The barrier holds a customer by either role: the credential's (a token
// minted while they were a customer) or the live membership (a manager
// demoted to customer whose browser token still says manager).
func TestCheckTenantActiveCustomer(t *testing.T) {
	gate := func(memberRole string) TenantActive {
		return func(context.Context, int64, int64) (TenantGate, error) {
			return TenantGate{Kind: TenantKindCustomer, MemberRole: memberRole}, nil
		}
	}
	for _, tc := range []struct {
		name                 string
		credRole, memberRole string
		method, path         string
		wantOK               bool
	}{
		{"customer on the portal", RoleCustomer, RoleCustomer, "POST", "/api/portal/requests", true},
		{"customer off the portal", RoleCustomer, RoleCustomer, "GET", "/api/members", false},
		{"demoted, token still says manager", RoleProjectManager, RoleCustomer, "GET", "/api/members", false},
		{"promoted, token still says customer", RoleCustomer, RoleProjectManager, "GET", "/api/members", false},
		{"manager", RoleProjectManager, RoleProjectManager, "GET", "/api/projects", true},
		{"operator with no membership", RoleOwner, "", "GET", "/api/projects", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			req := httptest.NewRequest(tc.method, tc.path, nil)
			_, ok := checkTenantActive(rec, req, gate(tc.memberRole), &Claims{TenantID: 1, UserID: 2, Role: tc.credRole}, false, false, nil)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v (%d %s)", ok, tc.wantOK, rec.Code, rec.Body.String())
			}
			if !tc.wantOK && (rec.Code != http.StatusForbidden || gateCode(t, rec) != "requester_restricted") {
				t.Errorf("answer = %d %s, want 403 requester_restricted", rec.Code, rec.Body.String())
			}
		})
	}
}

// A customer by either role goes on as a customer: the gates after the
// barrier (the editor's own-request checks) read the role from the claims,
// so a manager demoted to customer must not keep the manager's reach on the
// editor routes the barrier lets through.
func TestCheckTenantActiveSetsCustomerRole(t *testing.T) {
	gate := func(context.Context, int64, int64) (TenantGate, error) {
		return TenantGate{Kind: TenantKindCustomer, MemberRole: RoleCustomer}, nil
	}
	claims := &Claims{TenantID: 1, UserID: 2, Role: RoleProjectManager}
	rec := httptest.NewRecorder()
	if _, ok := checkTenantActive(rec, httptest.NewRequest("GET", "/api/jobs/1/editor/index", nil), gate, claims, false, false, nil); !ok {
		t.Fatalf("editor route refused: %d %s", rec.Code, rec.Body.String())
	}
	if claims.Role != RoleCustomer {
		t.Fatalf("role after the barrier = %q, want customer", claims.Role)
	}
}

func TestLinguistGatesRefuseOtherRoles(t *testing.T) {
	for _, tc := range []struct {
		role              string
		wantPass, decided bool
	}{
		{RoleOwner, true, true},
		{RoleProjectManager, true, true},
		{RoleLinguist, false, false},
		// A customer's own portal request is checked by the caller.
		{RoleCustomer, false, false},
		{"", false, true},
	} {
		ctx := WithClaims(context.Background(), &Claims{Role: tc.role})
		pass, decided := linguistGateRole(ctx)
		if pass != tc.wantPass || decided != tc.decided {
			t.Errorf("role %q: pass=%v decided=%v, want %v %v", tc.role, pass, decided, tc.wantPass, tc.decided)
		}
	}
}
