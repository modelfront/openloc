package auth_test

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"openloc/internal/api"
	"openloc/internal/auth"
	"openloc/internal/config"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestHandleDevLogin_Enabled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "DevLoginCo")
	testutil.SeedUser(t, q, tenant.ID, seedid.OwnerEmail, "pass")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/dev-login", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}

	var resp struct {
		Token string         `json:"token"`
		User  map[string]any `json:"user"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.Token == "" {
		t.Error("expected non-empty token")
	}
	if resp.User["email"] != seedid.OwnerEmail {
		t.Errorf("expected %s, got %v", seedid.OwnerEmail, resp.User["email"])
	}

	// Verify cookie was set
	cookies := rec.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == "openloc_token" && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected openloc_token cookie to be set")
	}
}

// The login page's Vendor login button: identity "vendor" signs in as the seed
// vendor org's admin, straight into the vendor org.
func TestHandleDevLogin_VendorIdentity(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	client := testutil.SeedTenant(t, q, "DevLoginClient")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, seedid.VendorOrgName)
	testutil.SeedUserWithRole(t, q, vendor.ID, seedid.VendorAdminEmail, "pass", "admin")

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/dev-login", strings.NewReader(`{"identity":"vendor"}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var resp struct {
		NeedsOrgSelection bool `json:"needs_org_selection"`
		User              struct {
			Email    string `json:"email"`
			TenantID int64  `json:"tenant_id"`
			Role     string `json:"role"`
		} `json:"user"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if resp.User.Email != seedid.VendorAdminEmail {
		t.Errorf("signed in as %q, want the seed vendor admin %q", resp.User.Email, seedid.VendorAdminEmail)
	}
	if resp.NeedsOrgSelection || resp.User.TenantID != vendor.ID || resp.User.Role != "admin" {
		t.Errorf("landed in tenant %d as %q (picker %v), want the vendor org %d as admin",
			resp.User.TenantID, resp.User.Role, resp.NeedsOrgSelection, vendor.ID)
	}
}

func TestHandleDevLogin_UnknownIdentity(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)
	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/dev-login", strings.NewReader(`{"identity":"nobody"}`))
	router.ServeHTTP(rec, req)
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("expected 400 for an unknown identity, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestHandleDevLogin_Disabled(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := api.NewRouter(api.Deps{
		Queries: db.New(pool),
		// DB needed since Pass 1 wired the userpair handler in api.go,
		// which does deps.DB.(*pgxpool.Pool); without this the router
		// constructor panics regardless of which route the test hits.
		DB:           pool,
		JWTSecret:    testutil.TestJWTSecret,
		DevAutoLogin: false,
		BaseURL:      "http://localhost:5173",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("POST", "/api/auth/dev-login", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when dev-login disabled, got %d", rec.Code)
	}
}

func TestHandleAuthConfig(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouter(pool)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/config", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var resp struct {
		GoogleEnabled    bool `json:"google_enabled"`
		MicrosoftEnabled bool `json:"microsoft_enabled"`
		DevLoginEnabled  bool `json:"dev_login_enabled"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if resp.GoogleEnabled {
		t.Error("expected google_enabled=false (no client ID set)")
	}
	if resp.MicrosoftEnabled {
		t.Error("expected microsoft_enabled=false (no client ID set)")
	}
	if !resp.DevLoginEnabled {
		t.Error("expected dev_login_enabled=true (test router has it enabled)")
	}
}

func TestHandleAuthConfig_Hosting(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	for _, c := range []struct {
		region    string
		instances []config.HostingInstance
		want      string // of hosting_instances
	}{
		{"", nil, `[]`},
		{"eu", []config.HostingInstance{{Region: "us", URL: "https://app.example.com"}, {Region: "apac", URL: "https://apac.example.com"}},
			`[{"region":"us","url":"https://app.example.com"},{"region":"apac","url":"https://apac.example.com"}]`},
	} {
		t.Run("region="+c.region, func(t *testing.T) {
			router := api.NewRouter(api.Deps{
				Queries:          db.New(pool),
				DB:               pool,
				JWTSecret:        testutil.TestJWTSecret,
				BaseURL:          "http://localhost:5173",
				HostingRegion:    c.region,
				HostingInstances: c.instances,
			})
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/auth/config", nil))
			if rec.Code != http.StatusOK {
				t.Fatalf("expected 200, got %d: %s", rec.Code, rec.Body.String())
			}
			var resp struct {
				HostingRegion    *string         `json:"hosting_region"`
				HostingInstances json.RawMessage `json:"hosting_instances"`
			}
			if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
				t.Fatalf("decode: %v", err)
			}
			if resp.HostingRegion == nil || *resp.HostingRegion != c.region {
				t.Errorf("hosting_region = %v, want %q", resp.HostingRegion, c.region)
			}
			if got := string(resp.HostingInstances); got != c.want {
				t.Errorf("hosting_instances = %s, want %s", got, c.want)
			}
		})
	}
}

func TestHandleAuthConfig_WithGoogle(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := api.NewRouter(api.Deps{
		Queries: db.New(pool),
		// DB required since Pass 1 wired userpair.NewHandler in api.go.
		DB:                 pool,
		JWTSecret:          testutil.TestJWTSecret,
		GoogleClientID:     "test-client-id",
		GoogleClientSecret: "test-client-secret",
		BaseURL:            "http://localhost:5173",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/config", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200, got %d", rec.Code)
	}

	var resp struct {
		GoogleEnabled   bool `json:"google_enabled"`
		DevLoginEnabled bool `json:"dev_login_enabled"`
	}
	if err := json.NewDecoder(rec.Body).Decode(&resp); err != nil {
		t.Fatalf("decode: %v", err)
	}

	if !resp.GoogleEnabled {
		t.Error("expected google_enabled=true when client ID is set")
	}
	if resp.DevLoginEnabled {
		t.Error("expected dev_login_enabled=false by default")
	}
}

func TestGoogleOAuthConfig(t *testing.T) {
	// No client ID → nil
	cfg := auth.GoogleOAuthConfig("", "secret", "http://localhost")
	if cfg != nil {
		t.Error("expected nil config when client ID is empty")
	}

	// With client ID → non-nil
	cfg = auth.GoogleOAuthConfig("client-id", "secret", "http://localhost:5173")
	if cfg == nil {
		t.Fatal("expected non-nil config")
	}
	if cfg.ClientID != "client-id" {
		t.Errorf("expected client-id, got %s", cfg.ClientID)
	}
	if cfg.RedirectURL != "http://localhost:5173/api/auth/google/callback" {
		t.Errorf("unexpected redirect URL: %s", cfg.RedirectURL)
	}
}

func TestHandleGoogleLogin_NotConfigured(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	// No Google credentials → GoogleOAuthConfig returns nil
	router := apptest.NewTestRouter(pool)

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/google", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusNotFound {
		t.Fatalf("expected 404 when Google OAuth not configured, got %d", rec.Code)
	}
}

func TestHandleGoogleLogin_Redirect(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := api.NewRouter(api.Deps{
		Queries: db.New(pool),
		// DB required since Pass 1 wired userpair.NewHandler in api.go.
		DB:                 pool,
		JWTSecret:          testutil.TestJWTSecret,
		GoogleClientID:     "test-client-id",
		GoogleClientSecret: "test-client-secret",
		BaseURL:            "http://localhost:5173",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/google", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307 redirect, got %d", rec.Code)
	}

	loc := rec.Header().Get("Location")
	if loc == "" {
		t.Fatal("expected Location header")
	}
	// Should redirect to Google
	if !strings.Contains(loc, "accounts.google.com") {
		t.Errorf("expected redirect to Google, got: %s", loc)
	}

	// Should set state cookie
	cookies := rec.Result().Cookies()
	found := false
	for _, c := range cookies {
		if c.Name == "__oauth_state" && c.Value != "" {
			found = true
		}
	}
	if !found {
		t.Error("expected __oauth_state cookie to be set")
	}
}

func TestHandleGoogleLogin_WithInviteToken(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := api.NewRouter(api.Deps{
		Queries: db.New(pool),
		// DB required since Pass 1 wired userpair.NewHandler in api.go.
		DB:                 pool,
		JWTSecret:          testutil.TestJWTSecret,
		GoogleClientID:     "test-client-id",
		GoogleClientSecret: "test-client-secret",
		BaseURL:            "http://localhost:5173",
	})

	rec := httptest.NewRecorder()
	req := httptest.NewRequest("GET", "/api/auth/google?invite=abc123", nil)
	router.ServeHTTP(rec, req)

	if rec.Code != http.StatusTemporaryRedirect {
		t.Fatalf("expected 307, got %d", rec.Code)
	}

	// State cookie should contain the invite token suffix
	cookies := rec.Result().Cookies()
	for _, c := range cookies {
		if c.Name == "__oauth_state" {
			if !strings.Contains(c.Value, ":abc123") {
				t.Errorf("expected state to contain :abc123, got: %s", c.Value)
			}
		}
	}
}
