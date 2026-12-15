package flowtest

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A deactivated member is no step's default: saving a template's steps or a
// library workflow that names them answers 400, and a workflow that already
// names them saves again once someone else is picked.
func TestIntegrationInactiveMemberIsNoStepDefault(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	ownerID, tenantID := testutil.RegisterUser(t, q, "inactive-default")
	inactive := testutil.SeedUserWithRole(t, q, tenantID, "inactive@inactive-default.test", "pw", "linguist")
	active := testutil.SeedUserWithRole(t, q, tenantID, "active@inactive-default.test", "pw", "linguist")
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, inactive.ID); err != nil {
		t.Fatal(err)
	}
	do := func(method, path string, body any) int {
		t.Helper()
		return testutil.DoRequest(t, router, method, path, body, ownerID, tenantID).Code
	}
	step := func(who int64) map[string]any {
		return testutil.LibraryStep(t, q, tenantID, "translate", map[string]any{"default_assignee": who})
	}

	// A template's steps (the settings path).
	rec := testutil.DoRequest(t, router, "POST", "/api/templates", map[string]any{
		"workflow_id": testutil.LibraryWorkflow(t, q, tenantID), "name": "Inactive Template",
	}, ownerID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var tmpl struct{ Data struct{ ID int64 } }
	testutil.DecodeJSON(t, rec, &tmpl)
	stepsPath := fmt.Sprintf("/api/templates/%d/workflow-steps", tmpl.Data.ID)
	if got := do("PUT", stepsPath, map[string]any{"steps": []any{step(inactive.ID)}}); got != http.StatusBadRequest {
		t.Errorf("template step with a deactivated default: %d, want 400", got)
	}
	if got := do("PUT", stepsPath, map[string]any{"steps": []any{step(active.ID)}}); got != http.StatusOK {
		t.Fatalf("template step with an active default: %d", got)
	}
	// The default went inactive after it was saved; picking someone else saves.
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, active.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = true WHERE id = $1`, inactive.ID); err != nil {
		t.Fatal(err)
	}
	if got := do("PUT", stepsPath, map[string]any{"steps": []any{step(inactive.ID)}}); got != http.StatusOK {
		t.Errorf("template saved with someone else picked: %d, want 200", got)
	}

	// A library workflow.
	if got := do("POST", "/api/workflows", map[string]any{"name": "Inactive", "steps": []any{step(active.ID)}}); got != http.StatusBadRequest {
		t.Errorf("library workflow with a deactivated default: %d, want 400", got)
	}
	rec = testutil.DoRequest(t, router, "POST", "/api/workflows", map[string]any{"name": "Active", "steps": []any{step(inactive.ID)}}, ownerID, tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var wf struct{ Data struct{ ID int64 } }
	testutil.DecodeJSON(t, rec, &wf)
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, inactive.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = true WHERE id = $1`, active.ID); err != nil {
		t.Fatal(err)
	}
	wfPath := fmt.Sprintf("/api/workflows/%d", wf.Data.ID)
	if got := do("PUT", wfPath, map[string]any{"name": "Active", "steps": []any{step(inactive.ID)}}); got != http.StatusBadRequest {
		t.Errorf("library workflow keeping a deactivated default: %d, want 400", got)
	}
	if got := do("PUT", wfPath, map[string]any{"name": "Active", "steps": []any{step(active.ID)}}); got != http.StatusOK {
		t.Errorf("library workflow saved with someone else picked: %d, want 200", got)
	}
}
