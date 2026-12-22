package auth_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"
	"golang.org/x/oauth2"

	"openloc/internal/api"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// First-run setup with Google or Microsoft: the setup page saves the keys to
// the env file and the running server, the provider verifies the person, and
// the callback makes them the owner of the first organization.

const envBefore = "# database\nPOSTGRES_PASSWORD=keep-me\n"

func tempEnvFile(t *testing.T) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), ".env")
	if err := os.WriteFile(p, []byte(envBefore), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func readFile(t *testing.T, p string) string {
	t.Helper()
	b, err := os.ReadFile(p)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func newSetupRouter(pool *pgxpool.Pool, envFile, googleID string) chi.Router {
	return api.NewRouter(api.Deps{
		Queries:            db.New(pool),
		DB:                 pool,
		JWTSecret:          testutil.TestJWTSecret,
		BaseURL:            appBase,
		GoogleClientID:     googleID,
		GoogleClientSecret: "env-secret",
		SetupEnvFile:       envFile,
	})
}

// send issues an unauthenticated request with cookies and returns the recorder.
func send(t *testing.T, r chi.Router, method, path string, body any, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatal(err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	r.ServeHTTP(rec, req)
	return rec
}

func responseCookie(rec *httptest.ResponseRecorder, name string) *http.Cookie {
	for _, c := range rec.Result().Cookies() {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func decodeBody(t *testing.T, rec *httptest.ResponseRecorder) map[string]any {
	t.Helper()
	var m map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &m)
	return m
}

func setupProviders(t *testing.T, r chi.Router, cookies ...*http.Cookie) map[string]any {
	t.Helper()
	body := decodeBody(t, send(t, r, "GET", "/api/auth/config", nil, cookies...))
	sp, ok := body["setup_providers"].(map[string]any)
	if !ok {
		t.Fatalf("auth config has no setup_providers: %v", body)
	}
	return sp
}

var googleSetup = map[string]any{
	"accept_store_terms": true, "org_name": "Acme Translations", "provider": "google", "client_id": "wizard-id.apps.example.com", "client_secret": "wizard-secret",
}

func TestSetupProvider_SavesKeysAndSendsToTheProvider(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := tempEnvFile(t)
	router := newSetupRouter(pool, envFile, "")

	sp := setupProviders(t, router)
	google, _ := sp["google"].(map[string]any)
	if sp["save_problem"] != "" || google["preset"] != false || google["redirect_url"] != appBase+"/api/auth/google/callback" {
		t.Fatalf("setup providers before saving: %v", sp)
	}

	rec := send(t, router, "POST", "/api/auth/setup/provider", googleSetup)
	if rec.Code != http.StatusOK || decodeBody(t, rec)["redirect"] != "/api/auth/google" {
		t.Fatalf("expected 200 with the Google redirect, got %d %s", rec.Code, rec.Body)
	}
	setup := responseCookie(rec, "openloc_setup")
	if setup == nil {
		t.Fatal("expected the setup cookie")
	}

	want := envBefore + "\n# Saved by the setup page\nGOOGLE_CLIENT_ID=wizard-id.apps.example.com\nGOOGLE_CLIENT_SECRET=wizard-secret\n"
	if got := readFile(t, envFile); got != want {
		t.Fatalf("env file:\n%s\nwant:\n%s", got, want)
	}

	// The running server uses the new keys without a restart.
	login := send(t, router, "GET", "/api/auth/google", nil)
	if login.Code != http.StatusTemporaryRedirect || !strings.Contains(login.Header().Get("Location"), "client_id=wizard-id.apps.example.com") {
		t.Fatalf("Google sign-in should use the saved client ID, got %d %q", login.Code, login.Header().Get("Location"))
	}
	if body := decodeBody(t, send(t, router, "GET", "/api/auth/config", nil)); body["google_enabled"] != true {
		t.Fatalf("google_enabled must be true after saving, got %v", body)
	}

	// The setup page reads back what the visitor chose.
	pending, _ := setupProviders(t, router, setup)["pending"].(map[string]any)
	if pending["org_name"] != "Acme Translations" || pending["provider"] != "google" {
		t.Fatalf("expected the pending setup, got %v", pending)
	}
}

func TestSetupProvider_RefusedOnceAnOrgExists(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := tempEnvFile(t)
	if _, _, err := auth.CreateOrgWithOwner(context.Background(), pool, "First", "first@example.com", "first-password"); err != nil {
		t.Fatal(err)
	}
	rec := send(t, newSetupRouter(pool, envFile, ""), "POST", "/api/auth/setup/provider", googleSetup)
	if rec.Code != http.StatusConflict || errCode(decodeBody(t, rec)) != "setup_done" {
		t.Fatalf("expected 409 setup_done, got %d %s", rec.Code, rec.Body)
	}
	if got := readFile(t, envFile); got != envBefore {
		t.Fatalf("env file must not change, got:\n%s", got)
	}
}

func TestSetupProvider_WithoutAnEnvFileOffersPasswordOnly(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, "", "")
	if sp := setupProviders(t, router); sp["save_problem"] != "no_env_file" {
		t.Fatalf("expected save_problem no_env_file, got %v", sp)
	}
	rec := send(t, router, "POST", "/api/auth/setup/provider", googleSetup)
	if rec.Code != http.StatusConflict || errCode(decodeBody(t, rec)) != "no_env_file" {
		t.Fatalf("expected 409 no_env_file, got %d %s", rec.Code, rec.Body)
	}
}

func TestSetupProvider_KeysFromTheEnvironmentWin(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := tempEnvFile(t)
	router := newSetupRouter(pool, envFile, "env-id.apps.example.com")

	google, _ := setupProviders(t, router)["google"].(map[string]any)
	if google["preset"] != true {
		t.Fatalf("Google keys from the environment must show as preset, got %v", google)
	}
	rec := send(t, router, "POST", "/api/auth/setup/provider", googleSetup)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body)
	}
	if got := readFile(t, envFile); got != envBefore {
		t.Fatalf("env file must not change when the environment has the keys, got:\n%s", got)
	}
	login := send(t, router, "GET", "/api/auth/google", nil)
	if !strings.Contains(login.Header().Get("Location"), "client_id=env-id.apps.example.com") {
		t.Fatalf("the environment's client ID must stay, got %q", login.Header().Get("Location"))
	}
}

// setupOAuth drives the real setup endpoint and Google callback on one
// handler, against a stub token endpoint.
type setupOAuth struct {
	pool  *pgxpool.Pool
	h     *auth.Handler
	cfg   *oauth2.Config
	relay auth.OAuthRelay
}

func newSetupOAuth(t *testing.T, tokenStatus int) (setupOAuth, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	provider := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(tokenStatus)
		_, _ = w.Write([]byte(`{"access_token":"stub","token_type":"Bearer","expires_in":3600}`))
	}))
	h := auth.NewHandler(q, pool, testutil.TestJWTSecret, appBase, false, nil, nil)
	h.SetOAuthProviders(auth.NewOAuthProviders(appBase, "", "", "", ""))
	if err := h.SetSetupEnvFile(tempEnvFile(t)); err != nil {
		t.Fatal(err)
	}
	cfg := auth.GoogleOAuthConfig("client", "secret", appBase)
	cfg.Endpoint = oauth2.Endpoint{AuthURL: provider.URL + "/auth", TokenURL: provider.URL + "/token"}
	return setupOAuth{pool: pool, h: h, cfg: cfg, relay: auth.NewOAuthRelay(appBase, "", "")}, func() { provider.Close(); cleanup() }
}

// start submits the setup page's Google step and returns the setup cookie.
func (s setupOAuth) start(t *testing.T) *http.Cookie {
	t.Helper()
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(googleSetup)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", appBase+"/api/auth/setup/provider", &buf)
	req.Header.Set("Content-Type", "application/json")
	s.h.HandleSetupProvider(rec, req)
	c := responseCookie(rec, "openloc_setup")
	if rec.Code != http.StatusOK || c == nil {
		t.Fatalf("setup provider: %d %s", rec.Code, rec.Body)
	}
	return c
}

// callback returns from Google, which verified email, and returns the
// recorder.
func (s setupOAuth) callback(email string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	const state = "setup-state"
	r := httptest.NewRequest(http.MethodGet, appBase+"/api/auth/google/callback?"+url.Values{"code": {"c"}, "state": {state}}.Encode(), nil)
	r.AddCookie(&http.Cookie{Name: "__oauth_state", Value: state})
	for _, c := range cookies {
		r.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	s.h.ProviderCallbackForTest("google", s.cfg, s.relay, email)(rec, r)
	return rec
}

func TestSetupOAuth_ProviderVerifiedPersonOwnsTheFirstOrg(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusOK)
	defer cleanup()
	setup := s.start(t)

	rec := s.callback("Ada@Example.com", setup)
	if loc := rec.Header().Get("Location"); !strings.HasPrefix(loc, appBase+"/") || strings.Contains(loc, "/setup") || strings.Contains(loc, "/login") {
		t.Fatalf("expected to land in the app, got %q", loc)
	}
	if c := responseCookie(rec, "openloc_token"); c == nil || c.Value == "" {
		t.Fatalf("expected a session cookie, got %v", rec.Result().Cookies())
	}
	if c := responseCookie(rec, "openloc_setup"); c == nil || c.MaxAge >= 0 {
		t.Fatalf("the setup cookie must be cleared, got %v", c)
	}

	var orgName, role string
	var hasPassword bool
	if err := s.pool.QueryRow(context.Background(), `
		SELECT t.name, m.role, u.password_hash IS NOT NULL FROM tenants t
		JOIN memberships m ON m.tenant_id = t.id JOIN users u ON u.id = m.user_id
		WHERE t.kind <> 'demo' AND u.email = 'ada@example.com'`).Scan(&orgName, &role, &hasPassword); err != nil {
		t.Fatalf("load org: %v", err)
	}
	if orgName != "Acme Translations" || role != auth.RoleOwner || hasPassword {
		t.Fatalf("expected Acme owned by a password-less owner, got name=%q role=%q password=%v", orgName, role, hasPassword)
	}

	// A second return with the same cookie is a normal sign-in: no new org.
	s.callback("someone@example.com", setup)
	if n := testutil.CountRows(t, s.pool, customerOrgs); n != 1 {
		t.Fatalf("expected 1 organization, got %d", n)
	}
}

func TestSetupOAuth_AnExistingAccountBecomesTheOwner(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusOK)
	defer cleanup()
	if _, err := db.New(s.pool).CreateUser(context.Background(), db.CreateUserParams{Email: "ada@example.com", Name: "Ada"}); err != nil {
		t.Fatal(err)
	}
	s.callback("ada@example.com", s.start(t))
	if n := testutil.CountRows(t, s.pool, "SELECT count(*) FROM users WHERE email = 'ada@example.com'"); n != 1 {
		t.Fatalf("expected the existing account to be reused, got %d accounts", n)
	}
	if n := testutil.CountRows(t, s.pool, `SELECT count(*) FROM memberships m JOIN users u ON u.id = m.user_id WHERE u.email = 'ada@example.com' AND m.role = 'owner'`); n != 1 {
		t.Fatalf("expected the existing account to own the org, got %d", n)
	}
}

func TestSetupOAuth_ProviderFailureGoesBackToTheSetupPage(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusBadRequest)
	defer cleanup()
	rec := s.callback("ada@example.com", s.start(t))
	if loc := rec.Header().Get("Location"); loc != appBase+"/setup?error=oauth_failed" {
		t.Fatalf("expected the setup page with the error, got %q", loc)
	}
	if n := testutil.CountRows(t, s.pool, customerOrgs); n != 0 {
		t.Fatalf("expected no organization, got %d", n)
	}
}

func TestSetupOAuth_ForgedCookieIsIgnored(t *testing.T) {
	s, cleanup := newSetupOAuth(t, http.StatusOK)
	defer cleanup()
	forged := s.start(t)
	signed := forged.Value[:strings.LastIndex(forged.Value, ".")]
	forged.Value = signed + ".not-the-signature"
	rec := s.callback("mallory@example.com", forged)
	if n := testutil.CountRows(t, s.pool, customerOrgs); n != 0 {
		t.Fatalf("a forged setup cookie must create no organization, got %d", n)
	}
	if loc := rec.Header().Get("Location"); strings.Contains(loc, "/setup") {
		t.Fatalf("a forged cookie must not count as a setup, got %q", loc)
	}
}
