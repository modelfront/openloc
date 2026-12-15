package extension_test

import (
	"context"
	"net/http"
	"testing"

	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// A built-in vendor's key and endpoint fields come from its pre-installed
// integration's manifest, and a vendor whose integration is not installed
// has none.
func TestIntegrationVendorSettingsFromManifest(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	manifest := `{"id":"deepl","name":"DeepL","version":"1.0.0","api_version":1,"capabilities":["mt_engine"],` +
		`"settings":[{"key":"token","label":"Auth key","secret":true},{"key":"base_url","label":"Server"}],"entry":"extension.wasm"}`
	if _, err := pool.Exec(context.Background(), `INSERT INTO server_extensions
		(ext_id, name, version, api_version, capabilities, manifest, sha256, zip_sha256, storage_key, developer_key, developer_name)
		VALUES ('deepl', 'DeepL', '1.0.0', 1, '{mt_engine}', $1, 'x', 'x', 'k', 'd', 'Dev')`, manifest); err != nil {
		t.Fatal(err)
	}
	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "SettingsCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@settings.test", "pass", "owner")

	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out struct {
		Data []struct {
			Provider string           `json:"provider"`
			Settings []extsdk.Setting `json:"settings"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	got := map[string][]extsdk.Setting{}
	for _, v := range out.Data {
		got[v.Provider] = v.Settings
	}
	if s := got["deepl"]; len(s) != 2 || s[0].Label != "Auth key" || !s[0].Secret || s[1].Key != "base_url" || s[1].Label != "Server" {
		t.Fatalf("deepl settings = %+v, want the manifest's", s)
	}
	if s, ok := got["google"]; !ok || s == nil || len(s) != 0 {
		t.Fatalf("google settings = %#v, want present and empty: its integration is not installed", s)
	}
}
