package cms_test

import (
	"context"
	"testing"

	"openloc/internal/notification"
	"openloc/internal/testutil"
)

// A sync whose new tasks enter a vendor's queue (a template step that
// defaults to the vendor) tells the vendor's admins, as an upload does.
func TestIntegrationCMSSyncTellsTheVendor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	f := newFixture(t, pool, q, "syncvendor")
	vendor := testutil.SeedVendorTenant(t, q, f.tenantID, "Vendor One")
	admin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@vendor.test", "pass", "admin")
	if _, err := pool.Exec(ctx, `UPDATE workflow_steps SET default_vendor_tenant_id = $1, default_assignee = NULL
		WHERE settings_profile_id = (SELECT settings_profile_id FROM templates WHERE id = $2) AND step_type IN ('human', 'hybrid')`,
		vendor.ID, f.templateID); err != nil {
		t.Fatal(err)
	}
	f.cms.set("home", jsonItem("en/home.json", "v1", "Welcome"))
	c := f.create(t, "Site")

	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); err != nil {
		t.Fatalf("sync: %v", err)
	}
	told := false
	for _, e := range f.sent() {
		told = told || (e.Type == notification.EventVendorTaskReceived && e.RecipientID == admin.ID && e.TenantID == vendor.ID && e.TaskCount > 0)
	}
	if !told {
		t.Fatalf("the vendor's admin was not told of the synced tasks: %+v", f.sent())
	}
}
