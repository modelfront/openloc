package auth_test

import (
	"net/http"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

var routeParam = regexp.MustCompile(`\{[^}]+\}`)

// closedOnPortal reports the answer of a path the Portal's host does not serve.
func closedOnPortal(code int, body string) bool {
	return code == http.StatusNotFound && strings.Contains(body, "endpoint not found")
}

// TestIntegrationPortalHost_OpenRoutes pins every route the Portal's own host
// serves. A route that turns up here opens to the internet on that host: list
// it only when a Portal page calls it.
func TestIntegrationPortalHost_OpenRoutes(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	var open []string
	err := chi.Walk(r, func(method, route string, _ http.Handler, _ ...func(http.Handler) http.Handler) error {
		path := strings.ReplaceAll(routeParam.ReplaceAllString(route, "1"), "*", "x")
		if !strings.HasPrefix(path, "/api/") && !strings.HasPrefix(path, "/mcp") && !strings.HasPrefix(path, "/oauth/") && !strings.HasPrefix(path, "/.well-known/") {
			return nil
		}
		rec := onHost(t, r, apptest.PortalHost, method, path, "", nil)
		if !closedOnPortal(rec.Code, rec.Body.String()) {
			open = append(open, method+" "+route)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(open)
	open = slices.Compact(open)
	want := strings.Split(strings.TrimSpace(openOnPortal), "\n")
	for _, o := range open {
		if !slices.Contains(want, o) {
			t.Errorf("open on the Portal's host, not listed: %s", o)
		}
	}
	for _, w := range want {
		if !slices.Contains(open, w) {
			t.Errorf("listed, not open on the Portal's host: %s", w)
		}
	}
}

// TestIntegrationPortalHost_TeamGetsNoProjects: a team role reaches the
// Translate page and the account there, a customer their projects too, and
// nobody the rest of the app.
func TestIntegrationPortalHost_TeamGetsNoProjects(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	org := testutil.SeedTenant(t, q, "Acme")
	tokens := map[string]string{}
	for _, role := range []string{auth.RoleOwner, auth.RoleProjectManager, auth.RoleLinguist, "requester"} {
		u := testutil.SeedUserWithRole(t, q, org.ID, role+"@acme.test", "pw", role)
		tokens[role] = portalToken(t, u.ID, org.ID, auth.NormalizeRole(role))
	}
	for role, tok := range tokens {
		for path, want := range map[string]bool{
			"/api/portal/config":   true,
			"/api/projects":        role == "requester",
			"/api/tasks":           role == "requester",
			"/api/members":         false,
			"/api/tms":             false,
			"/api/v1/projects":     false,
			"/api/portal/settings": false,
		} {
			rec := onHost(t, r, apptest.PortalHost, http.MethodGet, path, tok, nil)
			if got := rec.Code != http.StatusNotFound; got != want {
				t.Errorf("%s %s: %d, want served = %v", role, path, rec.Code, want)
			}
		}
	}
	// The same routes answer the team on the app's host.
	owner := testutil.SeedUserWithRole(t, q, org.ID, "boss@acme.test", "pw", auth.RoleOwner)
	for _, path := range []string{"/api/projects", "/api/members", "/api/tms"} {
		testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodGet, path, testutil.TestJWT(owner.ID, org.ID), nil), http.StatusOK)
	}
}

const openOnPortal = `
DELETE /api/api-tokens/{tokenID}
DELETE /api/jobs/{jobID}/holds/{translationID}
DELETE /api/oauth/connections/{familyID}
DELETE /api/portal/requests/{requestID}
DELETE /api/translations/{translationID}/comments/{commentID}
GET /api/about
GET /api/analyses/{analysisID}
GET /api/analyses/{analysisID}/export
GET /api/api-docs/
GET /api/api-docs/*
GET /api/api-docs/assets/*
GET /api/api-docs/openapi.json
GET /api/api-docs/search
GET /api/api-tokens/
GET /api/appearance
GET /api/auth/config
GET /api/auth/email-change
GET /api/auth/google
GET /api/auth/google/callback
GET /api/auth/me
GET /api/auth/microsoft
GET /api/auth/microsoft/callback
GET /api/auth/orgs
GET /api/auth/two-step
GET /api/config
GET /api/datetime-format
GET /api/docs/
GET /api/docs/*
GET /api/docs/assets/*
GET /api/docs/search
GET /api/files/{fileID}/comment-counts
GET /api/files/{fileID}/download
GET /api/invites/lookup/{token}
GET /api/jobs/{jobID}/
GET /api/jobs/{jobID}/editor/edits
GET /api/jobs/{jobID}/editor/fuzzy
GET /api/jobs/{jobID}/editor/index
GET /api/jobs/{jobID}/editor/refs
GET /api/jobs/{jobID}/editor/rows
GET /api/jobs/{jobID}/editor/search
GET /api/jobs/{jobID}/editor/word
GET /api/jobs/{jobID}/export
GET /api/jobs/{jobID}/holds
GET /api/jobs/{jobID}/leverage
GET /api/jobs/{jobID}/mt-preview
GET /api/jobs/{jobID}/preview
GET /api/jobs/{jobID}/qa-report
GET /api/jobs/{jobID}/step-statuses
GET /api/jobs/{jobID}/term-bases
GET /api/jobs/{jobID}/tm-matches
GET /api/jobs/{jobID}/workflow/steps
GET /api/languages
GET /api/notification-preferences
GET /api/notifications/
GET /api/notifications/count
GET /api/oauth/connections
GET /api/portal/config
GET /api/portal/draft
GET /api/portal/requests
GET /api/portal/requests/archive
GET /api/portal/requests/{requestID}
GET /api/portal/requests/{requestID}/download
GET /api/portal/setups
GET /api/projects/
GET /api/projects/{projectID}
GET /api/projects/{projectID}/analyses
GET /api/projects/{projectID}/events
GET /api/projects/{projectID}/jobs
GET /api/projects/{projectID}/settings
GET /api/store-terms
GET /api/tasks
GET /api/tasks/steps
GET /api/terminology/lookup
GET /api/tms/concordance
GET /api/translations/{translationID}/comments/
GET /api/translations/{translationID}/comments/mentionable
GET /api/translations/{translationID}/history
GET /api/translations/{translationID}/qa
GET /api/translations/{translationID}/step-statuses
PATCH /api/auth/me
PATCH /api/notifications/{notificationID}/read
PATCH /api/portal/requests/{requestID}
POST /api/api-tokens/
POST /api/auth/accept-invite
POST /api/auth/dev-login
POST /api/auth/email-change
POST /api/auth/email-change/confirm
POST /api/auth/forgot-password
POST /api/auth/invites/{token}/join
POST /api/auth/login
POST /api/auth/login/two-step
POST /api/auth/logout
POST /api/auth/orgs/{tenantID}/select
POST /api/auth/portal/join
POST /api/auth/portal/request
POST /api/auth/reset-password
POST /api/auth/signup
POST /api/auth/signup/verify
POST /api/auth/two-step/disable
POST /api/auth/two-step/enable
POST /api/auth/two-step/setup
POST /api/auth/two-step/verify
POST /api/errtrack/v1/notices/js
POST /api/files/{fileID}/propagate
POST /api/files/{fileID}/translations/{translationID}/clear
POST /api/files/{fileID}/translations/{translationID}/unconfirm
POST /api/issues
POST /api/issues/embed-pass
POST /api/jobs/{jobID}/clear-translations
POST /api/jobs/{jobID}/complete
POST /api/jobs/{jobID}/find-replace
POST /api/jobs/{jobID}/qa-report/export
POST /api/jobs/{jobID}/run-qa
POST /api/jobs/{jobID}/segments/join
POST /api/jobs/{jobID}/segments/split
POST /api/jobs/{jobID}/spellcheck
POST /api/jobs/{jobID}/translations/clear
POST /api/jobs/{jobID}/translations/confirm
POST /api/jobs/{jobID}/translations/confirm-all
POST /api/jobs/{jobID}/translations/unconfirm
POST /api/jobs/{jobID}/workflow/advance
POST /api/notifications/read-all
POST /api/portal/requests
POST /api/portal/requests/{requestID}/files
POST /api/portal/requests/{requestID}/send
POST /api/portal/translate
POST /api/projects/{projectID}/download
POST /api/spellcheck
POST /api/store-terms/accept
POST /api/translations/{translationID}/comments/
POST /api/translations/{translationID}/comments/{commentID}/reopen
POST /api/translations/{translationID}/comments/{commentID}/resolve
POST /api/translations/{translationID}/qa
PUT /api/appearance
PUT /api/datetime-format/me
PUT /api/files/{fileID}/translations/batch-draft
PUT /api/files/{fileID}/translations/{translationID}
PUT /api/files/{fileID}/translations/{translationID}/draft
PUT /api/jobs/{jobID}/holds/{translationID}
PUT /api/notification-preferences
`
