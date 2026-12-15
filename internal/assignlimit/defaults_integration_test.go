package assignlimit_test

import (
	"context"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// stepsBody keeps the project's two steps, with a default on Review.
func stepsBody(translation, review int64, reviewDefault map[string]any) map[string]any {
	r := map[string]any{"existing_step_id": review}
	for k, v := range reviewDefault {
		r[k] = v
	}
	return map[string]any{"steps": []map[string]any{{"existing_step_id": translation}, r}}
}

// The workflow steps editor refuses a default person or vendor org whose
// step list refuses the step; a default the step already had stays.
func TestIntegrationLimits_EditorRefusesDefault(t *testing.T) {
	f := newFx(t)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, stepsBody(f.webTranslationStep, f.webReviewStep, map[string]any{"default_assignee": f.anna.ID})), 200)

	f.setMember(t, f.anna, []int64{f.translationDef.ID}, nil)
	// The same default again: it was there before the limit.
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, stepsBody(f.webTranslationStep, f.webReviewStep, map[string]any{"default_assignee": f.anna.ID})), 200)

	f.setMember(t, f.pm, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.asOwner(t, "PUT", path, stepsBody(f.webTranslationStep, f.webReviewStep, map[string]any{"default_assignee": f.pm.ID})),
		"step 2", "may not take Review", "Review is not among the allowed steps")

	f.setVendor(t, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.asOwner(t, "PUT", path, stepsBody(f.webTranslationStep, f.webReviewStep, map[string]any{"default_vendor_tenant_id": f.vendor.ID})),
		"step 2", "Vendor One may not take Review")

	// The library refuses the same default.
	wantRefused(t, f.asOwner(t, "POST", "/api/workflows", map[string]any{"name": "Limited", "steps": []map[string]any{
		{"step_definition_id": f.translationDef.ID}, {"step_definition_id": f.reviewDef.ID, "default_assignee": f.pm.ID},
	}}), "step 2", "Review is not among the allowed steps")
}

// The editor sends each library row by its step_definition_id, never its
// existing_step_id: a re-save that keeps a row's step and default passes
// even after the default's limits changed.
func TestIntegrationLimits_EditorKeepsUnchangedDefault(t *testing.T) {
	f := newFx(t)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	body := func(def map[string]any) map[string]any {
		review := map[string]any{"step_definition_id": f.reviewDef.ID}
		for k, v := range def {
			review[k] = v
		}
		return map[string]any{"steps": []map[string]any{{"step_definition_id": f.translationDef.ID}, review}}
	}
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, body(map[string]any{"default_assignee": f.anna.ID})), 200)
	f.setMember(t, f.anna, []int64{f.translationDef.ID}, nil)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, body(map[string]any{"default_assignee": f.anna.ID})), 200)

	// A step added above the row moves it; its default is still the one it had.
	signOff := testutil.SeedStepDefinition(t, f.q, f.client.ID, "Sign-off", "human", "", nil)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": f.translationDef.ID}, {"step_definition_id": signOff.ID},
		{"step_definition_id": f.reviewDef.ID, "default_assignee": f.anna.ID},
	}}), 200)

	// A second copy of the step does not inherit the kept default: it is new.
	wantRefused(t, f.asOwner(t, "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": f.translationDef.ID}, {"step_definition_id": signOff.ID},
		{"step_definition_id": f.reviewDef.ID, "default_assignee": f.anna.ID},
		{"step_definition_id": f.reviewDef.ID, "default_assignee": f.anna.ID},
	}}), "step 4", "Review is not among the allowed steps")

	// A new default the limits refuse is still refused, sent the same way.
	f.setMember(t, f.pm, []int64{f.translationDef.ID}, nil)
	wantRefused(t, f.asOwner(t, "PUT", path, body(map[string]any{"default_assignee": f.pm.ID})), "step 2", "Review is not among the allowed steps")
}

// setDefault gives a project's workflow step a default person.
func (f *fx) setDefault(t *testing.T, stepID, userID int64) {
	t.Helper()
	f.exec(t, `UPDATE workflow_steps SET default_assignee = $1 WHERE id = $2`, userID, stepID)
}

// On advance, a default the project's domain refuses starts nothing: the
// next step waits with nobody. Where the limits allow it, the default takes
// the step.
func TestIntegrationLimits_AdvanceSkipsRefusedDefault(t *testing.T) {
	f := newFx(t)
	f.setMember(t, f.anna, nil, []int64{f.legal})
	f.setDefault(t, f.webReviewStep, f.anna.ID)
	f.setDefault(t, f.manualReviewStep, f.bob.ID)
	testutil.SeedLanguagePair(t, f.q, f.client.ID, f.bob.ID, "en", "de")

	testutil.AssertStatus(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.webJob.ID), map[string]any{}), 200)
	if u, v := f.holder(t, f.webReview); u != 0 || v != 0 {
		t.Fatalf("Technology Review started with %d/%d, want nobody", u, v)
	}
	testutil.AssertStatus(t, f.asOwner(t, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.manualJob.ID), map[string]any{}), 200)
	if u, _ := f.holder(t, f.manualReview); u != f.bob.ID {
		t.Fatalf("Manual Review started with %d, want bob", u)
	}
}

// On upload, a default the job's pair refuses counts as no default: the
// de job's Review goes to Anna, the fr job's waits with nobody.
func TestIntegrationLimits_UploadSkipsRefusedDefault(t *testing.T) {
	f := newFx(t)
	ctx := context.Background()
	p := testutil.SeedProject(t, f.q, f.client.ID, "Brochure", "en", []string{"de", "fr"})
	var review int64
	for i, def := range []db.StepDefinition{f.translationDef, f.reviewDef} {
		var who *int64
		if i == 1 {
			who = &f.anna.ID
		}
		ws, err := f.q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
			SettingsProfileID: p.SettingsProfileID, Name: def.Name, StepOrder: int32(i),
			RoleRequired: "linguist", StepType: "human", DefaultAssignee: who, StepDefinitionID: &def.ID,
		})
		if err != nil {
			t.Fatal(err)
		}
		review = ws.ID
	}
	rec := testutil.DoFileUpload(t, f.router, fmt.Sprintf("/api/projects/%d/files", p.ID),
		"brochure.json", "application/json", `{"greeting": "Hello"}`, f.owner.ID, f.client.ID)
	testutil.AssertStatus(t, rec, 201)

	got := map[string]*int64{}
	rows, err := f.pool.Query(ctx, `SELECT j.target_language, jsa.assigned_to FROM job_step_assignments jsa
		JOIN jobs j ON j.id = jsa.job_id WHERE jsa.workflow_step_id = $1`, review)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var lang string
		var who *int64
		if err := rows.Scan(&lang, &who); err != nil {
			t.Fatal(err)
		}
		got[lang] = who
	}
	if len(got) != 2 || got["de"] == nil || *got["de"] != f.anna.ID || got["fr"] != nil {
		t.Fatalf("Review per language: de=%v fr=%v", got["de"], got["fr"])
	}
}

// A default change moves a step's open tasks only where the new default's
// limits allow; the others stay where they were.
func TestIntegrationLimits_PropagationSkipsRefusedTasks(t *testing.T) {
	f := newFx(t)
	file := testutil.SeedFile(t, f.q, f.website.ID, "website-fr.txt", db.FileFormatTxt)
	frJob := testutil.SeedJob(t, f.q, file.ID, "fr")
	testutil.AssignStep(t, f.q, frJob.ID, f.webTranslationStep, testutil.WorkflowStepSpec{Assignee: &f.owner.ID, Status: "in_progress"})
	frReview := testutil.AssignStep(t, f.q, frJob.ID, f.webReviewStep, testutil.WorkflowStepSpec{Assignee: &f.pm.ID})

	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, stepsBody(f.webTranslationStep, f.webReviewStep, map[string]any{"default_assignee": f.anna.ID})), 200)
	if u, _ := f.holder(t, f.webReview); u != f.anna.ID {
		t.Fatalf("de Review with %d, want anna", u)
	}
	if u, _ := f.holder(t, frReview); u != f.pm.ID {
		t.Fatalf("fr Review moved to %d; anna has no en→fr", u)
	}
}

// frJob adds an en→fr job to the Website project, with its Translation in
// progress (the owner) and its Review waiting with nobody. Anna has no en→fr.
func (f *fx) frJob(t *testing.T) (db.Job, int64) {
	t.Helper()
	file := testutil.SeedFile(t, f.q, f.website.ID, "website-fr-"+t.Name()+".txt", db.FileFormatTxt)
	job := testutil.SeedJob(t, f.q, file.ID, "fr")
	testutil.AssignStep(t, f.q, job.ID, f.webTranslationStep, testutil.WorkflowStepSpec{Assignee: &f.owner.ID, Status: "in_progress"})
	review := testutil.AssignStep(t, f.q, job.ID, f.webReviewStep, testutil.WorkflowStepSpec{})
	return job, review
}

// taskOf is the task a job has for a workflow step, and who holds it.
func (f *fx) taskOf(t *testing.T, jobID, stepID int64) (int64, int64) {
	t.Helper()
	var id int64
	var who *int64
	if err := f.pool.QueryRow(context.Background(),
		`SELECT id, assigned_to FROM job_step_assignments WHERE job_id = $1 AND workflow_step_id = $2`, jobID, stepID).Scan(&id, &who); err != nil {
		t.Fatalf("task of job %d step %d: %v", jobID, stepID, err)
	}
	if who == nil {
		return id, 0
	}
	return id, *who
}

// A step appended with a default gives each running job its task: Anna gets
// the de job's, the fr job's waits with nobody.
func TestIntegrationLimits_AppendedStepSkipsRefusedDefault(t *testing.T) {
	f := newFx(t)
	frJob, _ := f.frJob(t)
	signOff := testutil.SeedStepDefinition(t, f.q, f.client.ID, "Sign-off", "human", "", nil)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": f.translationDef.ID}, {"step_definition_id": f.reviewDef.ID},
		{"step_definition_id": signOff.ID, "default_assignee": f.anna.ID},
	}}), 200)
	steps, err := f.q.ListSettingsWorkflowSteps(context.Background(), f.website.SettingsProfileID)
	if err != nil || len(steps) != 3 {
		t.Fatalf("steps after the append: %d (%v)", len(steps), err)
	}
	if _, who := f.taskOf(t, f.webJob.ID, steps[2].ID); who != f.anna.ID {
		t.Fatalf("de Sign-off with %d, want anna", who)
	}
	if _, who := f.taskOf(t, frJob.ID, steps[2].ID); who != 0 {
		t.Fatalf("fr Sign-off with %d; anna has no en→fr", who)
	}
}

// Another step put at a waiting position takes its default on the waiting
// tasks, except those the default may not take: they wait with nobody.
func TestIntegrationLimits_ReseedSkipsRefusedTasks(t *testing.T) {
	f := newFx(t)
	_, frReview := f.frJob(t)
	f.exec(t, `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = ANY($2)`, f.pm.ID, []int64{f.webReview, frReview})
	signOff := testutil.SeedStepDefinition(t, f.q, f.client.ID, "Sign-off", "human", "", nil)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, map[string]any{"steps": []map[string]any{
		{"step_definition_id": f.translationDef.ID},
		{"step_definition_id": signOff.ID, "default_assignee": f.anna.ID},
	}}), 200)
	if u, _ := f.holder(t, f.webReview); u != f.anna.ID {
		t.Fatalf("de waiting task with %d, want anna", u)
	}
	if u, v := f.holder(t, frReview); u != 0 || v != 0 {
		t.Fatalf("fr waiting task with %d/%d; anna has no en→fr, so nobody", u, v)
	}
}

// A step with no library definition keeps only its own default: another such
// step's default does not excuse it.
func TestIntegrationLimits_EditorStepsWithoutDefinition(t *testing.T) {
	f := newFx(t)
	f.exec(t, `UPDATE workflow_steps SET step_definition_id = NULL, default_assignee = $1 WHERE id = $2`, f.anna.ID, f.webTranslationStep)
	f.exec(t, `UPDATE workflow_steps SET step_definition_id = NULL WHERE id = $1`, f.webReviewStep)
	f.setMember(t, f.anna, []int64{f.reviewDef.ID}, nil)
	path := fmt.Sprintf("/api/projects/%d/workflow-steps", f.website.ID)
	body := func(review map[string]any) map[string]any {
		r := map[string]any{"existing_step_id": f.webReviewStep}
		for k, v := range review {
			r[k] = v
		}
		return map[string]any{"steps": []map[string]any{{"existing_step_id": f.webTranslationStep, "default_assignee": f.anna.ID}, r}}
	}
	// Translation keeps anna; Review taking her too is new.
	testutil.AssertStatus(t, f.asOwner(t, "PUT", path, body(nil)), 200)
	wantRefused(t, f.asOwner(t, "PUT", path, body(map[string]any{"default_assignee": f.anna.ID})), "step 2", "the step is not in the step library")

	// Naming the Translation row twice makes a second copy: it is new.
	twice := map[string]any{"existing_step_id": f.webTranslationStep, "default_assignee": f.anna.ID}
	wantRefused(t, f.asOwner(t, "PUT", path, map[string]any{"steps": []map[string]any{twice, twice}}), "step 2", "the step is not in the step library")
}
