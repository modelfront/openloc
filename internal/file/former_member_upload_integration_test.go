package file_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An upload never gives a task to a step's default assignee who has left the
// org, even when they are still a member of another org, or whose account is
// deactivated: the first step falls back to the uploader as for a step with no
// default, a later one starts with nobody. A default who is an active member
// still gets their step.
func TestIntegrationUploadSkipsFormerMemberDefaults(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "UploadFormer")
	uploader := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@upload-former.test", "pass", "admin")
	gone := testutil.SeedUserWithRole(t, q, tenant.ID, "gone@upload-former.test", "pass", "linguist")
	stays := testutil.SeedUserWithRole(t, q, tenant.ID, "stays@upload-former.test", "pass", "linguist")
	inactive := testutil.SeedUserWithRole(t, q, tenant.ID, "inactive@upload-former.test", "pass", "linguist")
	testutil.SeedLanguagePair(t, q, tenant.ID, gone.ID, "en", "de")
	testutil.SeedLanguagePair(t, q, tenant.ID, stays.ID, "en", "de")
	testutil.SeedLanguagePair(t, q, tenant.ID, inactive.ID, "en", "de")
	elsewhere := testutil.SeedTenant(t, q, "UploadElsewhere")
	testutil.SeedMembership(t, q, gone.ID, elsewhere.ID, "linguist")
	project := testutil.SeedProject(t, q, tenant.ID, "UploadFormer", "en", []string{"de"})

	steps := map[string]int64{}
	for i, s := range []struct {
		name string
		who  int64
	}{{"Translation", gone.ID}, {"Review", gone.ID}, {"QA", inactive.ID}, {"Sign-off", stays.ID}} {
		who := s.who
		ws, err := q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
			SettingsProfileID: project.SettingsProfileID, Name: s.name, StepOrder: int32(i),
			RoleRequired: "linguist", StepType: "human", DefaultAssignee: &who,
		})
		if err != nil {
			t.Fatalf("create step %s: %v", s.name, err)
		}
		steps[s.name] = ws.ID
	}
	// The default was set while they were a member; then they left.
	if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: gone.ID, TenantID: tenant.ID}); err != nil {
		t.Fatal(err)
	}
	// Another is still a member, but their account was deactivated.
	if _, err := pool.Exec(ctx, `UPDATE users SET is_active = false WHERE id = $1`, inactive.ID); err != nil {
		t.Fatal(err)
	}

	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID),
		"former.json", "application/json", `{"greeting": "Hello"}`, uploader.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	assignee := func(step string) *int64 {
		t.Helper()
		var who *int64
		if err := pool.QueryRow(ctx, `SELECT assigned_to FROM job_step_assignments WHERE workflow_step_id = $1`, steps[step]).Scan(&who); err != nil {
			t.Fatalf("assignment of %s: %v", step, err)
		}
		return who
	}
	if a := assignee("Translation"); a == nil || *a != uploader.ID {
		t.Errorf("first step assigned to %v, want the uploader %d", a, uploader.ID)
	}
	if a := assignee("Review"); a != nil {
		t.Errorf("review step assigned to %d, who left the org", *a)
	}
	if a := assignee("QA"); a != nil {
		t.Errorf("QA step assigned to %d, whose account is deactivated", *a)
	}
	if a := assignee("Sign-off"); a == nil || *a != stays.ID {
		t.Errorf("sign-off step assigned to %v, want the member %d", a, stays.ID)
	}
}
