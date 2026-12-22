package getstarted_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/aiprompt"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The public code has no built-in reviewing prompt. There a project manager's
// prepared setup and an owner's own message both make AI translation with the
// default workflow, where people translate and review, and nothing promises an
// AI review step.
func TestIntegrationFirstProjectPrompt_WithoutAReviewPrompt(t *testing.T) {
	aiprompt.WithPublicDefaults(t)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	key := testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@test.com", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, acme.ID, "pm@test.com", "pw", "project_manager")

	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/get-started", nil, owner.ID, acme.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var status struct {
		Data struct {
			TranslationReady bool  `json:"translation_ready"`
			AIReview         *bool `json:"ai_review"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &status)
	if !status.Data.TranslationReady || status.Data.AIReview == nil || *status.Data.AIReview {
		t.Errorf("Start status: translation_ready %v, ai_review %v; want true and false", status.Data.TranslationReady, status.Data.AIReview)
	}

	own := firstProject(t, router, owner.ID, acme.ID, "owner")
	wf, err := q.GetWorkflowByName(ctx, db.GetWorkflowByNameParams{TenantID: acme.ID, Name: auth.DefaultWorkflowName})
	if err != nil {
		t.Fatalf("default workflow: %v", err)
	}
	for _, want := range []string{
		fmt.Sprintf("token_id %d and model", key.ID), "purpose mt", "openloc_create_mt_router",
		fmt.Sprintf("openloc_create_template with name %q, workflow_id %d", "owner@test.com · AI translation", wf.ID),
		"people translate",
	} {
		if !strings.Contains(own, want) {
			t.Errorf("owner: no %q in %s", want, own)
		}
	}
	for _, not := range []string{"qe_ape", "Hybrid", "openloc_create_ai_router", "openloc_create_step_definition", "openloc_create_workflow", "AI review"} {
		if strings.Contains(own, not) {
			t.Errorf("owner: %q in %s", not, own)
		}
	}

	prepared := firstProject(t, router, pm.ID, acme.ID, "project_manager")
	templates, err := q.ListTemplates(ctx, acme.ID)
	if err != nil || len(templates) != 1 {
		t.Fatalf("templates = %+v, %v", templates, err)
	}
	if !strings.Contains(prepared, fmt.Sprintf("template_id %d", templates[0].ID)) || !strings.Contains(prepared, "people translate") {
		t.Errorf("project manager: prompt = %s", prepared)
	}
	if strings.Contains(prepared, "Hybrid") {
		t.Errorf("project manager: the prompt promises an AI review step: %s", prepared)
	}
}
