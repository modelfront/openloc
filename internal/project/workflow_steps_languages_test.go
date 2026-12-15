package project_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// langFixture is a project translated into German and French, with a manager
// who edits its workflow and uploads its files.
type langFixture struct {
	t        *testing.T
	q        db.Querier
	router   http.Handler
	enq      *testutil.RecordingEnqueuer
	tenantID int64
	pmID     int64
	pid      int64
	defs     map[string]int64
}

func newLangFixture(t *testing.T, name string) (*langFixture, func()) {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	enq := &testutil.RecordingEnqueuer{}
	router := apptest.NewTestRouterWithEnqueuer(pool, enq)
	tenant := testutil.SeedTenant(t, q, name)
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@"+strings.ToLower(name)+".test", "pass", "project_manager")
	f := &langFixture{t: t, q: q, router: router, enq: enq, tenantID: tenant.ID, pmID: pm.ID, defs: map[string]int64{}}
	for _, n := range []string{"Translation", "Review", "Extra review"} {
		f.defs[n] = testutil.SeedStepDefinition(t, q, tenant.ID, n, "human", "", nil).ID
	}
	// No pre-translation on upload: nothing runs on a new job by itself.
	f.pid = createProjectWithBody(t, q, router, map[string]any{
		"name": name, "source_language": "en", "target_languages": []string{"de", "fr"},
		"settings": map[string]any{"tm_on_upload": false, "mt_on_upload": false},
	}, pm.ID, tenant.ID)
	return f, cleanup
}

// step is one position of a workflow-steps body: a library step that runs for
// all languages, or with scope "only" / "except" for langs.
func (f *langFixture) step(name, scope string, langs ...string) map[string]any {
	m := map[string]any{"step_definition_id": f.defs[name]}
	if scope != "" {
		m["language_scope"] = scope
		m["scope_languages"] = langs
	}
	return m
}

func (f *langFixture) put(steps ...map[string]any) (int, string) {
	f.t.Helper()
	rec := testutil.DoRequest(f.t, f.router, "PUT", fmt.Sprintf("/api/projects/%d/workflow-steps", f.pid), map[string]any{"steps": steps}, f.pmID, f.tenantID)
	return rec.Code, rec.Body.String()
}

func (f *langFixture) mustPut(steps ...map[string]any) {
	f.t.Helper()
	if code, body := f.put(steps...); code != http.StatusOK {
		f.t.Fatalf("PUT workflow-steps: want 200, got %d %s", code, body)
	}
}

// effects returns the sentences the save preview answers for steps.
func (f *langFixture) effects(steps ...map[string]any) []string {
	f.t.Helper()
	rec := testutil.DoRequest(f.t, f.router, "POST", fmt.Sprintf("/api/projects/%d/workflow-steps/preview", f.pid), map[string]any{"steps": steps}, f.pmID, f.tenantID)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
	return testutil.DecodeData[struct {
		Effects []string `json:"effects"`
	}](f.t, rec).Effects
}

// upload adds a file and returns its jobs by target language.
func (f *langFixture) upload(filename string) map[string]int64 {
	f.t.Helper()
	rec := testutil.DoMultipartUpload(f.t, f.router, fmt.Sprintf("/api/projects/%d/files", f.pid), filename, []byte("Hello world."), nil, f.pmID, f.tenantID, "")
	testutil.AssertStatus(f.t, rec, http.StatusCreated)
	jobs, err := f.q.ListJobsByProject(context.Background(), f.pid)
	if err != nil {
		f.t.Fatalf("ListJobsByProject: %v", err)
	}
	out := map[string]int64{}
	for _, j := range jobs {
		if j.FileName == filename {
			out[j.TargetLanguage] = j.ID
		}
	}
	if len(out) != 2 {
		f.t.Fatalf("upload %s: want a de and a fr job, got %v", filename, out)
	}
	return out
}

// tasks returns a job's tasks in step order as "Step:status".
func (f *langFixture) tasks(jobID int64) string {
	f.t.Helper()
	rows, err := f.q.ListJobStepAssignments(context.Background(), jobID)
	if err != nil {
		f.t.Fatalf("ListJobStepAssignments: %v", err)
	}
	parts := make([]string, len(rows))
	for i, r := range rows {
		parts[i] = r.StepName + ":" + r.Status
	}
	return strings.Join(parts, " ")
}

func (f *langFixture) wantTasks(jobID int64, want string) {
	f.t.Helper()
	if got := f.tasks(jobID); got != want {
		f.t.Errorf("job %d tasks = %q, want %q", jobID, got, want)
	}
}

// advance completes the job's current step and reports whether that finished
// its workflow.
func (f *langFixture) advance(jobID int64) bool {
	f.t.Helper()
	rec := testutil.DoRequest(f.t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", jobID), nil, f.pmID, f.tenantID)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
	return testutil.DecodeData[struct {
		Status string `json:"status"`
	}](f.t, rec).Status == "workflow_completed"
}

// jobStep returns the current step of each job as the project's job list
// shows it.
type listedStep struct {
	StepName    string `json:"step_name"`
	IsFirstStep bool   `json:"is_first_step"`
	IsLastStep  bool   `json:"is_last_step"`
}

func (f *langFixture) listedSteps() map[int64]listedStep {
	f.t.Helper()
	rec := testutil.DoRequest(f.t, f.router, "GET", fmt.Sprintf("/api/projects/%d/jobs", f.pid), nil, f.pmID, f.tenantID)
	testutil.AssertStatus(f.t, rec, http.StatusOK)
	out := map[int64]listedStep{}
	for _, j := range testutil.DecodeData[[]struct {
		ID           int64       `json:"id"`
		WorkflowStep *listedStep `json:"workflow_step"`
	}](f.t, rec) {
		if j.WorkflowStep != nil {
			out[j.ID] = *j.WorkflowStep
		}
	}
	return out
}

func hasEffect(effects []string, want string) bool {
	for _, e := range effects {
		if e == want {
			return true
		}
	}
	return false
}

// A step runs only for the languages its scope names: an uploaded file's job
// gets a task for a step only when the step runs for its language, starts on
// the first of its own steps, and finishes after the last of them.
//
// Anti-tautology: drop the StepRunsFor check from assignWorkflowSteps and the
// de job gets all three tasks, starting on "Extra review".
func TestIntegrationWorkflowSteps_LanguageScopeShapesNewJobs(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeNew")
	defer cleanup()

	// French gets a step before and none after; German skips the first one
	// and stops after Translation.
	f.mustPut(f.step("Extra review", "only", "fr"), f.step("Translation", ""), f.step("Review", "except", "de"))
	jobs := f.upload("a.txt")

	f.wantTasks(jobs["fr"], "Extra review:in_progress Translation:pending Review:pending")
	f.wantTasks(jobs["de"], "Translation:in_progress")

	// The job list names each job's own first and last step.
	listed := f.listedSteps()
	if s := listed[jobs["de"]]; s.StepName != "Translation" || !s.IsFirstStep || !s.IsLastStep {
		t.Errorf("de job step = %+v, want Translation as its first and last step", s)
	}
	if s := listed[jobs["fr"]]; s.StepName != "Extra review" || !s.IsFirstStep || s.IsLastStep {
		t.Errorf("fr job step = %+v, want Extra review as its first, not last, step", s)
	}

	// German finishes its workflow on its only step; French moves on.
	if !f.advance(jobs["de"]) {
		t.Error("de job: completing Translation should finish its workflow")
	}
	if f.advance(jobs["fr"]) {
		t.Error("fr job: completing Extra review must not finish its workflow")
	}
	f.wantTasks(jobs["fr"], "Extra review:completed Translation:in_progress Review:pending")
	if s := f.listedSteps()[jobs["fr"]]; s.StepName != "Translation" || s.IsFirstStep || s.IsLastStep {
		t.Errorf("fr job step = %+v, want Translation as a middle step", s)
	}
}

// Changing which languages a step runs for reaches the open jobs: a job that
// has not got to the step follows the change, a job that reached it keeps its
// task, and a job that is past it does not get it. The save preview says so.
//
// Anti-tautology: drop the rescoped steps from syncJobTasks and every
// wantTasks after an edit shows the tasks as they were before it.
func TestIntegrationWorkflowSteps_LanguageScopeEditReachesOpenJobs(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeEdit")
	defer cleanup()

	f.mustPut(f.step("Translation", ""), f.step("Extra review", ""), f.step("Review", ""))
	jobs := f.upload("a.txt")
	f.wantTasks(jobs["de"], "Translation:in_progress Extra review:pending Review:pending")

	// Turned off for German before its job gets there: the waiting task goes.
	offForDE := []map[string]any{f.step("Translation", ""), f.step("Extra review", "except", "de"), f.step("Review", "")}
	if e := f.effects(offForDE...); !hasEffect(e, "1 job no longer gets “Extra review”.") {
		t.Errorf("preview effects = %q, want the job that loses the step", e)
	}
	f.mustPut(offForDE...)
	f.wantTasks(jobs["de"], "Translation:in_progress Review:pending")
	f.wantTasks(jobs["fr"], "Translation:in_progress Extra review:pending Review:pending")

	// Turned on again while it is still ahead of the German job: it is back.
	onForAll := []map[string]any{f.step("Translation", ""), f.step("Extra review", ""), f.step("Review", "")}
	if e := f.effects(onForAll...); !hasEffect(e, "1 job gets “Extra review”.") {
		t.Errorf("preview effects = %q, want the job that gets the step", e)
	}
	f.mustPut(onForAll...)
	f.wantTasks(jobs["de"], "Translation:in_progress Extra review:pending Review:pending")

	// The French job reaches the step; turning it off for French leaves that
	// task where it is.
	f.advance(jobs["fr"])
	offForFR := []map[string]any{f.step("Translation", ""), f.step("Extra review", "except", "fr"), f.step("Review", "")}
	if e := f.effects(offForFR...); !hasEffect(e, "1 job has already reached “Extra review” and keeps it.") {
		t.Errorf("preview effects = %q, want the job that keeps the step", e)
	}
	f.mustPut(offForFR...)
	f.wantTasks(jobs["fr"], "Translation:completed Extra review:in_progress Review:pending")

	// The German job skips the step and goes past it; turning the step on for
	// German again does not send the job back.
	f.mustPut(offForDE...)
	f.advance(jobs["de"])
	f.wantTasks(jobs["de"], "Translation:completed Review:in_progress")
	if e := f.effects(onForAll...); !hasEffect(e, "1 job is already past “Extra review” and does not get it.") {
		t.Errorf("preview effects = %q, want the job that is past the step", e)
	}
	f.mustPut(onForAll...)
	f.wantTasks(jobs["de"], "Translation:completed Review:in_progress")

	// A file added now follows the steps as they are.
	later := f.upload("b.txt")
	f.wantTasks(later["de"], "Translation:in_progress Extra review:pending Review:pending")
}

// A waiting task that joined a filtered view has its work in the view's tasks:
// turning its step off for its language keeps it, the save preview says why,
// and the view keeps its members (a member row goes with its task).
//
// Anti-tautology: without in_view in ListOpenJobTasksForProfile the preview
// says the job no longer gets the step; without the task_view_members guard
// in DeleteWaitingJobStepAssignments the direct delete below removes the task.
func TestIntegrationWorkflowSteps_LanguageScopeKeepsTaskInView(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeView")
	defer cleanup()
	ctx := context.Background()

	f.mustPut(f.step("Translation", ""), f.step("Extra review", ""), f.step("Review", ""))
	jobs := f.upload("a.txt")
	rows, err := f.q.ListJobStepAssignments(ctx, jobs["de"])
	if err != nil {
		t.Fatalf("ListJobStepAssignments: %v", err)
	}
	var waiting int64
	for _, r := range rows {
		if r.StepName == "Extra review" {
			waiting = r.ID
		}
	}
	rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/views", f.pid), map[string]any{
		"task_ids": []int64{waiting}, "tasks": []map[string]any{{"kind": "repetitions"}}, "rest": map[string]any{},
	}, f.pmID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusCreated)

	offForDE := []map[string]any{f.step("Translation", ""), f.step("Extra review", "except", "de"), f.step("Review", "")}
	if e := f.effects(offForDE...); !hasEffect(e, "1 job keeps “Extra review”: its task is in a view.") {
		t.Errorf("preview effects = %q, want the job whose task is in a view to keep it", e)
	}
	f.mustPut(offForDE...)
	f.wantTasks(jobs["de"], "Translation:in_progress Extra review:pending Review:pending")
	f.wantTasks(jobs["fr"], "Translation:in_progress Extra review:pending Review:pending")

	// The delete itself refuses a task in a view, whoever asks.
	n, err := f.q.DeleteWaitingJobStepAssignments(ctx, []int64{waiting})
	if err != nil {
		t.Fatalf("DeleteWaitingJobStepAssignments: %v", err)
	}
	if n != 0 {
		t.Errorf("deleted %d tasks in a view, want 0", n)
	}
	f.wantTasks(jobs["de"], "Translation:in_progress Extra review:pending Review:pending")
}

// A job that finished every one of its steps starts a later step at once when
// that step is turned on for its language, like a step added at the end.
func TestIntegrationWorkflowSteps_LanguageScopeStartsStepOnFinishedJob(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeDone")
	defer cleanup()
	ctx := context.Background()

	f.mustPut(f.step("Translation", ""), f.step("Extra review", "only", "fr"))
	jobs := f.upload("a.txt")
	f.wantTasks(jobs["de"], "Translation:in_progress")
	if !f.advance(jobs["de"]) {
		t.Fatal("precondition: the de job finishes its workflow after Translation")
	}

	f.mustPut(f.step("Translation", ""), f.step("Extra review", ""))
	f.wantTasks(jobs["de"], "Translation:completed Extra review:in_progress")
	job, err := f.q.GetJob(ctx, jobs["de"])
	if err != nil {
		t.Fatal(err)
	}
	if job.CurrentStepID == nil {
		t.Error("the de job should sit on the step that was turned on for it")
	}
	f.wantTasks(jobs["fr"], "Translation:in_progress Extra review:pending")
}

// The scope is checked on the server: a known mode, target languages of the
// project, at least one step left for every target language, and at least one
// target language left for every step.
func TestIntegrationWorkflowSteps_LanguageScopeValidation(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeBad")
	defer cleanup()

	cases := []struct {
		name  string
		steps []map[string]any
		want  string
	}{
		{"unknown mode", []map[string]any{f.step("Translation", "some", "fr")}, "language_scope must be"},
		{"only with no language", []map[string]any{f.step("Translation", ""), f.step("Review", "only")}, "pick at least one target language"},
		{"not a target language", []map[string]any{f.step("Translation", ""), f.step("Review", "only", "ja")}, "not one of this project's target languages"},
		{"language listed twice", []map[string]any{f.step("Translation", ""), f.step("Review", "except", "fr", "FR")}, "listed twice"},
		{"a language left with no step", []map[string]any{f.step("Translation", "only", "fr"), f.step("Review", "except", "de")}, "no step runs for target language"},
		{"a step left with no language", []map[string]any{f.step("Translation", ""), f.step("Review", "except", "de", "fr")}, "skips every target language"},
	}
	for _, tc := range cases {
		code, body := f.put(tc.steps...)
		if code != http.StatusBadRequest || !strings.Contains(body, tc.want) {
			t.Errorf("%s: want 400 with %q, got %d %s", tc.name, tc.want, code, body)
		}
	}

	// "except" with no language is every language, stored as "all".
	f.mustPut(f.step("Translation", ""), f.step("Review", "except"))
	project, err := f.q.GetProject(context.Background(), db.GetProjectParams{ID: f.pid, TenantID: f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	steps, err := f.q.ListSettingsWorkflowSteps(context.Background(), project.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[1].LanguageScope != "all" || len(steps[1].ScopeLanguages) != 0 {
		t.Errorf("stored scope = %q %v, want all with no languages", steps[1].LanguageScope, steps[1].ScopeLanguages)
	}
}

// The first step of a job is the first step that runs for its language, and
// the server's own rules follow it: Apply TM is allowed there, the clear
// window starts there, and the job reads it as its first step.
//
// Anti-tautology: compare the task's order with 0 in taskedit's inFirstStep,
// or read the clear window from the project's steps, and the German job is
// skipped by Apply TM and refused by Clear.
func TestIntegrationWorkflowSteps_LanguageScopeFirstStepIsTheJobsOwn(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeFirst")
	defer cleanup()

	f.mustPut(f.step("Extra review", "only", "fr"), f.step("Translation", ""), f.step("Review", ""))
	jobs := f.upload("a.txt")
	f.wantTasks(jobs["de"], "Translation:in_progress Review:pending")

	isFirstStep := func(jobID int64) bool {
		t.Helper()
		rec := testutil.DoRequest(t, f.router, "GET", fmt.Sprintf("/api/jobs/%d", jobID), nil, f.pmID, f.tenantID)
		testutil.AssertStatus(t, rec, http.StatusOK)
		job := testutil.DecodeData[struct {
			WorkflowStep *listedStep `json:"workflow_step"`
		}](t, rec)
		if job.WorkflowStep == nil {
			t.Fatalf("job %d has no workflow step", jobID)
		}
		return job.WorkflowStep.IsFirstStep
	}
	applyTM := func(jobID int64) (queued, skipped int) {
		t.Helper()
		rec := testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/pretranslate", f.pid),
			map[string]any{"job_ids": []int64{jobID}, "phase": "tm"}, f.pmID, f.tenantID)
		// 202 when a job was queued, 200 when every job was skipped.
		if rec.Code != http.StatusAccepted && rec.Code != http.StatusOK {
			t.Fatalf("Apply TM: status %d: %s", rec.Code, rec.Body.String())
		}
		var res struct {
			Queued  int `json:"queued"`
			Skipped int `json:"skipped"`
		}
		testutil.DecodeJSON(t, rec, &res)
		return res.Queued, res.Skipped
	}
	clear := func(jobID int64) int {
		t.Helper()
		return testutil.DoRequest(t, f.router, "POST", fmt.Sprintf("/api/jobs/%d/clear-translations", jobID),
			map[string]string{"scope": "all"}, f.pmID, f.tenantID).Code
	}

	// German: Translation is the project's second step and this job's first.
	if !isFirstStep(jobs["de"]) {
		t.Error("de job: Translation should read as its first step")
	}
	if code := clear(jobs["de"]); code != http.StatusOK {
		t.Errorf("de job: clear on its first step = %d, want 200", code)
	}
	if queued, skipped := applyTM(jobs["de"]); queued != 1 || skipped != 0 {
		t.Errorf("de job: Apply TM on its first step queued %d, skipped %d; want it queued", queued, skipped)
	}

	// French: the same step is its second, after Extra review.
	f.advance(jobs["fr"])
	f.wantTasks(jobs["fr"], "Extra review:completed Translation:in_progress Review:pending")
	if isFirstStep(jobs["fr"]) {
		t.Error("fr job: Translation must not read as its first step")
	}
	if code := clear(jobs["fr"]); code != http.StatusForbidden {
		t.Errorf("fr job: clear past its first human step = %d, want 403", code)
	}
	if queued, skipped := applyTM(jobs["fr"]); queued != 0 || skipped != 1 {
		t.Errorf("fr job: Apply TM past its first step queued %d, skipped %d; want it skipped", queued, skipped)
	}
}

// On upload, the AI run starts for the jobs whose own first step runs AI, and
// only for them.
func TestIntegrationWorkflowSteps_LanguageScopeQueuesAIStepPerJob(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeAI")
	defer cleanup()
	ctx := context.Background()

	engine, err := f.q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: f.tenantID, Name: "APE", Purpose: "qe_ape"})
	if err != nil {
		t.Fatal(err)
	}
	aiRouterID := testutil.SeedRouterForEngine(t, f.q, f.tenantID, engine.ID)
	f.defs["AI review"] = testutil.SeedStepDefinition(t, f.q, f.tenantID, "AI review", "hybrid", "", &aiRouterID).ID

	f.mustPut(f.step("AI review", "only", "fr"), f.step("Translation", ""))
	jobs := f.upload("a.txt")
	f.wantTasks(jobs["fr"], "AI review:in_progress Translation:pending")
	f.wantTasks(jobs["de"], "Translation:in_progress")

	var queued []int64
	for _, c := range f.enq.AISteps {
		queued = append(queued, c.JobID)
	}
	if len(queued) != 1 || queued[0] != jobs["fr"] {
		t.Errorf("AI step queued for jobs %v, want only the fr job %d (de is %d)", queued, jobs["fr"], jobs["de"])
	}
}

// A template's steps and a draft's steps run for all languages: a template
// stores none, and a draft refuses one, because its target languages still
// change and the New project form has no control for it.
func TestIntegrationWorkflowSteps_LanguageScopeIsForCreatedProjectsOnly(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeOnly")
	defer cleanup()
	ctx := context.Background()

	tmpl := testutil.SeedTemplate(t, f.q, f.tenantID, "Scoped template")
	rec := testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/templates/%d/workflow-steps", tmpl.ID),
		map[string]any{"steps": []map[string]any{f.step("Translation", ""), f.step("Review", "only", "fr")}}, f.pmID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	steps, err := f.q.ListSettingsWorkflowSteps(ctx, tmpl.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	if len(steps) != 2 || steps[1].LanguageScope != "all" || len(steps[1].ScopeLanguages) != 0 {
		t.Errorf("template step scope = %q %v, want all with no languages", steps[1].LanguageScope, steps[1].ScopeLanguages)
	}

	draft := createProjectWithBody(t, f.q, f.router, map[string]any{
		"name": "Scoped draft", "status": "draft", "source_language": "en", "target_languages": []string{"de", "fr"},
	}, f.pmID, f.tenantID)
	rec = testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/projects/%d/workflow-steps", draft),
		map[string]any{"steps": []map[string]any{f.step("Translation", ""), f.step("Review", "only", "fr")}}, f.pmID, f.tenantID)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "after the project is created") {
		t.Errorf("a scope on a draft: want 400 saying when it is set, got %d %s", rec.Code, rec.Body.String())
	}
	// The same steps for all languages are fine on a draft.
	rec = testutil.DoRequest(t, f.router, "PUT", fmt.Sprintf("/api/projects/%d/workflow-steps", draft),
		map[string]any{"steps": []map[string]any{f.step("Translation", ""), f.step("Review", "")}}, f.pmID, f.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
}

// A step that open jobs get later arrives on each job with the step's default
// vendor and the deadline of the job's own language, whatever the number of
// jobs written at once.
//
// Anti-tautology: drop the vendor or the deadline array from the insert in
// syncJobTasks and the new tasks carry neither.
func TestIntegrationWorkflowSteps_LanguageScopeNewTasksCarryVendorAndDeadline(t *testing.T) {
	f, cleanup := newLangFixture(t, "LangScopeCols")
	defer cleanup()
	ctx := context.Background()
	vendor := testutil.SeedVendorTenant(t, f.q, f.tenantID, "LangScopeCols Vendor")

	f.mustPut(f.step("Translation", ""))
	jobs := f.upload("a.txt")

	stepDue := time.Date(2027, 6, 1, 17, 0, 0, 0, time.UTC)
	deDue := time.Date(2027, 5, 20, 9, 0, 0, 0, time.UTC)
	review := f.step("Review", "")
	review["default_vendor_tenant_id"] = vendor.ID
	review["deadline"] = stepDue.Format(time.RFC3339)
	review["language_deadlines"] = []map[string]any{{"target_language": "de", "deadline": deDue.Format(time.RFC3339)}}
	f.mustPut(f.step("Translation", ""), review, f.step("Extra review", ""))

	for lang, wantDue := range map[string]time.Time{"de": deDue, "fr": stepDue} {
		rows, err := f.q.ListJobStepAssignments(ctx, jobs[lang])
		if err != nil || len(rows) != 3 {
			t.Fatalf("%s job tasks: %+v (err=%v)", lang, rows, err)
		}
		rev, extra := rows[1], rows[2]
		if rev.StepName != "Review" || rev.Status != "pending" || rev.VendorTenantID == nil || *rev.VendorTenantID != vendor.ID || rev.AssignedTo != nil {
			t.Errorf("%s job: Review task = %+v, want it waiting in the vendor's queue with nobody on it", lang, rev)
		}
		if !rev.Deadline.Valid || !rev.Deadline.Time.Equal(wantDue) {
			t.Errorf("%s job: Review deadline = %v, want %v", lang, rev.Deadline, wantDue)
		}
		// A step with no default and no date: nobody, no vendor, no deadline.
		if extra.StepName != "Extra review" || extra.VendorTenantID != nil || extra.AssignedTo != nil || extra.Deadline.Valid {
			t.Errorf("%s job: Extra review task = %+v, want nobody, no vendor and no deadline", lang, extra)
		}
	}
}
