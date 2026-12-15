package publicapi_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"openloc/internal/publicapi"
	"openloc/internal/testutil"
)

// A job whose current step is with a vendor shows the vendor's answer; a
// proposed deadline is approved through v1, which moves the step's deadline
// and accepts it, and a second verdict finds no proposal.
func TestIntegrationV1_VendorDeadlineVerdict(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "VendorVerdict")
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, q, f.tenant.ID, "Vendor Co")
	step := f.ids["stepID"]
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = $2`, vendor.ID, step); err != nil {
		t.Fatal(err)
	}
	proposed := time.Now().Add(96 * time.Hour).UTC().Truncate(time.Second)
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_answer = 'proposed', vendor_proposed_deadline = $1 WHERE id = $2`, proposed, step); err != nil {
		t.Fatal(err)
	}

	rec := f.client.do(http.MethodGet, f.path("/jobs/{jobID}"), nil, f.key(t, "owner"))
	wantStatus(t, rec, http.StatusOK)
	j := testutil.DecodeData[publicapi.Job](t, rec)
	if s := j.WorkflowStep; s == nil || s.VendorAnswer != "proposed" || s.VendorProposedDeadline == nil || *s.VendorProposedDeadline != proposed.Format(time.RFC3339) {
		t.Fatalf("the job's step = %+v, want the proposal", j.WorkflowStep)
	}

	verdict := f.path("/jobs/{jobID}/vendor-deadline")
	wantStatus(t, f.client.do(http.MethodPost, verdict, map[string]any{}, f.key(t, "owner")), http.StatusBadRequest)
	rec = f.client.do(http.MethodPost, verdict, map[string]any{"approve": true}, f.key(t, "project_manager"))
	wantStatus(t, rec, http.StatusOK)
	j = testutil.DecodeData[publicapi.Job](t, rec)
	if s := j.WorkflowStep; s == nil || s.VendorAnswer != "accepted" || s.Deadline == nil || *s.Deadline != proposed.Format(time.RFC3339) {
		t.Fatalf("after approving: %+v, want accepted with the proposed deadline", j.WorkflowStep)
	}
	wantStatus(t, f.client.do(http.MethodPost, verdict, map[string]any{"approve": true}, f.key(t, "owner")), http.StatusConflict)
}
