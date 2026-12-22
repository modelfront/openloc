package appstore_test

import (
	"encoding/json"
	"net/http"
	"net/url"
	"testing"

	"openloc/internal/appstore"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// The Store connects only the login that pressed Connect: the link carries
// the caller's email, not the owner's, and a callback that comes back to
// another login connects nothing.
func TestIntegrationAppStore_ConnectIsTheCallersLogin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	other := testutil.SeedUserWithRole(t, q, tenant.ID, "ops1@openloc.example", "pw", "admin")
	caller := testutil.SeedUserWithRole(t, q, tenant.ID, "ops2@openloc.example", "pw", "admin")
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL},
		[]string{other.Email, caller.Email})

	rec := request(t, router, "POST", "/api/platform/app-store/connect", caller.ID, tenant.ID, "admin")
	var start struct {
		Data struct {
			RedirectURL string `json:"redirect_url"`
		} `json:"data"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &start) != nil {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	u, _ := url.Parse(start.Data.RedirectURL)
	if got := u.Query().Get(storeapi.QueryEmail); got != caller.Email {
		t.Fatalf("email = %q, want the caller's login %q", got, caller.Email)
	}
	store.challenge = u.Query().Get("code_challenge")
	var pending *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "appstore_pending" {
			pending = c
		}
	}
	if pending == nil {
		t.Fatal("no pending cookie")
	}
	back := url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {u.Query().Get("state")}}

	// The browser comes back signed in as the other platform admin.
	rec = request(t, router, "GET", appstore.CallbackPath+"?"+back.Encode(), other.ID, tenant.ID, "admin", pending)
	if loc := rec.Header().Get("Location"); rec.Code != http.StatusSeeOther || loc != "/integrations-store?result=expired" {
		t.Fatalf("callback as another login: %d %s", rec.Code, loc)
	}
	if len(store.exchanged) != 0 {
		t.Fatalf("exchanged %d times for another login", len(store.exchanged))
	}
	var status struct {
		Data struct {
			Connected bool `json:"connected"`
		} `json:"data"`
	}
	rec = request(t, router, "GET", "/api/platform/app-store", caller.ID, tenant.ID, "admin")
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &status) != nil || status.Data.Connected {
		t.Fatalf("status after a callback as another login: %d %s", rec.Code, rec.Body)
	}

	// The login that pressed Connect is connected, and named.
	rec = request(t, router, "GET", appstore.CallbackPath+"?"+back.Encode(), caller.ID, tenant.ID, "admin", pending)
	if loc := rec.Header().Get("Location"); loc != "/integrations-store?result=connected" {
		t.Fatalf("callback as the same login: %d %s", rec.Code, loc)
	}
	var named struct {
		Data struct {
			Connected  bool   `json:"connected"`
			AdminEmail string `json:"admin_email"`
		} `json:"data"`
	}
	rec = request(t, router, "GET", "/api/platform/app-store", caller.ID, tenant.ID, "admin")
	if json.Unmarshal(rec.Body.Bytes(), &named) != nil || !named.Data.Connected || named.Data.AdminEmail != caller.Email {
		t.Fatalf("status: %s", rec.Body)
	}
}
