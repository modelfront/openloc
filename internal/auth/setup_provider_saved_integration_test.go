package auth_test

import (
	"net/http"
	"os"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// Keys the setup page saved earlier survive in the env file: the next setup
// page fills in the client ID and keeps the secret without ever sending it.

const envWithSavedGoogle = envBefore + "GOOGLE_CLIENT_ID=saved-id.apps.example.com\nGOOGLE_CLIENT_SECRET=saved-secret\n"

func savedEnvFile(t *testing.T) string {
	t.Helper()
	p := tempEnvFile(t)
	if err := os.WriteFile(p, []byte(envWithSavedGoogle), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

func TestSetupProvider_SavedKeysAreFilledIn(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSetupRouter(pool, savedEnvFile(t), "")

	rec := send(t, router, "GET", "/api/auth/config", nil)
	if strings.Contains(rec.Body.String(), "saved-secret") {
		t.Fatalf("the saved secret must never leave the server: %s", rec.Body)
	}
	google, _ := setupProviders(t, router)["google"].(map[string]any)
	if google["client_id"] != "saved-id.apps.example.com" || google["secret_saved"] != true || google["preset"] != false {
		t.Fatalf("expected the saved Google client ID and a saved secret, got %v", google)
	}
	microsoft, _ := setupProviders(t, router)["microsoft"].(map[string]any)
	if microsoft["client_id"] != "" || microsoft["secret_saved"] != false {
		t.Fatalf("Microsoft has nothing saved, got %v", microsoft)
	}
	login := send(t, router, "GET", "/api/auth/google", nil)
	if !strings.Contains(login.Header().Get("Location"), "client_id=saved-id.apps.example.com") {
		t.Fatalf("Google sign-in should use the saved keys, got %q", login.Header().Get("Location"))
	}
}

func TestSetupProvider_AnEmptySecretKeepsTheSavedOne(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	t.Run("same client ID: nothing is written", func(t *testing.T) {
		envFile := savedEnvFile(t)
		router := newSetupRouter(pool, envFile, "")
		rec := send(t, router, "POST", "/api/auth/setup/provider", map[string]any{
			"accept_store_terms": true, "org_name": "Acme", "provider": "google", "client_id": "saved-id.apps.example.com", "client_secret": "",
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("expected 200, got %d %s", rec.Code, rec.Body)
		}
		if got := readFile(t, envFile); got != envWithSavedGoogle {
			t.Fatalf("env file must not change, got:\n%s", got)
		}
	})

	t.Run("nothing saved: the secret is required", func(t *testing.T) {
		router := newSetupRouter(pool, tempEnvFile(t), "")
		rec := send(t, router, "POST", "/api/auth/setup/provider", map[string]any{
			"accept_store_terms": true, "org_name": "Acme", "provider": "google", "client_id": "id.apps.example.com", "client_secret": "",
		})
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("expected 400, got %d %s", rec.Code, rec.Body)
		}
	})
}

// A file the server cannot write still lets the visitor go on with the keys
// it saved earlier, since nothing needs writing.
func TestSetupProvider_SavedKeysWorkWithAReadOnlyFile(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	envFile := savedEnvFile(t)
	if err := os.Chmod(envFile, 0o400); err != nil {
		t.Fatal(err)
	}
	router := newSetupRouter(pool, envFile, "")
	google, _ := setupProviders(t, router)["google"].(map[string]any)
	if google["client_id"] != "saved-id.apps.example.com" {
		t.Fatalf("a read-only file is still read, got %v", google)
	}
	rec := send(t, router, "POST", "/api/auth/setup/provider", map[string]any{
		"accept_store_terms": true, "org_name": "Acme", "provider": "google", "client_id": "saved-id.apps.example.com", "client_secret": "",
	})
	if rec.Code != http.StatusOK {
		t.Fatalf("expected 200 with the saved keys, got %d %s", rec.Code, rec.Body)
	}
	rec = send(t, router, "POST", "/api/auth/setup/provider", map[string]any{
		"accept_store_terms": true, "org_name": "Acme", "provider": "google", "client_id": "other-id.apps.example.com", "client_secret": "x",
	})
	if rec.Code != http.StatusConflict || errCode(decodeBody(t, rec)) != "not_writable" {
		t.Fatalf("changing the keys needs a writable file, expected 409 not_writable, got %d %s", rec.Code, rec.Body)
	}
}
