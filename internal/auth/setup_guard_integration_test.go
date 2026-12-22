package auth_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// What keeps first-run setup closed: after the first organization (also once
// it is deleted), to other sites, and to an expired cookie.

var passwordSetup = map[string]any{
	"accept_store_terms": true, "org_name": "Acme Translations", "name": "Ada Owner", "email": "ada@example.com", "password": "first-run-pass",
}

func TestSetup_StaysClosedAfterTheFirstOrgIsDeleted(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (name, slug, kind, status) VALUES ('First', 'first-org', 'customer', 'approved')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `DELETE FROM tenants WHERE slug = 'first-org'`); err != nil {
		t.Fatal(err)
	}
	if setupNeeded(t, pool) {
		t.Fatal("deleting the first organization must not open setup again")
	}
	rec := send(t, newSetupRouter(pool, tempEnvFile(t), ""), "POST", "/api/auth/setup", passwordSetup)
	if rec.Code != http.StatusConflict || errCode(decodeBody(t, rec)) != "setup_done" {
		t.Fatalf("expected 409 setup_done, got %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, customerOrgs); n != 0 {
		t.Fatalf("expected no organization, got %d", n)
	}
}

func TestSetup_RefusesRequestsFromOtherSites(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := tempEnvFile(t)
	router := newSetupRouter(pool, envFile, "")
	cases := []struct {
		name, path, contentType, site, body string
	}{
		{"password, another site", "/api/auth/setup", "application/json", "cross-site", `{"accept_store_terms":true,"org_name":"Evil","name":"M","email":"m@example.com","password":"evil-pass-1"}`},
		{"password, plain text form", "/api/auth/setup", "text/plain", "", `{"accept_store_terms":true,"org_name":"Evil","name":"M","email":"m@example.com","password":"evil-pass-1"}`},
		{"provider, another site", "/api/auth/setup/provider", "application/json", "same-site", `{"accept_store_terms":true,"org_name":"Evil","provider":"google","client_id":"evil-id","client_secret":"evil"}`},
		{"provider, plain text form", "/api/auth/setup/provider", "text/plain", "", `{"accept_store_terms":true,"org_name":"Evil","provider":"google","client_id":"evil-id","client_secret":"evil"}`},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, c.path, strings.NewReader(c.body))
			req.Header.Set("Content-Type", c.contentType)
			if c.site != "" {
				req.Header.Set("Sec-Fetch-Site", c.site)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != http.StatusForbidden || errCode(decodeBody(t, rec)) != "cross_site" {
				t.Fatalf("expected 403 cross_site, got %d %s", rec.Code, rec.Body)
			}
		})
	}
	if n := testutil.CountRows(t, pool, customerOrgs); n != 0 {
		t.Fatalf("expected no organization, got %d", n)
	}
	if got := readFile(t, envFile); got != envBefore {
		t.Fatalf("env file must not change, got:\n%s", got)
	}

	req := httptest.NewRequest(http.MethodPost, "/api/auth/setup", strings.NewReader(`{"accept_store_terms":true,"org_name":"Acme","name":"Ada","email":"ada@example.com","password":"first-run-pass"}`))
	req.Header.Set("Content-Type", "application/json; charset=utf-8")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("the setup page itself must pass, got %d %s", rec.Code, rec.Body)
	}
}

func TestSetup_ConfigHidesSetupDetailsOnceSetUp(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, savedEnvFile(t), "")
	if rec := send(t, router, "POST", "/api/auth/setup", passwordSetup); rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	body := decodeBody(t, send(t, router, "GET", "/api/auth/config", nil))
	if _, shown := body["setup_providers"]; shown || body["setup_needed"] != false {
		t.Fatalf("the public config must drop the setup details once set up, got %v", body)
	}
}

func TestSetup_PasswordSetupClearsTheSetupCookie(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, tempEnvFile(t), "")
	setup := responseCookie(send(t, router, "POST", "/api/auth/setup/provider", googleSetup), "openloc_setup")
	if setup == nil {
		t.Fatal("expected the setup cookie")
	}
	rec := send(t, router, "POST", "/api/auth/setup", passwordSetup, setup)
	if rec.Code != http.StatusOK {
		t.Fatalf("setup: %d %s", rec.Code, rec.Body)
	}
	if c := responseCookie(rec, "openloc_setup"); c == nil || c.MaxAge >= 0 {
		t.Fatalf("password setup must clear the setup cookie, got %v", c)
	}
}

func TestSetupOAuth_FailedSignInAfterSetupGoesToTheSignInPage(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusBadRequest)
	defer cleanup()
	setup := s.start(t)
	if _, _, err := auth.CreateOrgWithOwner(context.Background(), s.pool, "First", "first@example.com", "first-password"); err != nil {
		t.Fatal(err)
	}
	if loc := s.callback("ada@example.com", setup).Header().Get("Location"); loc != appBase+"/login?error=oauth_failed" {
		t.Fatalf("once set up, a failed sign-in must go to the sign-in page, got %q", loc)
	}
}

func TestSetupOAuth_ExpiredCookieIsIgnored(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusOK)
	defer cleanup()
	s.start(t)
	expired := s.h.SetupCookieForTest("Acme Translations", "google", time.Now().Add(-time.Minute))
	rec := s.callback("mallory@example.com", expired)
	if n := testutil.CountRows(t, s.pool, customerOrgs); n != 0 {
		t.Fatalf("an expired setup cookie must create no organization, got %d", n)
	}
	if loc := rec.Header().Get("Location"); strings.Contains(loc, "/setup") {
		t.Fatalf("an expired cookie must not count as a setup, got %q", loc)
	}
	// The same cookie, still valid, does create it: the expiry is what refused.
	s.callback("ada@example.com", s.h.SetupCookieForTest("Acme Translations", "google", time.Now().Add(time.Minute)))
	if n := testutil.CountRows(t, s.pool, customerOrgs); n != 1 {
		t.Fatalf("a valid setup cookie must create the organization, got %d", n)
	}
}

func TestSetupProvider_ANewClientIDNeedsItsSecret(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := savedEnvFile(t)
	router := newSetupRouter(pool, envFile, "")
	rec := send(t, router, "POST", "/api/auth/setup/provider", map[string]any{
		"accept_store_terms": true, "org_name": "Acme Translations", "provider": "google", "client_id": "other-id.apps.example.com", "client_secret": "",
	})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("a new client ID with the old secret must be refused, got %d %s", rec.Code, rec.Body)
	}
	if got := readFile(t, envFile); got != envWithSavedGoogle {
		t.Fatalf("env file must not change, got:\n%s", got)
	}
}

func TestSetupProvider_EnvironmentKeysWinOverSavedOnes(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, savedEnvFile(t), "env-id.apps.example.com")
	google, _ := setupProviders(t, router)["google"].(map[string]any)
	if google["preset"] != true || google["client_id"] != "env-id.apps.example.com" {
		t.Fatalf("the environment's keys must win over the saved ones, got %v", google)
	}
	if loc := send(t, router, "GET", "/api/auth/google", nil).Header().Get("Location"); !strings.Contains(loc, "client_id=env-id.apps.example.com") {
		t.Fatalf("Google sign-in must use the environment's client ID, got %q", loc)
	}
}

// On Linux the app usually may not read deploy/.env (mode 600, owned by the
// host user): the server still starts, and the setup page says why it cannot
// save keys.
func TestSetupProvider_AnUnreadableEnvFileStillStarts(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads any file, so the file cannot be made unreadable")
	}
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := savedEnvFile(t)
	if err := os.Chmod(envFile, 0); err != nil {
		t.Fatal(err)
	}
	h := auth.NewHandler(q, pool, testutil.TestJWTSecret, appBase, false, nil, nil)
	h.SetOAuthProviders(auth.NewOAuthProviders(appBase, "", "", "", ""))
	if err := h.SetSetupEnvFile(envFile); err != nil {
		t.Fatalf("an unreadable env file must not stop the server: %v", err)
	}
	if sp := setupProviders(t, newSetupRouter(pool, envFile, "")); sp["save_problem"] != "not_writable" {
		t.Fatalf("expected save_problem not_writable, got %v", sp)
	}
}
