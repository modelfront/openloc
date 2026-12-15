package flowtest

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A member whose access the org disabled gets no new work and no org notices:
// assigning them a task is refused, the language-pair picker leaves them out,
// the member list marks them disabled (it still names them on past work), and
// a resolved issue does not notify a disabled manager.
func TestIntegrationDisabledMemberGetsNoWork(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	org := testutil.SeedTenant(t, q, "Routing Org")
	owner := testutil.SeedUserWithRole(t, q, org.ID, "owner@routing.test", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, org.ID, "pm@routing.test", "pw", "project_manager")
	ling := testutil.SeedUserWithRole(t, q, org.ID, "ling@routing.test", "pw", "linguist")
	active := testutil.SeedUserWithRole(t, q, org.ID, "active@routing.test", "pw", "linguist")
	for _, u := range []db.User{ling, active} {
		testutil.SeedLanguagePair(t, q, org.ID, u.ID, "en", "de")
	}
	p := testutil.SeedProject(t, q, org.ID, "Routing", "en", []string{"de"})
	job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "r.txt", db.FileFormatTxt).ID, "de")
	steps := testutil.SeedWorkflow(t, q, p.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})

	for _, u := range []db.User{ling, pm} {
		testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodPost,
			fmt.Sprintf("/api/members/%d/disable", u.ID), nil, owner.ID, org.ID, "owner"), http.StatusOK)
	}
	as := func(method, path string, body any) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, method, path, body, owner.ID, org.ID, "owner")
	}

	t.Run("assigning a task to them is refused", func(t *testing.T) {
		path := fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, steps[0])
		testutil.AssertStatus(t, as(http.MethodPost, path, map[string]any{"user_id": ling.ID}), http.StatusBadRequest)
		testutil.AssertStatus(t, as(http.MethodPost, path, map[string]any{"user_id": active.ID}), http.StatusOK)
	})

	t.Run("the language-pair picker leaves them out", func(t *testing.T) {
		rec := as(http.MethodGet, "/api/users/by-language-pair?source=en&target=de", nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct {
			Data []struct {
				ID int64 `json:"id"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &out)
		var ids []int64
		for _, u := range out.Data {
			ids = append(ids, u.ID)
		}
		if slices.Contains(ids, ling.ID) || !slices.Contains(ids, active.ID) {
			t.Errorf("picker = %v, want %d and not the disabled %d", ids, active.ID, ling.ID)
		}
	})

	t.Run("the member list marks them disabled", func(t *testing.T) {
		rec := as(http.MethodGet, "/api/members", nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct {
			Data []struct {
				ID       int64 `json:"id"`
				Disabled bool  `json:"disabled"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &out)
		seen := map[int64]bool{}
		for _, m := range out.Data {
			seen[m.ID] = m.Disabled
		}
		if d, ok := seen[ling.ID]; !ok || !d {
			t.Errorf("disabled linguist listed %v, disabled %v; want listed and disabled", ok, d)
		}
		if seen[active.ID] {
			t.Error("an enabled linguist is marked disabled")
		}
	})

	t.Run("a resolved issue does not notify a disabled manager", func(t *testing.T) {
		ids, err := q.ListTrackerTenantManagerIDs(ctx, org.ID)
		if err != nil {
			t.Fatal(err)
		}
		if slices.Contains(ids, pm.ID) || !slices.Contains(ids, owner.ID) {
			t.Errorf("managers = %v, want the owner %d and not the disabled manager %d", ids, owner.ID, pm.ID)
		}
	})
}
