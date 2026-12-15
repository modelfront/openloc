package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// Tasks sent to a vendor from the Tasks tab name who sent them, as a single
// task does: that person hears of the vendor's decline or proposed deadline.
// The tasks wait for the vendor's answer.
func TestIntegrationBulkAssignToVendorKeepsSender(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	ownerID, tenantID := testutil.RegisterUser(t, q, "bulk-vendor-sender")
	vendor := testutil.SeedVendorTenant(t, q, tenantID, "Sender Vendors")
	a := seedAssignJob(t, q, tenantID, "bulk-sender")

	rec := testutil.DoRequest(t, router, "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", a.projectID),
		map[string]any{"task_ids": []int64{a.translation, a.review}, "vendor_org_id": vendor.ID}, ownerID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)

	for _, id := range []int64{a.translation, a.review} {
		var sentBy *int64
		var answer *string
		if err := pool.QueryRow(ctx, `SELECT vendor_sent_by, vendor_answer FROM job_step_assignments WHERE id = $1`, id).Scan(&sentBy, &answer); err != nil {
			t.Fatal(err)
		}
		if sentBy == nil || *sentBy != ownerID {
			t.Errorf("task %d: vendor_sent_by = %v, want the owner %d", id, sentBy, ownerID)
		}
		if answer == nil || *answer != "waiting" {
			t.Errorf("task %d: vendor_answer = %v, want waiting", id, answer)
		}
	}
}

// The bulk write itself gives nothing to a vendor its client turned off,
// whatever the caller checked before it.
func TestIntegrationBulkAssignToTurnedOffVendor(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	_, tenantID := testutil.RegisterUser(t, q, "bulk-vendor-off")
	vendor := testutil.SeedVendorTenant(t, q, tenantID, "Off Vendors")
	a := seedAssignJob(t, q, tenantID, "bulk-off")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, vendor.ID); err != nil {
		t.Fatal(err)
	}

	n, err := q.AssignStepsToVendor(ctx, db.AssignStepsToVendorParams{
		Ids: []int64{a.translation, a.review}, VendorTenantID: &vendor.ID, VendorID: vendor.ID,
	})
	if err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("the write gave %d tasks to a turned-off vendor, want 0", n)
	}
	var held int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM job_step_assignments WHERE vendor_tenant_id = $1`, vendor.ID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if held != 0 {
		t.Errorf("%d tasks sit with the turned-off vendor, want 0", held)
	}
}
