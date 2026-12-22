package aisetup_test

import (
	"context"
	"testing"

	"openloc/internal/aiengine"
	"openloc/internal/aiprompt"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// The public code has no built-in reviewing prompt. There the setup makes the
// engine that translates and its MT router, and the template runs the
// organization's default workflow, where people translate and review: no AI
// review engine, router or step.
func TestIntegrationEnsure_WithoutAReviewPrompt(t *testing.T) {
	aiprompt.WithPublicDefaults(t)
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	testutil.SeedAIVendorToken(t, q, acme.ID, "claude", "Engines", "enc")
	svc := newService(t, pool, q, nil)

	tmpl, err := svc.Ensure(ctx, acme.ID)
	if err != nil {
		t.Fatalf("Ensure: %v", err)
	}
	got := rows(t, q, acme.ID)
	if len(got) != 1 || got[aiengine.PurposeMT] == "" {
		t.Errorf("engines by purpose %v, want only the one that translates", got)
	}
	again, err := svc.Ensure(ctx, acme.ID)
	if err != nil || again.ID != tmpl.ID {
		t.Fatalf("Ensure again: template %d, %v; want %d", again.ID, err, tmpl.ID)
	}

	profile, err := q.GetSettingsProfile(ctx, tmpl.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if !profile.MtOnUpload || profile.MtRouterID == nil {
		t.Fatalf("template: mt_on_upload %v, router %v", profile.MtOnUpload, profile.MtRouterID)
	}
	wf, err := q.GetWorkflowByName(ctx, db.GetWorkflowByNameParams{TenantID: acme.ID, Name: auth.DefaultWorkflowName})
	if err != nil {
		t.Fatalf("default workflow: %v", err)
	}
	if profile.WorkflowID == nil || *profile.WorkflowID != wf.ID {
		t.Errorf("template workflow %v, want the default workflow %d", profile.WorkflowID, wf.ID)
	}
	var aiSteps int
	if err := pool.QueryRow(ctx, `SELECT count(ai_router_id) FROM workflow_steps WHERE settings_profile_id = $1`,
		profile.ID).Scan(&aiSteps); err != nil {
		t.Fatal(err)
	}
	if aiSteps != 0 {
		t.Errorf("template has %d AI steps, want none", aiSteps)
	}
	routers, err := q.ListAIRouters(ctx, acme.ID)
	if err != nil || len(routers) != 0 {
		t.Errorf("AI routers %d, %v; want none", len(routers), err)
	}
}
