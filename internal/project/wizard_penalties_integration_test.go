package project_test

import (
	"context"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

func TestIntegrationProjectCreate_WizardCarriesPenalties(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "WizardPenaltyCorp")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "test@test.com", "pass", "project_manager")

	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/projects", map[string]any{
		"name": "Wizard penalties", "source_language": "en", "target_languages": []string{"fr"},
		"settings":    map[string]any{"sublanguage_penalty_pct": 7, "near_exact_penalty_pct": 3, "reverse_penalty_pct": 11},
		"workflow_id": testutil.LibraryWorkflow(t, q, tenant.ID),
	}, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var created struct {
		Data struct {
			SettingsProfileID int64 `json:"settings_profile_id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &created)
	sp, err := q.GetSettingsProfile(ctx, created.Data.SettingsProfileID)
	if err != nil {
		t.Fatalf("GetSettingsProfile: %v", err)
	}
	if sp.SublanguagePenaltyPct != 7 || sp.NearExactPenaltyPct != 3 || sp.ReversePenaltyPct != 11 {
		t.Errorf("wizard penalties stored as %d/%d/%d, want 7/3/11", sp.SublanguagePenaltyPct, sp.NearExactPenaltyPct, sp.ReversePenaltyPct)
	}
}

// A project created from a template takes the template's penalties, the
// reversed TM penalty included, not the column defaults.
func TestIntegrationProjectCreate_FromTemplateCarriesPenalties(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TemplatePenaltyCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "test@test.com", "pass")

	rec := testutil.DoRequest(t, router, "POST", "/api/templates", map[string]any{
		"name":        "Penalties",
		"workflow_id": testutil.LibraryWorkflow(t, q, tenant.ID),
		"settings":    map[string]any{"near_exact_penalty_pct": 6, "reverse_penalty_pct": 21},
	}, user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var tmpl struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &tmpl)

	pid := createProjectWithBody(t, q, router, map[string]any{"template_id": tmpl.Data.ID}, user.ID, tenant.ID)
	p, err := q.GetProjectByID(ctx, pid)
	if err != nil {
		t.Fatalf("GetProjectByID: %v", err)
	}
	sp, err := q.GetSettingsProfile(ctx, p.SettingsProfileID)
	if err != nil {
		t.Fatalf("GetSettingsProfile: %v", err)
	}
	if sp.NearExactPenaltyPct != 6 || sp.ReversePenaltyPct != 21 {
		t.Errorf("project penalties = %d/%d, want the template's 6/21", sp.NearExactPenaltyPct, sp.ReversePenaltyPct)
	}
}
