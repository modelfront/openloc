package portal_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// humanTemplate is a template whose workflow is one step a person works, with
// the fixture's MT router.
func (f *fixture) humanTemplate(name string) db.Template {
	f.t.Helper()
	ctx := context.Background()
	tmpl := testutil.SeedTemplate(f.t, f.q, f.tenant, name)
	if err := f.q.SetSettingsProfileMTRouter(ctx, db.SetSettingsProfileMTRouterParams{
		ID: tmpl.SettingsProfileID, MtRouterID: &f.router2ID,
	}); err != nil {
		f.t.Fatal(err)
	}
	if _, err := f.q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: tmpl.SettingsProfileID, Name: "Translate", StepOrder: 0, RoleRequired: "linguist", StepType: "human",
	}); err != nil {
		f.t.Fatal(err)
	}
	return tmpl
}

func setupIDs(setups []setupJSON) map[int64]string {
	out := map[int64]string{}
	for _, s := range setups {
		out[s.ID] = s.Kind
	}
	return out
}

// A human portal setup is offered to a manager always, and to a customer
// only with the right to it: their own, or the org's domain setting when they
// have none. Without it the workflow is not listed and a request that names it
// is refused. Pasted text never uses a human workflow.
func TestIntegrationPortalHumanWorkflowRights(t *testing.T) {
	f := newFixture(t)
	human := f.humanTemplate("Reviewed")
	// Machine translation, then a person: human, with an automated step.
	mixed := f.humanTemplate("Checked")
	if _, err := f.q.CreateSettingsWorkflowStep(context.Background(), db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: mixed.SettingsProfileID, Name: "Pre-translate", StepOrder: 1, RoleRequired: "linguist", StepType: "pretranslate",
	}); err != nil {
		t.Fatal(err)
	}
	f.enable(map[string]any{"org_setups": []map[string]any{
		{"template_id": f.template, "label": "Machine", "is_default": true},
		{"template_id": human.ID, "label": "Reviewed"},
		{"template_id": mixed.ID, "label": "Checked"},
	}})

	// A manager sees all three; a setup with an automated step says so.
	rec := f.as(f.pm, "project_manager", "GET", "/api/portal/setups", nil)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var pmSetups struct{ Data []setupJSON }
	testutil.DecodeJSON(t, rec, &pmSetups)
	if got := setupIDs(pmSetups.Data); got[f.template] != "ai" || got[human.ID] != "human" || got[mixed.ID] != "human" {
		t.Fatalf("manager setups = %+v, want Machine (ai), Reviewed and Checked (human)", pmSetups.Data)
	}
	automated := map[int64]bool{}
	for _, s := range pmSetups.Data {
		automated[s.ID] = s.Automated
	}
	if !automated[f.template] || automated[human.ID] || !automated[mixed.ID] {
		t.Fatalf("automated = %v, want Machine and Checked only", automated)
	}

	// A customer without the right: AI only, and naming the human one fails.
	if got := setupIDs(f.setups(f.req)); len(got) != 1 || got[f.template] != "ai" {
		t.Fatalf("customer setups = %v, want Machine only", got)
	}
	testutil.AssertStatus(t, f.upload("Hello.", []string{"fr"}, human.ID), http.StatusBadRequest)

	// Their own right opens it, for files.
	setRights := func(user int64, human any) {
		rec := f.as(f.owner, "owner", "PUT", path("/api/members/%d/portal-rights", user), map[string]any{"human": human})
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	setRights(f.req, true)
	if got := setupIDs(f.setups(f.req)); got[human.ID] != "human" {
		t.Fatalf("customer with the right = %v, want Reviewed listed", got)
	}
	rec = f.upload("Hello.", []string{"fr"}, human.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if r := decodeRequest(t, rec); r.SetupID == nil || *r.SetupID != human.ID {
		t.Fatalf("request setup = %v, want Reviewed", r.SetupID)
	}
	// Pasted text needs a Pre-translation-only workflow.
	testutil.AssertStatus(t, f.translate("Hello.", []string{"fr"}, human.ID), http.StatusBadRequest)

	// Another customer follows the domain setting; their own false overrides it.
	if got := setupIDs(f.setups(f.req2)); got[human.ID] != "" {
		t.Fatalf("customer following the default = %v, want no Reviewed", got)
	}
	rec = f.as(f.owner, "owner", "PUT", "/api/org/settings", map[string]any{"domain_portal_human": true})
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := setupIDs(f.setups(f.req2)); got[human.ID] != "human" {
		t.Fatalf("customer after the domain allows human = %v, want Reviewed", got)
	}
	setRights(f.req2, false)
	if got := setupIDs(f.setups(f.req2)); got[human.ID] != "" {
		t.Fatalf("customer with own false = %v, want no Reviewed", got)
	}
}

// A customer reads the workflow of their own human request with the staff's
// names only: no email, no reason a step sent the job back, no record of who
// sent the task to a vendor or how a vendor answered it. A manager reads all
// of it.
func TestIntegrationPortalCustomerStepsHideStaffDetails(t *testing.T) {
	f := newFixture(t)
	human := f.humanTemplate("Reviewed")
	f.enable(map[string]any{"org_setups": []map[string]any{
		{"template_id": f.template, "label": "Machine", "is_default": true},
		{"template_id": human.ID, "label": "Reviewed"},
	}})
	rec := f.as(f.owner, "owner", "PUT", path("/api/members/%d/portal-rights", f.req), map[string]any{"human": true})
	testutil.AssertStatus(t, rec, http.StatusOK)
	rec = f.upload("Hello world.", []string{"fr"}, human.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	id := decodeRequest(t, rec).ID
	f.run()
	r := f.editorRefs(id, "fr")

	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE users SET name = 'Pat Manager' WHERE id = $1`, f.pm); err != nil {
		t.Fatal(err)
	}
	tag, err := f.pool.Exec(ctx, `
		UPDATE job_step_assignments
		SET assigned_to = $2, rejection_reason = 'Terminology is off',
		    vendor_answer = 'declined', vendor_sent_at = now(), vendor_sent_by = $2,
		    vendor_declined_by = $3, vendor_decline_reason = 'Too busy this week',
		    handoff_note = 'Check the glossary first'
		WHERE job_id = $1`, r.job, f.pm, f.other)
	if err != nil {
		t.Fatal(err)
	}
	if tag.RowsAffected() != 1 {
		t.Fatalf("human steps = %d, want 1", tag.RowsAffected())
	}

	secrets := []string{"pm@portal.test", "Terminology is off", "Too busy this week", "Elsewhere", `"vendor_answer":"declined"`, "Check the glossary first"}
	reads := []string{
		path("/api/jobs/%d/workflow/steps", r.job),
		path("/api/jobs/%d", r.job),
		path("/api/projects/%d/jobs", id),
	}
	for _, p := range reads {
		rec := f.as(f.pm, "project_manager", "GET", p, nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		if p == reads[0] {
			for _, s := range secrets {
				if !strings.Contains(rec.Body.String(), s) {
					t.Fatalf("manager %s lacks %q: %s", p, s, rec.Body.String())
				}
			}
		}

		rec = f.asReq("GET", p, nil)
		testutil.AssertStatus(t, rec, http.StatusOK)
		body := rec.Body.String()
		for _, s := range secrets {
			if strings.Contains(body, s) {
				t.Errorf("customer %s shows %q: %s", p, s, body)
			}
		}
	}

	rec = f.asReq("GET", reads[0], nil)
	var steps struct {
		Data []struct {
			AssigneeName *string `json:"assignee_name"`
			VendorSentBy *int64  `json:"vendor_sent_by"`
		}
	}
	testutil.DecodeJSON(t, rec, &steps)
	if len(steps.Data) != 1 || steps.Data[0].AssigneeName == nil || *steps.Data[0].AssigneeName != "Pat Manager" {
		t.Fatalf("customer steps = %+v, want the assignee named", steps.Data)
	}
	if steps.Data[0].VendorSentBy != nil {
		t.Errorf("customer steps show who sent the task to a vendor: %d", *steps.Data[0].VendorSentBy)
	}
}
