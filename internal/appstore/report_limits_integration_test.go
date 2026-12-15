package appstore_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// Over 1000 installed extensions: the report sends the first 1000.
func TestIntegrationAppStoreReport_CutsExtensions(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	acme := testutil.SeedTenant(t, q, "Acme")
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
		SELECT $1, 'e' || lpad(i::text, 4, '0'), 'Ext', '1.0.0', 1, '{qe}', '{}', 'k' || i, 'x', 'sideloaded'
		FROM generate_series(1, 1001) i`, acme.ID); err != nil {
		t.Fatal(err)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	r, err := svc.Report(testutil.Ctx(), "Acme", "test@test.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if n := len(r.Extensions); n != 1000 || r.Extensions[0].ID != "e0001" || r.Extensions[999].ID != "e1000" {
		t.Fatalf("extensions = %d (%v ... %v), want e0001 to e1000", n, r.Extensions[0], r.Extensions[n-1])
	}
}

// With no platform admins every owner is an instance admin, yet the preview
// shows an owner only their own organization and its installed extensions;
// the counts and totals stay the server's. A platform admin sees every
// organization and extension.
func TestIntegrationAppStoreReport_PreviewShowsAnOwnerOnlyTheirOrganization(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	alpha := testutil.SeedTenant(t, q, "Alpha")
	alphaOwner := testutil.SeedUserWithRole(t, q, alpha.ID, "owner@alpha.example", "pw", "owner")
	apptest.SeedExtension(t, q, alpha.ID, "alphaqe")
	bravo := testutil.SeedTenant(t, q, "Bravo Secret")
	testutil.SeedUserWithRole(t, q, bravo.ID, "owner@bravo.example", "pw", "owner")
	testutil.SeedUserWithRole(t, q, bravo.ID, "pm@bravo.example", "pw", "project_manager")
	apptest.SeedExtension(t, q, bravo.ID, "bravoqe")
	cfg := appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}

	noOps, _ := apptest.NewTestRouterWithAppStore(t, pool, cfg, nil)
	rec := request(t, noOps, "GET", "/api/platform/app-store/report", alphaOwner.ID, alpha.ID, "owner")
	var out struct{ Data storeapi.Report }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("preview: %d %s", rec.Code, rec.Body)
	}
	if strings.Contains(strings.ToLower(rec.Body.String()), "bravo") {
		t.Fatalf("an owner reads another organization: %s", rec.Body)
	}
	r := out.Data
	if r.Company != "Alpha" {
		t.Fatalf("company = %q, want the caller's organization Alpha", r.Company)
	}
	if len(r.Organizations) != 1 || r.Organizations[0].Name != "Alpha" || r.OrganizationCount != 2 || r.Total.Users != 3 {
		t.Fatalf("owner's preview: organizations %+v, count %d, users %d; want only Alpha, count 2, users 3",
			r.Organizations, r.OrganizationCount, r.Total.Users)
	}
	if len(r.Extensions) != 1 || r.Extensions[0].ID != "alphaqe" {
		t.Fatalf("owner's extensions %+v; want Alpha's only", r.Extensions)
	}

	operator := testutil.SeedIdentity(t, q, "ops@openloc.example")
	withOps, _ := apptest.NewTestRouterWithAppStore(t, pool, cfg, []string{"ops@openloc.example"})
	r = preview(t, withOps, operator.ID, alpha.ID)
	if len(r.Organizations) != 2 || len(r.Extensions) != 2 || r.Extensions[0].ID != "alphaqe" || r.Extensions[1].ID != "bravoqe" {
		t.Fatalf("platform admin's preview: %d organizations, extensions %+v; want both of each",
			len(r.Organizations), r.Extensions)
	}
}
