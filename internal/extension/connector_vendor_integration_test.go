package extension_test

import (
	"net/http"
	"strings"
	"testing"

	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// A content connector is not an AI vendor: it is missing from the AI vendor
// list and no AI key can be saved for it, while a QE extension of the same
// org stays a vendor (the positive control).
func TestIntegrationConnectorIsNotAIVendor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "ConnCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@conn.test", "pass", "owner")

	apptest.SeedExtension(t, q, tenant.ID, "acme-qe", extsdk.CapabilityQE)
	apptest.SeedExtension(t, q, tenant.ID, "acme-cms", extsdk.CapabilityCMS)

	vendors := listVendors(t, router, owner.ID, tenant.ID)
	if _, ok := vendors["ext:acme-qe"]; !ok {
		t.Fatal("the QE extension is missing from the AI vendors")
	}
	if _, ok := vendors["ext:acme-cms"]; ok {
		t.Fatal("the content connector is listed as an AI vendor")
	}

	// Each request names a real endpoint of its own provider, so the only
	// thing that can refuse the connector's key is the provider check; the
	// QE extension's request is the control that gets past it.
	keyFor := func(extID string) string {
		conn := testutil.SeedAIVendorTokenBase(t, q, tenant.ID, "ext:"+extID, "Seeded "+extID, "enc", "https://api.example.com").ConnectionID
		rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/ai/vendors/ext:"+extID+"/tokens",
			map[string]any{"name": "Second", "api_key": "k", "connection_id": conn}, owner.ID, tenant.ID, "owner")
		return rec.Body.String()
	}
	if body := keyFor("acme-cms"); !strings.Contains(body, "unknown provider") {
		t.Errorf("a key for the connector was not refused as an unknown provider: %s", body)
	}
	if body := keyFor("acme-qe"); strings.Contains(body, "unknown provider") {
		t.Errorf("the QE extension's key was refused as an unknown provider: %s", body)
	}
}
