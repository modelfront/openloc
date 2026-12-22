package flowtest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// vendorFixture is a client org with its owner, and a vendor org of that
// client with its admin. The router has issue reporting on, so every route
// a deployment can mount is walked.
type vendorFixture struct {
	router      chi.Router
	pool        *pgxpool.Pool
	q           db.Querier
	client      db.Tenant
	clientOwner db.User
	vendor      db.Tenant
	vendorAdmin db.User
}

func newVendorFixture(t *testing.T) *vendorFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router, _ := apptest.NewTestRouterWithNotifications(pool, nil, []string{"operator@test.com"})
	f := &vendorFixture{router: router, pool: pool, q: q}
	f.client = testutil.SeedTenant(t, q, "Client Co")
	f.clientOwner = testutil.SeedUserWithRole(t, q, f.client.ID, "owner@client.example.com", "pass", "owner")
	f.vendor = testutil.SeedVendorTenant(t, q, f.client.ID, "Vendor Co")
	f.vendorAdmin = testutil.SeedUserWithRole(t, q, f.vendor.ID, "admin@vendor.example.com", "pass", "admin")
	return f
}

// asVendor sends a request with the vendor admin's session.
func (f *vendorFixture) asVendor(t *testing.T, method, path string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, f.router, method, path, body, f.vendorAdmin.ID, f.vendor.ID, "admin")
}

// vendorAllowedRoutes is the vendor org's surface, written out route by
// route: every other org-scoped route must refuse a vendor org. The
// notification stream is mounted only with a broker, which the test router
// has not; the barrier's unit test covers it.
var vendorAllowedRoutes = map[string]bool{
	"POST /api/auth/dev-role":                                      true,
	"GET /api/members":                                             true,
	"GET /api/members/page":                                        true,
	"GET /api/members/facets":                                      true,
	"GET /api/members/{userID}":                                    true,
	"GET /api/invites/accepted":                                    true,
	"PUT /api/members/{userID}/role":                               true,
	"PUT /api/members/{userID}/status":                             true,
	"PUT /api/members/{userID}/limits":                             true,
	"DELETE /api/members/{userID}":                                 true,
	"POST /api/members/{userID}/enable":                            true,
	"POST /api/members/{userID}/disable":                           true,
	"POST /api/members/{userID}/two-step/reset":                    true,
	"GET /api/invites/":                                            true,
	"POST /api/invites/":                                           true,
	"DELETE /api/invites/{inviteID}":                               true,
	"POST /api/invites/{inviteID}/resend":                          true,
	"GET /api/users/{userID}/language-pairs":                       true,
	"PUT /api/users/{userID}/language-pairs":                       true,
	"GET /api/languages":                                           true,
	"GET /api/tasks":                                               true,
	"GET /api/tasks/steps":                                         true,
	"GET /api/vendor-work/projects":                                true,
	"GET /api/vendor-work/projects/{projectID}":                    true,
	"GET /api/vendor-work/tasks":                                   true,
	"GET /api/vendor-work/candidates":                              true,
	"GET /api/vendor-work/limit-options":                           true,
	"POST /api/vendor-work/tasks/assign":                           true,
	"POST /api/vendor-work/tasks/due-date":                         true,
	"GET /api/vendor-work/tasks/ready-count":                       true,
	"GET /api/vendor-work/tasks/returned-count":                    true,
	"GET /api/vendor-work/internal-comments":                       true,
	"POST /api/vendor-work/tasks/send-back":                        true,
	"GET /api/vendor-work/tasks/answer-count":                      true,
	"POST /api/vendor-work/tasks/accept":                           true,
	"POST /api/vendor-work/tasks/decline":                          true,
	"POST /api/vendor-work/tasks/propose-deadline":                 true,
	"GET /api/vendor-work/projects/{projectID}/analyses":           true,
	"POST /api/vendor-work/projects/{projectID}/analyses":          true,
	"GET /api/vendor-work/analyses/{analysisID}":                   true,
	"GET /api/vendor-work/analyses/{analysisID}/export":            true,
	"DELETE /api/vendor-work/analyses/{analysisID}":                true,
	"POST /api/dashboards/":                                        true,
	"GET /api/dashboards/":                                         true,
	"PUT /api/dashboards/charts/{chartID}":                         true,
	"DELETE /api/dashboards/charts/{chartID}":                      true,
	"POST /api/dashboards/charts/{chartID}/copy":                   true,
	"PUT /api/dashboards/charts/{chartID}/dashboard":               true,
	"GET /api/dashboards/charts/{chartID}/data":                    true,
	"PUT /api/dashboards/charts/{chartID}/filters":                 true,
	"POST /api/dashboards/charts/{chartID}/filters/remove":         true,
	"POST /api/dashboards/charts/{chartID}/pin":                    true,
	"DELETE /api/dashboards/charts/{chartID}/pin":                  true,
	"POST /api/dashboards/charts/{chartID}/share":                  true,
	"DELETE /api/dashboards/charts/{chartID}/share":                true,
	"PUT /api/dashboards/charts/{chartID}/title":                   true,
	"GET /api/dashboards/metrics-catalog":                          true,
	"PUT /api/dashboards/order":                                    true,
	"GET /api/dashboards/pinned":                                   true,
	"PUT /api/dashboards/pinned/charts/{chartID}/dashboard":        true,
	"PUT /api/dashboards/pinned/order":                             true,
	"DELETE /api/dashboards/pinned/{pinnedID}":                     true,
	"GET /api/dashboards/pinned/{pinnedID}":                        true,
	"PUT /api/dashboards/pinned/{pinnedID}/chart-order":            true,
	"GET /api/dashboards/pinned/{pinnedID}/filter-options":         true,
	"PUT /api/dashboards/pinned/{pinnedID}/filters":                true,
	"PUT /api/dashboards/pinned/{pinnedID}/name":                   true,
	"GET /api/dashboards/pins":                                     true,
	"POST /api/dashboards/reset-defaults":                          true,
	"GET /api/dashboards/shared-count":                             true,
	"DELETE /api/dashboards/{dashboardID}":                         true,
	"GET /api/dashboards/{dashboardID}":                            true,
	"PUT /api/dashboards/{dashboardID}/chart-order":                true,
	"POST /api/dashboards/{dashboardID}/charts":                    true,
	"POST /api/dashboards/{dashboardID}/duplicate":                 true,
	"GET /api/dashboards/{dashboardID}/filter-options":             true,
	"PUT /api/dashboards/{dashboardID}/filters":                    true,
	"POST /api/dashboards/{dashboardID}/filters/remove":            true,
	"PUT /api/dashboards/{dashboardID}/name":                       true,
	"POST /api/dashboards/{dashboardID}/pin":                       true,
	"DELETE /api/dashboards/{dashboardID}/pin":                     true,
	"PUT /api/dashboards/{dashboardID}/visibility":                 true,
	"GET /api/shared/charts/{token}":                               true,
	"GET /api/shared/charts/{token}/data":                          true,
	"GET /api/projects/":                                           true,
	"GET /api/notifications/":                                      true,
	"GET /api/notifications/count":                                 true,
	"POST /api/notifications/read-all":                             true,
	"PATCH /api/notifications/{notificationID}/read":               true,
	"GET /api/notification-preferences":                            true,
	"POST /mcp":                                                    true,
	"GET /api/ai/vendors/":                                         true,
	"GET /api/ai/vendors/connections":                              true,
	"POST /api/ai/vendors/{provider}/connections":                  true,
	"DELETE /api/ai/vendors/{provider}/connections/{connectionID}": true,
	"PATCH /api/ai/vendors/{provider}/connections/{connectionID}":  true,
	"POST /api/ai/vendors/{provider}/tokens":                       true,
	"DELETE /api/ai/vendors/{provider}/tokens/{tokenID}":           true,
	"PATCH /api/ai/vendors/{provider}/tokens/{tokenID}":            true,
	"POST /api/chat/":                                              true,
	"POST /api/chat/confirm":                                       true,
	"GET /api/chat/conversations":                                  true,
	"DELETE /api/chat/conversations/{id}":                          true,
	"GET /api/chat/conversations/{id}/messages":                    true,
	"POST /api/chat/issue-reported":                                true,
	"GET /api/chat/models":                                         true,
	"GET /api/chat/ready":                                          true,
	"GET /api/chat/speech":                                         true,
	"POST /api/chat/speech":                                        true,
	"GET /api/chat/suggest-chart":                                  true,
	"POST /api/chat/uploads":                                       true,
	"GET /api/chat/uploads/{uploadID}":                             true,
	"GET /mcp":                                                     true,
	"DELETE /mcp":                                                  true,
	"GET /api/api-tokens/":                                         true,
	"POST /api/api-tokens/":                                        true,
	"DELETE /api/api-tokens/{tokenID}":                             true,
	"GET /api/oauth/connections":                                   true,
	"DELETE /api/oauth/connections/{familyID}":                     true,
	"PUT /api/notification-preferences":                            true,
	"GET /api/appearance":                                          true,
	"PUT /api/appearance":                                          true,
	"GET /api/datetime-format":                                     true,
	"PUT /api/datetime-format/me":                                  true,
	"GET /api/about":                                               true,
	"GET /api/store-terms":                                         true,
	"POST /api/store-terms/accept":                                 true,
	"GET /api/docs/":                                               true,
	"GET /api/docs/*":                                              true,
	"GET /api/docs/assets/*":                                       true,
	"GET /api/docs/search":                                         true,
	"GET /api/api-docs/":                                           true,
	"GET /api/api-docs/*":                                          true,
	"GET /api/api-docs/assets/*":                                   true,
	"GET /api/api-docs/openapi.json":                               true,
	"GET /api/api-docs/search":                                     true,
	"POST /api/issues":                                             true,
	"POST /api/issues/embed-pass":                                  true,
}

// vendorWorkRoutes are the CAT editor's routes a vendor org's member may take
// in the client's org while they hold a task of the job (auth/vendorwork.go).
// The walk's vendor admin holds none, so each must answer 403
// vendor_task_required, never pass and never be refused as restricted.
var vendorWorkRoutes = map[string]bool{
	"DELETE /api/jobs/{jobID}/holds/{translationID}":                      true,
	"DELETE /api/translations/{translationID}/comments/{commentID}":       true,
	"DELETE /api/translations/{translationID}/qa/{checkType}/ignore":      true,
	"GET /api/files/{fileID}/comment-counts":                              true,
	"GET /api/files/{fileID}/download":                                    true,
	"GET /api/files/{fileID}/export":                                      true,
	"GET /api/files/{fileID}/translations/{translationID}":                true,
	"GET /api/jobs/{jobID}/editor/comment-counts":                         true,
	"GET /api/jobs/{jobID}/editor/edits":                                  true,
	"GET /api/jobs/{jobID}/editor/fuzzy":                                  true,
	"GET /api/jobs/{jobID}/editor/index":                                  true,
	"GET /api/jobs/{jobID}/editor/refs":                                   true,
	"GET /api/jobs/{jobID}/editor/rows":                                   true,
	"GET /api/jobs/{jobID}/editor/search":                                 true,
	"GET /api/jobs/{jobID}/editor/word":                                   true,
	"GET /api/jobs/{jobID}/export":                                        true,
	"GET /api/jobs/{jobID}/holds":                                         true,
	"GET /api/jobs/{jobID}/leverage":                                      true,
	"GET /api/jobs/{jobID}/preview":                                       true,
	"GET /api/jobs/{jobID}/qa-report":                                     true,
	"GET /api/jobs/{jobID}/step-statuses":                                 true,
	"GET /api/jobs/{jobID}/term-bases":                                    true,
	"GET /api/jobs/{jobID}/tm-matches":                                    true,
	"GET /api/jobs/{jobID}/translations":                                  true,
	"GET /api/jobs/{jobID}/workflow/steps":                                true,
	"GET /api/projects/{projectID}/editor/comment-counts":                 true,
	"GET /api/projects/{projectID}/editor/edits":                          true,
	"GET /api/projects/{projectID}/editor/fuzzy":                          true,
	"GET /api/projects/{projectID}/editor/holds":                          true,
	"GET /api/projects/{projectID}/editor/index":                          true,
	"GET /api/projects/{projectID}/editor/qa-report":                      true,
	"GET /api/projects/{projectID}/editor/refs":                           true,
	"GET /api/projects/{projectID}/editor/rows":                           true,
	"GET /api/projects/{projectID}/editor/search":                         true,
	"GET /api/projects/{projectID}/editor/word":                           true,
	"GET /api/terminology/lookup":                                         true,
	"GET /api/tms/concordance":                                            true,
	"GET /api/translations/{translationID}/comments/mentionable":          true,
	"GET /api/translations/{translationID}/history":                       true,
	"GET /api/translations/{translationID}/qa":                            true,
	"GET /api/translations/{translationID}/step-statuses":                 true,
	"POST /api/files/{fileID}/propagate":                                  true,
	"POST /api/files/{fileID}/reimport":                                   true,
	"POST /api/files/{fileID}/reimport-xliff":                             true,
	"POST /api/files/{fileID}/translations/{translationID}/clear":         true,
	"POST /api/files/{fileID}/translations/{translationID}/unconfirm":     true,
	"POST /api/files/{fileID}/translations/{translationID}/unlock":        true,
	"POST /api/jobs/{jobID}/complete":                                     true,
	"POST /api/jobs/{jobID}/find-replace":                                 true,
	"POST /api/jobs/{jobID}/qa-report/export":                             true,
	"POST /api/jobs/{jobID}/run-qa":                                       true,
	"POST /api/jobs/{jobID}/segments/join":                                true,
	"POST /api/jobs/{jobID}/segments/split":                               true,
	"POST /api/jobs/{jobID}/segments/unjoin":                              true,
	"POST /api/jobs/{jobID}/spellcheck":                                   true,
	"POST /api/jobs/{jobID}/terms":                                        true,
	"POST /api/jobs/{jobID}/tm-apply":                                     true,
	"POST /api/jobs/{jobID}/translations/clear":                           true,
	"POST /api/jobs/{jobID}/translations/confirm":                         true,
	"POST /api/jobs/{jobID}/translations/confirm-all":                     true,
	"POST /api/jobs/{jobID}/translations/unconfirm":                       true,
	"POST /api/jobs/{jobID}/translations/unlock":                          true,
	"POST /api/jobs/{jobID}/workflow/advance":                             true,
	"POST /api/jobs/{jobID}/workflow/reject":                              true,
	"POST /api/projects/{projectID}/editor/complete":                      true,
	"POST /api/projects/{projectID}/editor/propagate":                     true,
	"POST /api/projects/{projectID}/editor/qa-report/export":              true,
	"POST /api/projects/{projectID}/editor/run-qa":                        true,
	"POST /api/spellcheck":                                                true,
	"POST /api/translations/{translationID}/comments/{commentID}/reopen":  true,
	"POST /api/translations/{translationID}/comments/{commentID}/share":   true,
	"POST /api/translations/{translationID}/comments/{commentID}/resolve": true,
	"POST /api/translations/{translationID}/qa":                           true,
	"POST /api/translations/{translationID}/qa/{checkType}/ignore":        true,
	"PUT /api/files/{fileID}/translations/batch-draft":                    true,
	"PUT /api/files/{fileID}/translations/{translationID}":                true,
	"PUT /api/files/{fileID}/translations/{translationID}/draft":          true,
	"PUT /api/jobs/{jobID}/holds/{translationID}":                         true,
}

// identityPrefixes hold the routes that need no org (the org picker, the
// profile, the platform operators' surface). They act on the user, not on an
// org, so the vendor barrier does not cover them; a new identity route
// elsewhere fails the walk until someone decides what a vendor org may do
// with it.
var identityPrefixes = []string{"/api/auth/", "/api/platform/", "/api/debug/"}

// Every org-scoped route either is on the vendor allow-list or answers 403
// vendor_org_restricted to a vendor org; a route added later is covered
// without touching this test.
func TestIntegrationVendorOrgRouteBarrier(t *testing.T) {
	f := newVendorFixture(t)
	identity, err := auth.GenerateIdentityToken(f.vendorAdmin.ID, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	// A path id no row has, so the allowed routes touch nothing.
	const missingID = "999999999"
	checked, allowed := 0, 0
	seen := map[string]bool{}
	err = chi.Walk(f.router, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		path := strings.TrimSuffix(pathParam.ReplaceAllString(route, missingID), "/*")
		if path == "" {
			path = "/"
		}
		// Public routes never see a tenant.
		anon := httptest.NewRecorder()
		f.router.ServeHTTP(anon, httptest.NewRequest(method, path, strings.NewReader("{}")))
		if anon.Code != http.StatusUnauthorized {
			if !vendorAllowedRoutes[method+" "+route] {
				return nil
			}
			// Docs answer anonymous callers too; with a session they pass
			// the barrier like every org-scoped route.
		} else {
			// An identity token reaches only the routes that need no org.
			rec := testutil.DoRequestWithRawToken(t, f.router, method, path, map[string]any{}, identity)
			if !strings.Contains(rec.Body.String(), "select an organization") {
				if !hasAnyPrefix(path, identityPrefixes) {
					t.Errorf("%s %s needs no org and is outside %v: decide what a vendor org may do with it", method, route, identityPrefixes)
				}
				return nil
			}
		}
		seen[method+" "+route] = true
		checked++
		rec := f.asVendor(t, method, path, map[string]any{})
		code := errorCode(t, rec)
		if vendorAllowedRoutes[method+" "+route] {
			allowed++
			if code == "vendor_org_restricted" || code == "client_inactive" {
				t.Errorf("%s %s is on the vendor allow-list but answers %d %s", method, route, rec.Code, rec.Body.String())
			}
			return nil
		}
		want := "vendor_org_restricted"
		if vendorWorkRoutes[method+" "+route] {
			want = "vendor_task_required"
		}
		if rec.Code != http.StatusForbidden || code != want {
			t.Errorf("%s %s for a vendor org = %d %s, want 403 %s", method, route, rec.Code, rec.Body.String(), want)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if checked < 300 {
		t.Fatalf("only %d org-scoped routes checked; the walk did not see the router", checked)
	}
	for route := range vendorAllowedRoutes {
		if !seen[route] && !strings.HasPrefix(route, "POST /api/auth/") {
			t.Errorf("allow-listed %s was not walked as an org-scoped route: the list is stale", route)
		}
	}
	for route := range vendorWorkRoutes {
		if !seen[route] {
			t.Errorf("vendor work route %s was not walked: the list is stale", route)
		}
	}
	if allowed == 0 {
		t.Fatal("no allow-listed route was walked")
	}
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// /api/v1 is closed to a vendor org on every credential path: session and
// access key.
func TestIntegrationVendorOrgClosedSurfaces(t *testing.T) {
	f := newVendorFixture(t)
	body := map[string]any{"content": "hi"}
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/projects/"},
		{http.MethodGet, "/api/v1/members/"},
		{http.MethodGet, "/api/v1/openapi.json"},
	} {
		rec := f.asVendor(t, c.method, c.path, body)
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "vendor_org_restricted" {
			t.Errorf("session %s %s = %d %s, want 403 vendor_org_restricted", c.method, c.path, rec.Code, rec.Body.String())
		}
	}

	key := testutil.SeedAPIToken(t, f.q, f.vendor.ID, f.vendorAdmin.ID, "write", time.Hour)
	for _, c := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/projects/"},
		{http.MethodGet, "/api/v1/invites/"},
	} {
		rec := testutil.DoRequestWithRawToken(t, f.router, c.method, c.path, body, key)
		if rec.Code != http.StatusForbidden || errorCode(t, rec) != "vendor_org_restricted" {
			t.Errorf("access key %s %s = %d %s, want 403 vendor_org_restricted", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
}

// The MCP server opens to a vendor org on every credential path: the
// barrier lets /mcp through, and the server lists the vendor tier's tools.
func TestIntegrationVendorOrgReachesMCP(t *testing.T) {
	f := newVendorFixture(t)
	list := map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}
	key := testutil.SeedAPIToken(t, f.q, f.vendor.ID, f.vendorAdmin.ID, "write", time.Hour)
	oauth := testutil.SeedOAuthToken(t, f.q, f.vendor.ID, f.vendorAdmin.ID, "write")
	for name, token := range map[string]string{"access key": key, "OAuth": oauth} {
		req := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"tools/list"}`))
		req.Header.Set("Authorization", "Bearer "+token)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "application/json, text/event-stream")
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s POST /mcp = %d %s, want 200", name, rec.Code, rec.Body.String())
			continue
		}
		got := rec.Body.String()
		if !strings.Contains(got, `"name":"openloc_list_my_tasks"`) || strings.Contains(got, `"name":"openloc_list_projects"`) {
			t.Errorf("%s tools/list is not the vendor tier: %s", name, got)
		}
	}
	// A session reaches the barrier's far side too; the transport then wants
	// its own Accept header, which is not a refusal.
	if rec := f.asVendor(t, http.MethodPost, "/mcp", list); rec.Code == http.StatusForbidden {
		t.Errorf("session POST /mcp = %d %s", rec.Code, rec.Body.String())
	}
}

// A vendor org works only while its client org is approved: a suspended,
// pending or closing client shuts it out, allowed routes included.
func TestIntegrationVendorOrgNeedsActiveClient(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if rec := f.asVendor(t, http.MethodGet, "/api/tasks", nil); rec.Code != http.StatusOK {
		t.Fatalf("GET /api/tasks with an active client = %d %s", rec.Code, rec.Body.String())
	}
	setStatus := func(status string) {
		t.Helper()
		if _, err := f.q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: f.client.ID, Status: status}); err != nil {
			t.Fatal(err)
		}
	}
	for _, status := range []string{"disabled", "pending", "rejected"} {
		setStatus(status)
		for _, path := range []string{"/api/tasks", "/api/members", "/api/tms"} {
			rec := f.asVendor(t, http.MethodGet, path, nil)
			if rec.Code != http.StatusForbidden || errorCode(t, rec) != "client_inactive" {
				t.Errorf("client %s: GET %s = %d %s, want 403 client_inactive", status, path, rec.Code, rec.Body.String())
			}
		}
	}
	setStatus("approved")
	if rec := f.asVendor(t, http.MethodGet, "/api/tasks", nil); rec.Code != http.StatusOK {
		t.Errorf("GET /api/tasks after the client is approved again = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := f.q.MarkTenantDeleting(ctx, f.client.ID); err != nil {
		t.Fatal(err)
	}
	if rec := f.asVendor(t, http.MethodGet, "/api/tasks", nil); rec.Code != http.StatusForbidden || errorCode(t, rec) != "client_inactive" {
		t.Errorf("client deleting: GET /api/tasks = %d %s, want 403 client_inactive", rec.Code, rec.Body.String())
	}
	// The vendor org's own status still comes first.
	if _, err := f.q.SetTenantStatus(ctx, db.SetTenantStatusParams{ID: f.vendor.ID, Status: "disabled"}); err != nil {
		t.Fatal(err)
	}
	if rec := f.asVendor(t, http.MethodGet, "/api/tasks", nil); rec.Code != http.StatusForbidden || errorCode(t, rec) != "org_pending" {
		t.Errorf("vendor disabled: GET /api/tasks = %d %s, want 403 org_pending", rec.Code, rec.Body.String())
	}
}

// The barrier leaves the client org alone: its owner keeps the whole app,
// the MCP server included.
func TestIntegrationVendorOrgClientUnaffected(t *testing.T) {
	f := newVendorFixture(t)
	rec := testutil.DoRequest(t, f.router, http.MethodPost, "/api/tms",
		map[string]any{"name": "Client TM", "source_language": "en", "target_languages": []string{"de"}}, f.clientOwner.ID, f.client.ID)
	if rec.Code >= 400 {
		t.Errorf("client POST /api/tms = %d %s", rec.Code, rec.Body.String())
	}
	rec = testutil.DoRequest(t, f.router, http.MethodPost, "/mcp",
		map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/list"}, f.clientOwner.ID, f.client.ID)
	if rec.Code == http.StatusForbidden {
		t.Errorf("client POST /mcp = %d %s", rec.Code, rec.Body.String())
	}
}

// A vendor admin reaches none of the client's data: not its projects, jobs,
// files or members, and not through the routes the vendor org may use.
func TestIntegrationVendorOrgCannotReachClientData(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	project := testutil.SeedProject(t, f.q, f.client.ID, "Client launch", "en", []string{"de"})
	file := testutil.SeedFile(t, f.q, project.ID, "client.txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "de")
	linguist := testutil.SeedUserWithRole(t, f.q, f.client.ID, "linguist@client.example.com", "pass", "linguist")
	testutil.SeedJobStep(t, f.q, project.SettingsProfileID, job.ID, &linguist.ID)
	invite, err := f.q.CreateInvite(ctx, db.CreateInviteParams{
		TenantID: f.client.ID, Email: "new@client.example.com", Role: "linguist", InvitedBy: f.clientOwner.ID,
		Token: "client-invite-token", Kind: auth.InviteKindMember,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true},
	})
	if err != nil {
		t.Fatal(err)
	}

	// Client routes by id: refused or not found, never the data.
	for _, path := range []string{
		fmt.Sprintf("/api/projects/%d", project.ID),
		fmt.Sprintf("/api/projects/%d/files", project.ID),
		fmt.Sprintf("/api/files/%d", file.ID),
		fmt.Sprintf("/api/jobs/%d", job.ID),
		fmt.Sprintf("/api/jobs/%d/segments", job.ID),
	} {
		rec := f.asVendor(t, http.MethodGet, path, nil)
		if rec.Code != http.StatusForbidden && rec.Code != http.StatusNotFound {
			t.Errorf("GET %s = %d %s, want 403 or 404", path, rec.Code, rec.Body.String())
		}
		if strings.Contains(rec.Body.String(), "Client launch") || strings.Contains(rec.Body.String(), "client.txt") {
			t.Errorf("GET %s leaks client data: %s", path, rec.Body.String())
		}
	}

	// The allowed lists show the vendor org's own rows only.
	for _, path := range []string{"/api/projects", "/api/members", "/api/tasks", "/api/invites/"} {
		rec := f.asVendor(t, http.MethodGet, path, nil)
		if rec.Code != http.StatusOK {
			t.Errorf("GET %s = %d %s", path, rec.Code, rec.Body.String())
			continue
		}
		for _, leak := range []string{"Client launch", "client.txt", "client.example.com"} {
			if strings.Contains(rec.Body.String(), leak) {
				t.Errorf("GET %s shows the client's %q: %s", path, leak, rec.Body.String())
			}
		}
	}

	// The allowed writes cannot reach a client member or invite.
	rec := f.asVendor(t, http.MethodPut, fmt.Sprintf("/api/members/%d/role", linguist.ID), map[string]any{"role": "admin"})
	if rec.Code < 400 {
		t.Errorf("vendor changed a client member's role: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.asVendor(t, http.MethodDelete, fmt.Sprintf("/api/members/%d", linguist.ID), nil)
	if rec.Code < 400 {
		t.Errorf("vendor removed a client member: %d %s", rec.Code, rec.Body.String())
	}
	rec = f.asVendor(t, http.MethodPut, fmt.Sprintf("/api/users/%d/language-pairs", linguist.ID),
		map[string]any{"pairs": []map[string]string{{"source_lang": "en", "target_lang": "fr"}}})
	if rec.Code < 400 {
		t.Errorf("vendor replaced a client member's language pairs: %d %s", rec.Code, rec.Body.String())
	}
	m, err := f.q.GetMembership(ctx, db.GetMembershipParams{UserID: linguist.ID, TenantID: f.client.ID})
	if err != nil || m.Role != "linguist" {
		t.Errorf("client linguist's membership after the vendor's writes = %+v (%v)", m, err)
	}
	for _, c := range []struct{ method, path string }{
		{http.MethodDelete, fmt.Sprintf("/api/invites/%d", invite.ID)},
		{http.MethodPost, fmt.Sprintf("/api/invites/%d/resend", invite.ID)},
	} {
		if rec := f.asVendor(t, c.method, c.path, nil); rec.Code < 400 {
			t.Errorf("vendor %s %s on a client invite = %d %s", c.method, c.path, rec.Code, rec.Body.String())
		}
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM invites WHERE id = $1`, invite.ID); n != 1 {
		t.Error("the vendor revoked the client's invite")
	}
}
