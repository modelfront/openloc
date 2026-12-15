package template_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// tm_save_auto_approved follows the template everywhere its settings go: it is
// stored on create, kept by an unrelated PATCH (nil keeps the stored value),
// copied by Duplicate and into a project created from the template. It is
// seeded to true, the non-default, so a copy that drops it reads false.
func TestIntegrationTemplate_TMSaveAutoApprovedTravels(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "SaveAutoCo")
	user := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@saveauto.test", "pass", "owner")
	standard := testutil.LibraryWorkflow(t, q, tenant.ID)

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/templates", map[string]any{
		"name": "Save auto template", "workflow_id": standard,
		"settings": map[string]any{"tm_save_auto_approved": true},
	}, user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct{ ID int64 } `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	path := fmt.Sprintf("/api/templates/%d", created.Data.ID)

	read := func(stage string) {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, "GET", path, nil, user.ID, tenant.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var v struct {
			Data struct {
				Template struct {
					TMSaveAutoApproved bool `json:"tm_save_auto_approved"`
				} `json:"template"`
			} `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &v)
		if !v.Data.Template.TMSaveAutoApproved {
			t.Fatalf("%s: tm_save_auto_approved = false, want true", stage)
		}
	}
	read("after create")

	rec = testutil.DoRequestWithRole(t, router, "PATCH", path, map[string]any{"tm_on_upload": true}, user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	read("after an unrelated PATCH")

	rec = testutil.DoRequestWithRole(t, router, "POST", path+"/duplicate", nil, user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var dup struct {
		Data struct {
			TMSaveAutoApproved bool `json:"tm_save_auto_approved"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &dup)
	if !dup.Data.TMSaveAutoApproved {
		t.Errorf("duplicate: tm_save_auto_approved = false, want the source's true")
	}

	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/projects", map[string]any{
		"name": "From save auto template", "source_language": "en", "target_languages": []string{"de"},
		"template_id": created.Data.ID,
	}, user.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var proj struct {
		Data struct{ ID int64 } `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &proj)
	project, err := q.GetProject(ctx, db.GetProjectParams{ID: proj.Data.ID, TenantID: tenant.ID})
	if err != nil {
		t.Fatalf("get project: %v", err)
	}
	profile, err := q.GetSettingsProfile(ctx, project.SettingsProfileID)
	if err != nil {
		t.Fatalf("get project settings: %v", err)
	}
	if !profile.TmSaveAutoApproved {
		t.Errorf("project from template: tm_save_auto_approved = false, want the template's true")
	}
}
