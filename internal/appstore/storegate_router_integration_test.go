package appstore_test

import (
	"context"
	"crypto/ed25519"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// The router runs integrations from the Store through the Store gate: while
// access holds a key for one is checked and saved; once it is revoked the
// key check is refused with the Store's message, for the whole form, and
// the lists say the integration stopped.
func TestIntegrationStoreGate_RouterWiresTheGate(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	blobs := file.NewMemoryStore()
	newRouter := func() http.Handler {
		return apptest.NewTestRouterWithAppStoreExtensions(t, pool, blobs,
			appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL},
			map[string]ed25519.PublicKey{"store1": seedKey(2).Public().(ed25519.PublicKey)})
	}
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	var connID int64
	saveKey := func(router http.Handler, name string) (int, string) {
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/tokens",
			map[string]any{"name": name, "api_key": "tok-" + name, "connection_id": connID}, owner.ID, tenant.ID, "owner")
		return rec.Code, rec.Body.String()
	}

	router := newRouter()
	zip := exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1")
	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockqe.zip", string(zip), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	cmsWasm, cmsManifest := exttest.ConnectorParts(t)
	zip = exttest.SignedZipOf(t, cmsManifest, cmsWasm, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1")
	rec = testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockcms.zip", string(zip), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/connections",
		map[string]any{"name": "Vendor"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var conn struct {
		Data struct{ ID int64 } `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &conn)
	connID = conn.Data.ID
	if code, body := saveKey(router, "active"); code != http.StatusCreated {
		t.Fatalf("key save while Store access holds: %d %s", code, body)
	}
	stopped := func(router http.Handler) (extensions, vendors, connectors string) {
		var ext, cms struct {
			Data []struct{ ID, Stopped string } `json:"data"`
		}
		rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/extensions", nil, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		testutil.DecodeJSON(t, rec, &ext)
		rec = testutil.DoRequestWithRole(t, router, "GET", "/api/integrations/connectors", nil, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		testutil.DecodeJSON(t, rec, &cms)
		var ven struct {
			Data []struct {
				Provider  string
				Extension *struct{ Stopped string } `json:"extension"`
			} `json:"data"`
		}
		rec = testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, owner.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		testutil.DecodeJSON(t, rec, &ven)
		extensions, vendors, connectors = "missing", "missing", "missing"
		for _, c := range cms.Data {
			if c.ID == "mockcms" {
				connectors = c.Stopped
			}
		}
		for _, e := range ext.Data {
			if e.ID == "mockqe" {
				extensions = e.Stopped
			}
		}
		for _, v := range ven.Data {
			if v.Provider == "ext:mockqe" && v.Extension != nil {
				vendors = v.Extension.Stopped
			}
		}
		return extensions, vendors, connectors
	}
	if e, v, c := stopped(router); e != "" || v != "" || c != "" {
		t.Fatalf("stopped while Store access holds: extensions %q, vendors %q, connectors %q; want all empty", e, v, c)
	}

	if err := q.RecordAppStoreAccess(context.Background(), db.RecordAppStoreAccessParams{InstanceID: "iid-1", State: storeapi.StateRevoked}); err != nil {
		t.Fatal(err)
	}
	// A new router reads the state afresh, past the old one's cache.
	revoked := newRouter()
	code, body := saveKey(revoked, "revoked")
	if code != http.StatusBadRequest || !strings.Contains(body, "this server's Store access has stopped") {
		t.Fatalf("key save after the revocation: %d %s, want the Store's refusal", code, body)
	}
	if !strings.Contains(body, `"field":""`) {
		t.Errorf("key save after the revocation: %s, want the refusal on no field (the key is not at fault)", body)
	}
	e, v, c := stopped(revoked)
	for name, got := range map[string]string{"extensions": e, "vendors": v, "connectors": c} {
		if !strings.Contains(got, "this server's Store access has stopped") {
			t.Errorf("%s list after the revocation: stopped = %q, want the Store's message", name, got)
		}
	}
}
