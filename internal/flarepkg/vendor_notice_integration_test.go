package flarepkg_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A package whose files go to a vendor tells each of the vendor's managers
// once, with the tasks of every file, not once per file.
func TestIntegrationFlarePackage_ImportTellsTheVendorOnce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router, _ := apptest.NewTestRouterWithNotifications(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "FlarePkgVendor")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@flarepkgvendor.test", "pass", "project_manager")
	vendor := testutil.SeedVendorTenant(t, q, tenant.ID, "Vendor One")
	admin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@flarepkgvendor-vendor.test", "pass", "admin")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/projects", map[string]any{
		"name": "Printer help", "source_language": "en", "target_languages": []string{"de"},
		"workflow_id": testutil.LibraryWorkflow(t, q, tenant.ID),
	}, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	projectID := created.Data.ID
	if _, err := pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1, default_assignee = NULL
		WHERE settings_profile_id = (SELECT settings_profile_id FROM projects WHERE id = $2) AND step_type IN ('human', 'hybrid')`, vendor.ID, projectID); err != nil {
		t.Fatal(err)
	}

	rec = testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/projects/%d/flare-packages", projectID), "Printer.zip", printerZip(t), nil, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	pkg := decode(t, rec.Body.Bytes())
	rec = testutil.DoRequestWithRole(t, router, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", projectID, pkg.ID), map[string]any{}, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if pkg = decode(t, rec.Body.Bytes()); pkg.Import == nil || pkg.Import.Added != len(printerFiles) {
		t.Fatalf("import = %+v", pkg.Import)
	}

	tasks := testutil.CountRows(t, pool, `SELECT count(*) FROM job_step_assignments jsa JOIN jobs j ON j.id = jsa.job_id JOIN files f ON f.id = j.file_id
		WHERE f.project_id = $1 AND jsa.vendor_tenant_id = $2 AND jsa.status IN ('pending', 'in_progress')`, projectID, vendor.ID)
	if tasks < int64(len(printerFiles)) {
		t.Fatalf("%d open vendor tasks, want one per file at least", tasks)
	}
	testutil.WaitFor(t, func() bool {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received'`, admin.ID) >= 1
	}, "the vendor's notice")
	testutil.Settle()
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received'`, admin.ID); n != 1 {
		t.Errorf("vendor admin notices = %d, want 1", n)
	}
	want := fmt.Sprintf("%d tasks", tasks)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received' AND subject LIKE '%' || $2 || '%'`, admin.ID, want); n != 1 {
		t.Errorf("no notice names %q", want)
	}
}
