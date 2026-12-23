package auth_test

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/api"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// portalToken is a session made on the Portal's host; tenantID 0 is one with
// no organization.
func portalToken(t *testing.T, userID, tenantID int64, role string) string {
	t.Helper()
	tok, err := auth.GenerateTokenSince(auth.Session{Portal: true}, userID, tenantID, role, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func onHost(t *testing.T, r http.Handler, host, method, path, token string, body any) *httptest.ResponseRecorder {
	t.Helper()
	return apptest.DoOnHost(t, r, host, method, path, body, token)
}

// TestIntegrationPortalHost_SessionsStayOnTheirHost: a session opens only the
// host it was made on, as a bearer and as a cookie, with and without an
// organization. One with no mark is the app's.
func TestIntegrationPortalHost_SessionsStayOnTheirHost(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	two := apptest.NewTestRouterWithPortalHost(pool, nil)
	one := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Acme")
	u := testutil.SeedUserWithRole(t, q, org.ID, "pm@acme.test", "pw", auth.RoleProjectManager)
	appTok := testutil.TestJWTWithRole(u.ID, org.ID, auth.RoleProjectManager)
	portalTok := portalToken(t, u.ID, org.ID, auth.RoleProjectManager)

	for _, c := range []struct {
		name, host, token string
		router            http.Handler
		want              int
	}{
		{"app session on the app", apptest.AppHost, appTok, two, http.StatusOK},
		{"app session on the Portal", apptest.PortalHost, appTok, two, http.StatusUnauthorized},
		{"Portal session on the Portal", apptest.PortalHost, portalTok, two, http.StatusOK},
		{"Portal session on the app", apptest.AppHost, portalTok, two, http.StatusUnauthorized},
		{"app session, one host", "localhost:5173", appTok, one, http.StatusOK},
		{"Portal session, one host", "localhost:5173", portalTok, one, http.StatusUnauthorized},
	} {
		// /api/portal/config is an org route, /api/auth/orgs one for any identity.
		for _, path := range []string{"/api/portal/config", "/api/auth/orgs"} {
			t.Run(c.name+" "+path, func(t *testing.T) {
				bearer := onHost(t, c.router, c.host, http.MethodGet, path, c.token, nil)
				req := httptest.NewRequest(http.MethodGet, path, nil)
				req.Host = c.host
				req.AddCookie(&http.Cookie{Name: "openloc_token", Value: c.token})
				cookie := httptest.NewRecorder()
				c.router.ServeHTTP(cookie, req)
				for how, rec := range map[string]*httptest.ResponseRecorder{"bearer": bearer, "cookie": cookie} {
					if rec.Code != c.want {
						t.Errorf("%s: %d, want %d: %s", how, rec.Code, c.want, rec.Body.String())
					}
					if c.want == http.StatusUnauthorized && !strings.Contains(rec.Body.String(), `"session_ended"`) {
						t.Errorf("%s: %s, want session_ended", how, rec.Body.String())
					}
				}
			})
		}
	}
}

// TestIntegrationPortalHost_CustomersHaveNoOrgOnTheApp: the app's host leaves
// customer memberships out everywhere an organization is listed or opened,
// and the Portal's host counts every membership.
func TestIntegrationPortalHost_CustomersHaveNoOrgOnTheApp(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	custOrg := testutil.SeedTenant(t, q, "Customer Org")
	teamOrg := testutil.SeedTenant(t, q, "Team Org")
	only := testutil.SeedUserWithRole(t, q, custOrg.ID, "only@acme.test", "Right-pw-123", "requester")
	both := testutil.SeedUserWithRole(t, q, custOrg.ID, "both@acme.test", "Right-pw-123", "requester")
	testutil.SeedMembership(t, q, both.ID, teamOrg.ID, auth.RoleLinguist)

	orgIDs := func(t *testing.T, host, token string) []int64 {
		rec := onHost(t, r, host, http.MethodGet, "/api/auth/orgs", token, nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct {
			Data []struct {
				TenantID int64 `json:"tenant_id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &body)
		ids := []int64{}
		for _, o := range body.Data {
			ids = append(ids, o.TenantID)
		}
		slices.Sort(ids)
		return ids
	}
	for _, c := range []struct {
		name  string
		host  string
		token string
		want  []int64
	}{
		{"customer only, app", apptest.AppHost, testutil.IdentityJWT(only.ID), []int64{}},
		{"customer only, Portal", apptest.PortalHost, portalToken(t, only.ID, 0, ""), []int64{custOrg.ID}},
		{"customer and team, app", apptest.AppHost, testutil.IdentityJWT(both.ID), []int64{teamOrg.ID}},
		{"customer and team, Portal", apptest.PortalHost, portalToken(t, both.ID, 0, ""), []int64{custOrg.ID, teamOrg.ID}},
	} {
		t.Run(c.name, func(t *testing.T) {
			if got := orgIDs(t, c.host, c.token); !slices.Equal(got, c.want) {
				t.Errorf("orgs = %v, want %v", got, c.want)
			}
		})
	}

	selectPath := "/api/auth/orgs/" + itoa(custOrg.ID) + "/select"
	t.Run("select", func(t *testing.T) {
		testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodPost, selectPath, testutil.IdentityJWT(only.ID), nil), http.StatusNotFound)
		testutil.AssertStatus(t, onHost(t, r, apptest.PortalHost, http.MethodPost, selectPath, portalToken(t, only.ID, 0, ""), nil), http.StatusOK)
	})
	t.Run("sign-in", func(t *testing.T) {
		login := map[string]string{"email": only.Email, "password": "Right-pw-123"}
		for host, want := range map[string]int64{apptest.AppHost: 0, apptest.PortalHost: custOrg.ID} {
			rec := onHost(t, r, host, http.MethodPost, "/api/auth/login", "", login)
			testutil.AssertStatus(t, rec, http.StatusOK)
			claims, err := auth.ValidateToken(cookieValue(rec, "openloc_token"), testutil.TestJWTSecret)
			if err != nil {
				t.Fatalf("%s: no session (%v): %s", host, err, rec.Body.String())
			}
			if claims.UserID != only.ID || claims.TenantID != want {
				t.Errorf("%s: session of user %d in org %d, want user %d in org %d", host, claims.UserID, claims.TenantID, only.ID, want)
			}
		}
	})
	t.Run("a session of a customer membership", func(t *testing.T) {
		testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodGet, "/api/portal/config", testutil.TestJWTWithRole(only.ID, custOrg.ID, auth.RoleCustomer), nil), http.StatusUnauthorized)
		testutil.AssertStatus(t, onHost(t, r, apptest.PortalHost, http.MethodGet, "/api/portal/config", portalToken(t, only.ID, custOrg.ID, auth.RoleCustomer), nil), http.StatusOK)
	})
	t.Run("me", func(t *testing.T) {
		rec := onHost(t, r, apptest.AppHost, http.MethodGet, "/api/auth/me", testutil.TestJWTWithRole(only.ID, custOrg.ID, auth.RoleCustomer), nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if body := rec.Body.String(); !strings.Contains(body, `"email":"only@acme.test"`) || !strings.Contains(body, `"needs_org_selection":true`) || strings.Contains(body, "Customer Org") {
			t.Errorf("me on the app = %s, want the person with no organization", body)
		}
	})
	t.Run("one host counts them", func(t *testing.T) {
		rec := testutil.DoRequestWithRawToken(t, apptest.NewTestRouter(pool), http.MethodGet, "/api/auth/orgs", nil, testutil.IdentityJWT(only.ID))
		if !strings.Contains(rec.Body.String(), "Customer Org") {
			t.Errorf("one host lists %s, want the customer's org", rec.Body.String())
		}
	})
}

// TestIntegrationPortalHost_JoinOnlyThere: with two hosts nobody becomes a
// customer on the app's.
func TestIntegrationPortalHost_JoinOnlyThere(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	portalOrg(t, pool, q, "joiners.test", true)
	u := testutil.SeedIdentity(t, q, "new@joiners.test")

	for _, path := range []string{portalJoinPath, "/api/auth/portal/request"} {
		testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodPost, path, testutil.IdentityJWT(u.ID), nil), http.StatusNotFound)
	}
	if n := membershipCount(t, pool, u.ID); n != 0 {
		t.Fatalf("%d memberships after a join on the app's host, want 0", n)
	}
	testutil.AssertStatus(t, onHost(t, r, apptest.PortalHost, http.MethodPost, portalJoinPath, portalToken(t, u.ID, 0, ""), nil), http.StatusOK)
	if n := membershipCount(t, pool, u.ID); n != 1 {
		t.Errorf("%d memberships after a join on the Portal's host, want 1", n)
	}
}

// TestIntegrationPortalHost_ConfigSaysSo: only the Portal's own host says it
// is one; both hosts name its address, a server with one host none.
func TestIntegrationPortalHost_ConfigSaysSo(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	two := apptest.NewTestRouterWithPortalHost(pool, nil)
	url := "https://" + apptest.PortalHost
	for _, c := range []struct {
		name, host string
		router     http.Handler
		onPortal   bool
		portalURL  *string
	}{
		{"Portal", apptest.PortalHost, two, true, &url},
		{"app", apptest.AppHost, two, false, &url},
		{"one host", apptest.PortalHost, apptest.NewTestRouter(pool), false, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := onHost(t, c.router, c.host, http.MethodGet, "/api/auth/config", "", nil)
			testutil.AssertStatus(t, rec, http.StatusOK)
			var got struct {
				PortalHost *bool   `json:"portal_host"`
				PortalURL  *string `json:"portal_url"`
			}
			testutil.DecodeJSON(t, rec, &got)
			if got.PortalHost == nil || *got.PortalHost != c.onPortal {
				t.Errorf("portal_host = %v, want %v: %s", got.PortalHost, c.onPortal, rec.Body.String())
			}
			if (got.PortalURL == nil) != (c.portalURL == nil) || (got.PortalURL != nil && *got.PortalURL != *c.portalURL) {
				t.Errorf("portal_url in %s, want %v", rec.Body.String(), c.portalURL)
			}
		})
	}
}

// TestIntegrationPortalHost_EmailLinks: a password reset link opens the host
// it was asked on, and never one from a forged Host header.
func TestIntegrationPortalHost_EmailLinks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	org := testutil.SeedTenant(t, q, "Acme")
	u := testutil.SeedUserWithRole(t, q, org.ID, "ana@acme.test", "pw", "requester")
	for _, c := range []struct{ name, host, want string }{
		{"Portal", apptest.PortalHost, "https://" + apptest.PortalHost},
		{"app", apptest.AppHost, "https://" + apptest.AppHost},
		{"forged", "evil.example.net", "https://" + apptest.AppHost},
	} {
		t.Run(c.name, func(t *testing.T) {
			sender := &fakeSender{}
			r := apptest.NewTestRouterWithPortalHost(pool, sender)
			testutil.AssertStatus(t, onHost(t, r, c.host, http.MethodPost, "/api/auth/forgot-password", "", map[string]string{"email": u.Email}), http.StatusOK)
			if len(sender.sent) != 1 {
				t.Fatalf("%d emails, want 1", len(sender.sent))
			}
			body := sender.sent[0].Body
			if !strings.Contains(body, `href="`+c.want+`/reset-password/`) {
				t.Errorf("no reset link on %s in:\n%s", c.want, body)
			}
			if strings.Contains(body, "evil.example.net") {
				t.Error("the forged host is in the email")
			}
		})
	}
}

// TestIntegrationPortalHost_OAuth: Google and Microsoft sign-in from the
// Portal's host returns to it, through the registered address when that one
// forwards to it, else through the Portal's own.
func TestIntegrationPortalHost_OAuth(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := func(base, portal, domain string, labels ...string) chi.Router {
		return api.NewRouter(api.Deps{
			Queries: db.New(pool), DB: pool, JWTSecret: testutil.TestJWTSecret,
			GoogleClientID: "id", GoogleClientSecret: "secret", MicrosoftClientID: "id", MicrosoftClientSecret: "secret",
			BaseURL: "https://" + base, PortalHost: portal, OAuthRelayDomain: domain, OAuthRelayLabels: labels,
		})
	}
	start := func(t *testing.T, r http.Handler, host, provider string) (redirectURI, state string) {
		rec := onHost(t, r, host, http.MethodGet, "/api/auth/"+provider, "", nil)
		testutil.AssertStatus(t, rec, http.StatusTemporaryRedirect)
		loc, err := url.Parse(rec.Header().Get("Location"))
		if err != nil {
			t.Fatal(err)
		}
		return loc.Query().Get("redirect_uri"), loc.Query().Get("state")
	}
	for _, provider := range []string{"google", "microsoft"} {
		path := "/api/auth/" + provider + "/callback"
		for _, c := range []struct {
			name, base, portal, domain string
			labels                     []string
			relayed                    bool
		}{
			{"any label", "app.example.com", "portal.app.example.com", "app.example.com", nil, true},
			{"the one label", "eu.app.example.com", "portal.eu.app.example.com", "eu.app.example.com", []string{"portal"}, true},
			{"no relay", "app.example.com", "portal.example.com", "", nil, false},
			{"a relay that does not cover the Portal", "app.example.com", "portal.example.com", "app.example.com", nil, false},
		} {
			t.Run(provider+" "+c.name, func(t *testing.T) {
				r := router(c.base, c.portal, c.domain, c.labels...)
				uri, state := start(t, r, c.portal, provider)
				if !c.relayed {
					if uri != "https://"+c.portal+path || strings.HasPrefix(state, "h=") {
						t.Errorf("redirect_uri %s, state %s; want the Portal's own callback and no stamp", uri, state)
					}
					return
				}
				if uri != "https://"+c.base+path || !strings.HasPrefix(state, "h="+c.portal+"|") {
					t.Fatalf("redirect_uri %s, state %s; want the app's callback, stamped for the Portal", uri, state)
				}
				back := onHost(t, r, c.base, http.MethodGet, path+"?code=c&state="+url.QueryEscape(state), "", nil)
				if loc := back.Header().Get("Location"); !strings.HasPrefix(loc, "https://"+c.portal+path+"?") {
					t.Errorf("the app's callback went to %q, want the Portal's", loc)
				}
			})
		}
	}

	r := router("eu.app.example.com", "portal.eu.app.example.com", "eu.app.example.com", "portal")
	for _, c := range []struct{ name, host, state, want string }{
		{"a label not listed", "eu.app.example.com", "h=other.eu.app.example.com|n", "https://eu.app.example.com/login?error=invalid_state"},
		{"a foreign host", "eu.app.example.com", "h=portal.evil.example.net|n", "https://eu.app.example.com/login?error=invalid_state"},
		{"the Portal forwards nowhere", "portal.eu.app.example.com", "h=eu.app.example.com|n", "https://portal.eu.app.example.com/portal/sign-in?error=invalid_state"},
		{"the Portal without a cookie", "portal.eu.app.example.com", "h=portal.eu.app.example.com|n", "https://portal.eu.app.example.com/portal/sign-in?error=invalid_state"},
	} {
		t.Run(c.name, func(t *testing.T) {
			rec := onHost(t, r, c.host, http.MethodGet, "/api/auth/google/callback?code=c&state="+url.QueryEscape(c.state), "", nil)
			if loc := rec.Header().Get("Location"); loc != c.want {
				t.Errorf("went to %q, want %q", loc, c.want)
			}
		})
	}
}

// TestIntegrationPortalHost_TwoStepResetLink: the notice about a two-step
// reset opens Settings where the person signs in, whoever did the reset.
func TestIntegrationPortalHost_TwoStepResetLink(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	org := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUser(t, q, org.ID, "owner@acme.test", "pw")
	for role, host := range map[string]string{"requester": apptest.PortalHost, auth.RoleLinguist: apptest.AppHost} {
		t.Run(role, func(t *testing.T) {
			sender := &fakeSender{}
			r := apptest.NewTestRouterWithPortalHost(pool, sender)
			u := testutil.SeedUserWithRole(t, q, org.ID, role+"@acme.test", "pw", role)
			if _, err := pool.Exec(t.Context(), "UPDATE users SET totp_secret_encrypted = 'secret', totp_enabled_at = now() WHERE id = $1", u.ID); err != nil {
				t.Fatal(err)
			}
			rec := onHost(t, r, apptest.AppHost, http.MethodPost, "/api/members/"+itoa(u.ID)+"/two-step/reset", testutil.TestJWT(owner.ID, org.ID), nil)
			testutil.AssertStatus(t, rec, http.StatusNoContent)
			if len(sender.sent) != 1 || !strings.Contains(sender.sent[0].Body, `href="https://`+host+`/settings"`) {
				t.Errorf("emails = %+v, want one linking to Settings on %s", sender.sent, host)
			}
		})
	}
}
