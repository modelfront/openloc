package publicapi_test

import (
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/assignlimit"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// Step limits set through v1 hold on the next assignment, and the
// candidates list says who may take the task and why not.
func TestIntegrationV1_AssignmentLimits(t *testing.T) {
	q, router, cleanup := newRouter(t)
	defer cleanup()
	f := newFixture(t, q, router, "Limits")
	c := f.client
	owner := func() string { return f.key(t, "owner") }
	// The fixture's task (with the linguist) is on a step with no library
	// definition: a step list that is not Any refuses it. A project manager
	// needs no pair, so only the step decides.
	pm := f.users["project_manager"]

	rec := c.do(http.MethodPut, fmt.Sprintf("/api/v1/members/%d/limits", pm.ID),
		map[string]any{"step_definition_ids": []int64{f.ids["stepDefinitionID"]}}, owner())
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[assignlimit.View](t, rec); len(got.Steps) != 1 || got.Steps[0].ID != f.ids["stepDefinitionID"] || len(got.Domains) != 0 {
		t.Fatalf("member limits = %+v", got)
	}

	rec = c.do(http.MethodPut, fmt.Sprintf("/api/v1/vendor-orgs/%d/limits", f.ids["vendorID"]),
		map[string]any{"step_definition_ids": []int64{f.ids["stepDefinitionID"]}, "domain_value_ids": []int64{}}, owner())
	wantStatus(t, rec, http.StatusOK)
	if got := testutil.DecodeData[assignlimit.View](t, rec); len(got.Steps) != 1 {
		t.Fatalf("vendor limits = %+v", got)
	}

	rec = c.do(http.MethodGet, fmt.Sprintf("/api/v1/assign-candidates?task_ids=%d", f.ids["stepID"]), nil, f.key(t, "project_manager"))
	wantStatus(t, rec, http.StatusOK)
	got := testutil.DecodeData[workflow.AssignCandidates](t, rec)
	var pmCand *workflow.MemberCandidate
	for i := range got.Members {
		if got.Members[i].ID == pm.ID {
			pmCand = &got.Members[i]
		}
	}
	if pmCand == nil || pmCand.Qualified || len(pmCand.Reasons) != 1 || pmCand.Reasons[0].Code != assignlimit.CodeStep {
		t.Fatalf("the limited project manager = %+v, want refused on the step", pmCand)
	}
	if len(got.VendorOrgs) != 1 || got.VendorOrgs[0].Qualified {
		t.Fatalf("vendor orgs = %+v, want the vendor refused on the step", got.VendorOrgs)
	}

	// The refusal holds on the assignment itself.
	rec = c.do(http.MethodPost, fmt.Sprintf("/api/v1/jobs/%d/assign", f.job.ID), map[string]any{"user_id": pm.ID}, owner())
	wantStatus(t, rec, http.StatusBadRequest)
}
