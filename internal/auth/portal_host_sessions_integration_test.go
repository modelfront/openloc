package auth_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/oauth2"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/portalhost"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// wantSessionOf fails unless rec set a session cookie whose Portal mark is
// portal.
func wantSessionOf(t *testing.T, rec *httptest.ResponseRecorder, portal bool) {
	t.Helper()
	claims, err := auth.ValidateToken(cookieValue(rec, "openloc_token"), testutil.TestJWTSecret)
	if err != nil {
		t.Fatalf("no session cookie (%v): %d %s", err, rec.Code, rec.Body.String())
	}
	if claims.Portal != portal {
		t.Errorf("session's Portal mark = %v, want %v", claims.Portal, portal)
	}
}

// TestIntegrationPortalHost_IssuedSessionsCarryTheHost: signing in, taking an
// invitation, choosing an organization and every step that replaces a session
// give one of the host they were asked on.
func TestIntegrationPortalHost_IssuedSessionsCarryTheHost(t *testing.T) {
	const pw = "Right-pw-123"
	for _, host := range []string{apptest.AppHost, apptest.PortalHost} {
		t.Run(host, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			portal := host == apptest.PortalHost
			sender := &fakeSender{}
			r := apptest.NewTestRouterWithPortalHost(pool, sender)
			org := testutil.SeedTenant(t, q, "Acme")
			owner := testutil.SeedUser(t, q, org.ID, "owner@acme.test", pw)
			person := func(name string) (db.User, string) {
				u := testutil.SeedUserWithRole(t, q, org.ID, name+"@acme.test", pw, auth.RoleProjectManager)
				if portal {
					return u, portalToken(t, u.ID, org.ID, auth.RoleProjectManager)
				}
				return u, testutil.TestJWTWithRole(u.ID, org.ID, auth.RoleProjectManager)
			}
			post := func(t *testing.T, path, token string, body any) *httptest.ResponseRecorder {
				t.Helper()
				rec := onHost(t, r, host, http.MethodPost, path, token, body)
				if rec.Code/100 != 2 {
					t.Fatalf("%s: %d %s", path, rec.Code, rec.Body.String())
				}
				return rec
			}
			inAnHour := pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}

			t.Run("password sign-in", func(t *testing.T) {
				u, _ := person("password")
				wantSessionOf(t, post(t, "/api/auth/login", "", map[string]string{"email": u.Email, "password": pw}), portal)
			})
			t.Run("dev sign-in", func(t *testing.T) {
				u, _ := person("dev")
				wantSessionOf(t, post(t, "/api/auth/dev-login", "", map[string]string{"email": u.Email}), portal)
			})
			t.Run("org select", func(t *testing.T) {
				_, tok := person("select")
				wantSessionOf(t, post(t, "/api/auth/orgs/"+itoa(org.ID)+"/select", tok, nil), portal)
			})
			t.Run("password reset", func(t *testing.T) {
				u, _ := person("reset")
				if _, err := q.CreatePasswordResetToken(t.Context(), db.CreatePasswordResetTokenParams{UserID: u.ID, TokenHash: auth.HashPAT("reset-link"), ExpiresAt: inAnHour}); err != nil {
					t.Fatal(err)
				}
				wantSessionOf(t, post(t, "/api/auth/reset-password", "", map[string]string{"token": "reset-link", "password": pw}), portal)
			})
			t.Run("invitation, new account", func(t *testing.T) {
				if _, err := q.CreateInvite(t.Context(), db.CreateInviteParams{TenantID: org.ID, Email: "invited@acme.test", Role: auth.RoleProjectManager, InvitedBy: owner.ID, Token: "invite-link", ExpiresAt: inAnHour, Kind: "member"}); err != nil {
					t.Fatal(err)
				}
				wantSessionOf(t, post(t, "/api/auth/accept-invite", "", map[string]string{"token": "invite-link", "password": pw}), portal)
			})
			t.Run("email change", func(t *testing.T) {
				_, tok := person("change")
				post(t, "/api/auth/email-change", tok, map[string]string{"email": "changed@acme.test"})
				link := ""
				for _, m := range sender.sent {
					if match := confirmLinkRE.FindStringSubmatch(m.Body); match != nil && m.To == "changed@acme.test" {
						link = match[1]
					}
				}
				wantSessionOf(t, post(t, "/api/auth/email-change/confirm", "", map[string]string{"token": link}), portal)
			})
			t.Run("two-step sign-in", func(t *testing.T) {
				r = apptest.NewTestRouterWithPortalHost(pool, sender) // a fresh limit on sign-in calls
				u, tok := person("twostep")
				var setup struct {
					Secret string `json:"secret"`
				}
				decodeData(t, post(t, "/api/auth/two-step/setup", tok, nil), &setup)
				rec := post(t, "/api/auth/two-step/enable", tok, map[string]string{"code": code(t, setup.Secret, time.Now())})
				wantSessionOf(t, rec, portal)
				var on struct {
					BackupCodes []string `json:"backup_codes"`
				}
				decodeData(t, rec, &on)
				rec = post(t, "/api/auth/two-step/verify", tok, map[string]string{"code": on.BackupCodes[0]})
				wantSessionOf(t, rec, portal)
				verified := cookieValue(rec, "openloc_token")

				var asked struct {
					Challenge string `json:"challenge"`
				}
				if err := json.Unmarshal(post(t, "/api/auth/login", "", map[string]string{"email": u.Email, "password": pw}).Body.Bytes(), &asked); err != nil {
					t.Fatal(err)
				}
				wantSessionOf(t, post(t, "/api/auth/login/two-step", "", map[string]string{"challenge": asked.Challenge, "code": on.BackupCodes[1]}), portal)
				wantSessionOf(t, post(t, "/api/auth/two-step/disable", verified, map[string]string{"code": on.BackupCodes[2]}), portal)
			})
		})
	}
}

// TestIntegrationPortalHost_SignUpAndProviderSessions is the same for the two
// ways in whose outside half is replaced here: the emailed sign-up code and a
// completed Google or Microsoft sign-in.
func TestIntegrationPortalHost_SignUpAndProviderSessions(t *testing.T) {
	const portalName = "portal.test"
	o, cleanup := newOAuthEnv(t)
	defer cleanup()
	testutil.SeedTenant(t, o.q, "Acme") // the server is set up
	o.h.SetPortalHost(portalName)
	o.h.SetTrialSignup(sharedTrials{})
	for host, portal := range map[string]bool{"app.test": false, portalName: true} {
		for _, provider := range []string{"google", "microsoft"} {
			t.Run(host+" "+provider, func(t *testing.T) {
				u := testutil.SeedIdentity(t, o.q, provider+"@"+host)
				r := chi.NewRouter()
				r.Use(portalhost.New(appBase, portalName).Mark)
				r.Get("/start", o.h.HandleGoogleLogin(func() *oauth2.Config { return o.cfg }, o.relay))
				r.Get("/callback", o.h.ProviderCallbackForTest(provider, o.cfg, o.relay, u.Email))
				start := onHost(t, r, host, http.MethodGet, "/start", "", nil)
				testutil.AssertStatus(t, start, http.StatusTemporaryRedirect)
				back := httptest.NewRequest(http.MethodGet, "/callback?"+url.Values{"code": {"c"}, "state": {stateCookie(start)}}.Encode(), nil)
				back.Host = host
				for _, c := range start.Result().Cookies() {
					back.AddCookie(&http.Cookie{Name: c.Name, Value: c.Value})
				}
				rec := httptest.NewRecorder()
				r.ServeHTTP(rec, back)
				wantSessionOf(t, rec, portal)
			})
		}
		t.Run(host+" sign-up code", func(t *testing.T) {
			email := "new@signup-" + host
			r := chi.NewRouter()
			r.Use(portalhost.New(appBase, portalName).Mark)
			r.Post("/signup", o.h.HandleRequestSignupCode)
			r.Post("/verify", o.h.HandleVerifySignupCode)
			rec := onHost(t, r, host, http.MethodPost, "/signup", "", map[string]string{"email": email, "password": "Right-pw-123", "name": "Pat Doe"})
			testutil.AssertStatus(t, rec, http.StatusOK)
			var asked struct {
				Token string `json:"signup_token"`
			}
			testutil.DecodeJSON(t, rec, &asked)
			sent := signupEnv{pool: o.pool, q: o.q, mail: o.mail}.lastCode(t, email)
			wantSessionOf(t, onHost(t, r, host, http.MethodPost, "/verify", "", map[string]string{"email": email, "code": sent, "signup_token": asked.Token}), portal)
		})
	}
}

// TestIntegrationPortalHost_OperatorAsCustomer: a platform operator signed in
// as a customer keeps that session on the app's host, where the customer has
// no organization.
func TestIntegrationPortalHost_OperatorAsCustomer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	org := testutil.SeedTenant(t, q, "Acme")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "c@acme.test", "pw", "requester")
	operator := testutil.SeedIdentity(t, q, "ops@operators.test")
	asCustomer, err := auth.GenerateUserImpersonationToken(auth.Session{}, operator.ID, customer.ID, org.ID, auth.RoleCustomer, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{"/api/portal/config", "/api/auth/me"} {
		testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodGet, path, asCustomer, nil), http.StatusOK)
	}
	var me struct {
		Data struct {
			TenantID int64 `json:"tenant_id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, onHost(t, r, apptest.AppHost, http.MethodGet, "/api/auth/me", asCustomer, nil), &me)
	if me.Data.TenantID != org.ID {
		t.Errorf("the operator's /me is in org %d, want %d", me.Data.TenantID, org.ID)
	}
	own := testutil.TestJWTWithRole(customer.ID, org.ID, auth.RoleCustomer)
	testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodGet, "/api/portal/config", own, nil), http.StatusUnauthorized)
}

// TestIntegrationPortalHost_CustomerAccessKey: the customer API is on the
// app's host alone, and a customer's access key keeps working there.
func TestIntegrationPortalHost_CustomerAccessKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	r := apptest.NewTestRouterWithPortalHost(pool, nil)
	org := testutil.SeedTenant(t, q, "Acme")
	customer := testutil.SeedUserWithRole(t, q, org.ID, "c@acme.test", "pw", "requester")
	key := testutil.SeedAPIToken(t, q, org.ID, customer.ID, "write", time.Hour)
	testutil.AssertStatus(t, onHost(t, r, apptest.AppHost, http.MethodGet, "/api/v1/portal/config", key, nil), http.StatusOK)
	testutil.AssertStatus(t, onHost(t, r, apptest.PortalHost, http.MethodGet, "/api/v1/portal/config", key, nil), http.StatusNotFound)
}
