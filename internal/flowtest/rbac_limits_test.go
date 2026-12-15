package flowtest

import (
	"fmt"
	"net/http"
	"slices"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// TestIntegrationRBACAssignmentLimits pins the gates of the step and domain
// limits: owners and admins set them (on members, and on a vendor org of
// theirs) and read the Members banner; managers read who may take a task;
// a vendor org's owners and admins read their limit options and set their
// own members' limits; every other role is refused.
func TestIntegrationRBACAssignmentLimits(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "RBACLimits")
	users := map[string]int64{}
	for _, role := range []string{"owner", "admin", "project_manager", "linguist", "requester"} {
		users[role] = testutil.SeedUserWithRole(t, q, tenant.ID, role+"@rbac-limits.test", "pass", role).ID
	}
	target := testutil.SeedUserWithRole(t, q, tenant.ID, "target@rbac-limits.test", "pass", "linguist")
	vendor := testutil.SeedVendorTenant(t, q, tenant.ID, "RBAC Limits Vendor")
	vendorUsers := map[string]int64{}
	for _, role := range []string{"owner", "admin", "project_manager", "linguist"} {
		vendorUsers[role] = testutil.SeedUserWithRole(t, q, vendor.ID, role+"@rbac-limits-vendor.test", "pass", role).ID
	}
	vTarget := testutil.SeedUserWithRole(t, q, vendor.ID, "target@rbac-limits-vendor.test", "pass", "linguist")

	project := testutil.SeedProject(t, q, tenant.ID, "RBAC Limits", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "rbac.txt", "txt")
	job := testutil.SeedJob(t, q, file.ID, "de")
	task := testutil.SeedJobStep(t, q, project.SettingsProfileID, job.ID, nil)

	empty := map[string]any{"step_definition_ids": []int64{}, "domain_value_ids": []int64{}}
	type call struct {
		method, path string
		body         any
	}
	clientCalls := map[string]call{
		"member limits":   {"PUT", fmt.Sprintf("/api/members/%d/limits", target.ID), empty},
		"without pairs":   {"GET", "/api/members/without-pairs", nil},
		"vendor limits":   {"PUT", fmt.Sprintf("/api/vendor-orgs/%d/limits", vendor.ID), empty},
		"candidates":      {"GET", fmt.Sprintf("/api/assign-candidates?task_ids=%d", task), nil},
		"step candidates": {"GET", fmt.Sprintf("/api/assign-candidates?step_definition_id=%d", testutil.SeedStepDefinition(t, q, tenant.ID, "Review", "human", "", nil).ID), nil},
	}
	allowed := map[string][]string{
		"member limits":   {"owner", "admin"},
		"without pairs":   {"owner", "admin"},
		"vendor limits":   {"owner", "admin"},
		"candidates":      {"owner", "admin", "project_manager"},
		"step candidates": {"owner", "admin", "project_manager"},
	}
	for name, c := range clientCalls {
		for role, id := range users {
			rec := testutil.DoRequestWithRole(t, router, c.method, c.path, c.body, id, tenant.ID, role)
			want := http.StatusForbidden
			if slices.Contains(allowed[name], role) {
				want = http.StatusOK
			}
			if rec.Code != want {
				t.Errorf("%s as %s = %d, want %d: %s", name, role, rec.Code, want, rec.Body.String())
			}
		}
	}

	vendorCalls := map[string]call{
		"limit options":     {"GET", "/api/vendor-work/limit-options", nil},
		"own member limits": {"PUT", fmt.Sprintf("/api/members/%d/limits", vTarget.ID), empty},
	}
	for name, c := range vendorCalls {
		for role, id := range vendorUsers {
			rec := testutil.DoRequestWithRole(t, router, c.method, c.path, c.body, id, vendor.ID, role)
			want := http.StatusForbidden
			if role == "owner" || role == "admin" {
				want = http.StatusOK
			}
			if rec.Code != want {
				t.Errorf("vendor %s as %s = %d, want %d: %s", name, role, rec.Code, want, rec.Body.String())
			}
		}
	}
	// A vendor org never reaches the client's routes, even its admins.
	for _, name := range []string{"vendor limits", "candidates", "without pairs"} {
		c := clientCalls[name]
		rec := testutil.DoRequestWithRole(t, router, c.method, c.path, c.body, vendorUsers["admin"], vendor.ID, "admin")
		if rec.Code != http.StatusForbidden {
			t.Errorf("vendor admin reaches %s: %d", name, rec.Code)
		}
	}
}
