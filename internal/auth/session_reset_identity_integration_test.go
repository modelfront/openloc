package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A session from before a password reset cannot be turned into a new one on
// the org-picker routes: selecting an org, entering the demo and leaving it
// all answer 401 session_ended when the token's user, or on a demo visit the
// visitor, changed their password.
func TestIntegrationIdentityRoutesRefuseASessionFromBeforeAPasswordReset(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	customer := testutil.SeedTenant(t, q, "ResetCustomer")
	owner := testutil.SeedUserWithRole(t, q, customer.ID, "owner@reset-identity.test", "pw", "owner")
	demo := testutil.SeedTenant(t, q, "ResetDemo")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID); err != nil {
		t.Fatal(err)
	}
	guide := testutil.SeedUserWithRole(t, q, demo.ID, "guide@reset-identity.test", "pw", "owner")

	demoToken, err := auth.GenerateDemoToken(auth.Session{}, guide.ID, demo.ID, owner.ID, customer.ID, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	ownerToken := testutil.TestJWTWithRole(owner.ID, customer.ID, "owner")

	// Both tokens work before the reset.
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, demoToken), http.StatusOK)
	testutil.AssertStatus(t, testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, ownerToken), http.StatusOK)

	if _, err := pool.Exec(ctx, `UPDATE users SET password_changed_at = now() + interval '2 seconds' WHERE id = $1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct{ name, path, token string }{
		{"leave the demo", "/api/auth/demo/leave", demoToken},
		{"select an org", fmt.Sprintf("/api/auth/orgs/%d/select", customer.ID), ownerToken},
		{"enter the demo", "/api/auth/demo/enter", ownerToken},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := testutil.DoRequestWithRawToken(t, router, http.MethodPost, tc.path, nil, tc.token)
			if rec.Code != http.StatusUnauthorized || liveErrCode(rec) != "session_ended" {
				t.Errorf("%s: %d %s, want 401 session_ended", tc.path, rec.Code, rec.Body.String())
			}
			if c := rec.Header().Get("Set-Cookie"); c != "" {
				t.Errorf("%s set a cookie: %s", tc.path, c)
			}
		})
	}
}

// A demo visit depends on the visitor's password, not the guide's: a change of
// the guide's password leaves visitors in, and a deactivated guide ends the
// visit.
func TestIntegrationADemoVisitFollowsTheVisitorNotTheGuide(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	home := testutil.SeedTenant(t, q, "VisitHome")
	visitor := testutil.SeedUserWithRole(t, q, home.ID, "visitor@visit.test", "pw", "owner")
	demo := testutil.SeedTenant(t, q, "VisitDemo")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID); err != nil {
		t.Fatal(err)
	}
	guide := testutil.SeedUserWithRole(t, q, demo.ID, "guide@visit.test", "pw", "owner")
	visit, err := auth.GenerateDemoToken(auth.Session{}, guide.ID, demo.ID, visitor.ID, home.ID, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	me := func() *httptest.ResponseRecorder {
		return testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, visit)
	}

	if _, err := pool.Exec(ctx, `UPDATE users SET password_changed_at = now() + interval '1 hour' WHERE id = $1`, guide.ID); err != nil {
		t.Fatal(err)
	}
	if rec := me(); rec.Code != http.StatusOK {
		t.Errorf("visit after the guide's password changed: %d %s, want 200", rec.Code, rec.Body.String())
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, guide.ID); err != nil {
		t.Fatal(err)
	}
	if rec := me(); rec.Code != http.StatusUnauthorized {
		t.Errorf("visit with a deactivated guide: %d %s, want 401", rec.Code, rec.Body.String())
	}
}

// Every route that makes a session from another one gives it the first one's
// sign-in time: entering and leaving the demo, operator entry and creating an
// org.
func TestIntegrationEveryRemadeSessionKeepsItsSignInTime(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	demoRouter := apptest.NewTestRouter(pool)
	adminRouter := newSignupRouter(pool, []string{"operator@remade.example.com"}, &fakeSender{})

	home := testutil.SeedTenant(t, q, "RemadeHome")
	owner := testutil.SeedUserWithRole(t, q, home.ID, "owner@remade.example.com", "pw", "owner")
	operator := testutil.SeedUserWithRole(t, q, home.ID, "operator@remade.example.com", "pw", "owner")
	customer := testutil.SeedTenant(t, q, "RemadeCustomer")
	testutil.SeedUserWithRole(t, q, customer.ID, "boss@remade-customer.example.com", "pw", "owner")
	demo := testutil.SeedTenant(t, q, "RemadeDemo")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID); err != nil {
		t.Fatal(err)
	}
	guide := testutil.SeedUserWithRole(t, q, demo.ID, "guide@remade.example.com", "pw", "owner")
	founder := testutil.SeedIdentity(t, q, "founder@remade-new.example.com")

	signedIn := time.Now().Add(-time.Minute)
	tenantToken := func(userID, tenantID int64) string {
		t.Helper()
		tok, err := auth.GenerateTokenSince(auth.Session{At: signedIn}, userID, tenantID, "owner", testutil.TestJWTSecret, time.Hour)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	demoToken := func(realTenantID int64) string {
		t.Helper()
		tok, err := auth.GenerateDemoToken(auth.Session{At: signedIn}, guide.ID, demo.ID, owner.ID, realTenantID, testutil.TestJWTSecret)
		if err != nil {
			t.Fatal(err)
		}
		return tok
	}
	founderToken, err := auth.GenerateIdentityTokenSince(auth.Session{At: signedIn}, founder.ID, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, path, token string
		router            chi.Router
		body              map[string]any
	}{
		{"enter the demo", "/api/auth/demo/enter", tenantToken(owner.ID, home.ID), demoRouter, nil},
		{"leave the demo to the org", "/api/auth/demo/leave", demoToken(home.ID), demoRouter, nil},
		{"leave the demo to the org picker", "/api/auth/demo/leave", demoToken(0), demoRouter, nil},
		{"operator entry", fmt.Sprintf("/api/platform/orgs/%d/login", customer.ID), tenantToken(operator.ID, home.ID), adminRouter, nil},
		{"create an org", "/api/auth/orgs", founderToken, adminRouter, map[string]any{"accept_store_terms": true}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			status, body := do(t, tc.router, http.MethodPost, tc.path, tc.token, tc.body)
			if data, ok := body["data"].(map[string]any); ok {
				body = data
			}
			made, _ := body["token"].(string)
			if status >= 300 || made == "" {
				t.Fatalf("%s: %d %v, want a new session", tc.path, status, body)
			}
			claims, err := auth.ValidateToken(made, testutil.TestJWTSecret)
			if err != nil {
				t.Fatal(err)
			}
			if got := claims.IssuedAt.Time.Unix(); got != signedIn.Unix() {
				t.Errorf("the new session's sign-in time = %d, want the first one's %d", got, signedIn.Unix())
			}
		})
	}
}

// A session made from another one is as old as the first sign-in: selecting an
// org again does not make it younger than a password change that follows the
// sign-in, so that change ends it too.
func TestIntegrationASessionMadeFromAnotherKeepsItsSignInTime(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "SignInTimeCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@signin-time.test", "pw", "owner")

	signedIn := time.Now().Add(-time.Minute)
	first, err := auth.GenerateTokenSince(auth.Session{At: signedIn}, owner.ID, tenant.ID, "owner", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRawToken(t, router, http.MethodPost, fmt.Sprintf("/api/auth/orgs/%d/select", tenant.ID), nil, first)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Token string `json:"token"`
	}
	testutil.DecodeJSON(t, rec, &body)
	claims, err := auth.ValidateToken(body.Token, testutil.TestJWTSecret)
	if err != nil {
		t.Fatal(err)
	}
	if got := claims.IssuedAt.Time.Unix(); got != signedIn.Unix() {
		t.Errorf("the new session's sign-in time = %d, want the first one's %d", got, signedIn.Unix())
	}
	if !claims.ExpiresAt.Time.After(time.Now().Add(time.Hour)) {
		t.Errorf("the new session expires at %v, want a fresh full lifetime", claims.ExpiresAt.Time)
	}

	// The password changes after the sign-in and before now.
	if _, err := pool.Exec(ctx, `UPDATE users SET password_changed_at = now() - interval '10 seconds' WHERE id = $1`, owner.ID); err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoRequestWithRawToken(t, router, http.MethodGet, "/api/auth/me", nil, body.Token)
	if rec.Code != http.StatusUnauthorized || liveErrCode(rec) != "session_ended" {
		t.Errorf("the re-made session after the password change: %d %s, want 401 session_ended", rec.Code, rec.Body.String())
	}
}
