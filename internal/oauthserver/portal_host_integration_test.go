package oauthserver_test

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"openloc/internal/oauthserver"
	"openloc/internal/portalhost"
	"openloc/internal/testutil"
)

// On the app's own host a customer membership does not count: the consent page
// leaves the organization out, naming it in the form gets no code, and someone
// who is only a customer has nothing to connect.
func TestIntegrationOAuthConsent_LeavesCustomerOrgsOut(t *testing.T) {
	f := newFixture(t)
	hosts := portalhost.New("https://app.example.com", "portal.example.com")
	team := testutil.SeedTenant(t, f.q, "Team Org")
	both := testutil.SeedIdentity(t, f.q, "both@test.com")
	testutil.SeedMembership(t, f.q, both.ID, f.tenantA.ID, "requester")
	testutil.SeedMembership(t, f.q, both.ID, team.ID, "project_manager")
	only := testutil.SeedIdentity(t, f.q, "only@test.com")
	testutil.SeedMembership(t, f.q, only.ID, f.tenantA.ID, "requester")

	q := url.Values{
		"client_id": {f.clientID}, "redirect_uri": {f.redirect},
		"response_type": {"code"}, "scope": {"read"},
		"code_challenge": {oauthserver.PKCEChallengeForTest(verifier)}, "code_challenge_method": {"S256"},
	}
	do := func(method, body string, session map[string]string) *httptest.ResponseRecorder {
		path := "/oauth/authorize"
		if method == http.MethodGet {
			path += "?" + q.Encode()
		}
		req := httptest.NewRequest(method, path, strings.NewReader(body))
		req.Host = "app.example.com"
		req.Header.Set("Authorization", session["Authorization"])
		if method == http.MethodPost {
			req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		}
		rec := httptest.NewRecorder()
		hosts.Mark(f.router).ServeHTTP(rec, req)
		return rec
	}

	session := f.sessionFor(both.ID, team.ID, "project_manager")
	page := do(http.MethodGet, "", session)
	if page.Code != http.StatusOK || !strings.Contains(page.Body.String(), "Team Org") || strings.Contains(page.Body.String(), f.tenantA.Name) {
		t.Fatalf("consent page (%d) must offer the team's org only:\n%s", page.Code, page.Body.String())
	}
	approve := func(tenantID int64) string {
		form := cloneValues(q)
		form.Set("csrf", csrfRe.FindStringSubmatch(page.Body.String())[1])
		form.Set("decision", "approve")
		form.Set("tenant_id", fmt.Sprint(tenantID))
		return do(http.MethodPost, form.Encode(), session).Header().Get("Location")
	}
	if loc := approve(f.tenantA.ID); !strings.Contains(loc, "error=access_denied") {
		t.Errorf("the customer's org got %q, want access_denied", loc)
	}
	if loc := approve(team.ID); !strings.Contains(loc, "code=") {
		t.Errorf("the team's org got %q, want a code", loc)
	}

	if rec := do(http.MethodGet, "", f.sessionFor(only.ID, 0, "")); rec.Code != http.StatusForbidden {
		t.Errorf("someone who is only a customer: %d, want 403", rec.Code)
	}
}
