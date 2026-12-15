package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// vendorFixture is a client with an in-house team and a vendor org, plus a
// second client with its own vendor, and one project (en→de) whose job has a
// Translation step (in progress) and a Review step.
type vendorFixture struct {
	pool   *pgxpool.Pool
	q      db.Querier
	router chi.Router

	client                      db.Tenant
	owner, inLinguist           db.User
	vendor                      db.Tenant
	vAdmin, vPM, vLing, vNoPair db.User
	vDisabled                   db.User
	otherClient, otherVendor    db.Tenant
	otherAdmin                  db.User
	project                     db.Project
	job                         db.Job
	translation, review         int64 // step assignment ids
	translationStep, reviewStep int64 // workflow step ids
}

// siblingVendor seeds a second vendor org of the fixture's client, with an
// admin, holding the in-progress Translation task of jobID: a vendor the
// client check alone does not keep out.
func (f vendorFixture) siblingVendor(t *testing.T, jobID int64) (db.Tenant, db.User) {
	t.Helper()
	v := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Three")
	admin := testutil.SeedUserWithRole(t, f.q, v.ID, "admin@three.test", "pw", "admin")
	task := testutil.AssignStep(t, f.q, jobID, f.translationStep, testutil.WorkflowStepSpec{Status: "in_progress"})
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, v.ID, task); err != nil {
		t.Fatal(err)
	}
	f.accepted(t, task)
	return v, admin
}

// accepted marks tasks already in a vendor's queue as accepted by it, as its
// manager's Accept does.
func (f vendorFixture) accepted(t *testing.T, ids ...int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_answer = 'accepted' WHERE id = ANY($1)`, ids); err != nil {
		t.Fatal(err)
	}
}

func newVendorFixture(t *testing.T) vendorFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	f := vendorFixture{pool: pool, q: q, router: apptest.NewTestRouter(pool)}

	f.client = testutil.SeedTenant(t, q, "Client Org")
	f.owner = testutil.SeedUserWithRole(t, q, f.client.ID, "owner@client.test", "pw", "owner")
	f.inLinguist = testutil.SeedUserWithRole(t, q, f.client.ID, "ling@client.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.client.ID, f.inLinguist.ID, "en", "de")

	f.vendor = testutil.SeedVendorTenant(t, q, f.client.ID, "Vendor One")
	f.vAdmin = testutil.SeedUserWithRole(t, q, f.vendor.ID, "admin@vendor.test", "pw", "admin")
	f.vPM = testutil.SeedUserWithRole(t, q, f.vendor.ID, "pm@vendor.test", "pw", "project_manager")
	f.vLing = testutil.SeedUserWithRole(t, q, f.vendor.ID, "secret-person@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.vendor.ID, f.vLing.ID, "en", "de")
	f.vNoPair = testutil.SeedUserWithRole(t, q, f.vendor.ID, "nopair@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.vendor.ID, f.vNoPair.ID, "en", "fr")
	f.vDisabled = testutil.SeedUserWithRole(t, q, f.vendor.ID, "disabled@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, f.vendor.ID, f.vDisabled.ID, "en", "de")
	if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now() WHERE user_id = $1`, f.vDisabled.ID); err != nil {
		t.Fatal(err)
	}

	f.otherClient = testutil.SeedTenant(t, q, "Other Client")
	f.otherVendor = testutil.SeedVendorTenant(t, q, f.otherClient.ID, "Vendor Two")
	f.otherAdmin = testutil.SeedUserWithRole(t, q, f.otherVendor.ID, "admin@two.test", "pw", "admin")

	f.project = testutil.SeedProject(t, q, f.client.ID, "Handbook", "en", []string{"de"})
	file := testutil.SeedFile(t, q, f.project.ID, "handbook.txt", db.FileFormatTxt)
	f.job = testutil.SeedJob(t, q, file.ID, "de")
	ids := testutil.SeedWorkflow(t, q, f.project.SettingsProfileID, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.inLinguist.ID, Status: "in_progress"},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human"},
	)
	f.translation, f.review = ids[0], ids[1]
	steps, err := q.ListSettingsWorkflowSteps(ctx, f.project.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	f.translationStep, f.reviewStep = steps[0].ID, steps[1].ID
	return f
}

func (f vendorFixture) as(t *testing.T, u db.User, tenant db.Tenant, role, method, path string, body any) *testRec {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, method, path, body, u.ID, tenant.ID, role)
	return &testRec{code: rec.Code, body: rec.Body.String()}
}

type testRec struct {
	code int
	body string
}

func (f vendorFixture) task(t *testing.T, id int64) db.JobStepAssignment {
	t.Helper()
	var a db.JobStepAssignment
	err := f.pool.QueryRow(context.Background(),
		`SELECT id, assigned_to, vendor_tenant_id, status FROM job_step_assignments WHERE id = $1`, id).
		Scan(&a.ID, &a.AssignedTo, &a.VendorTenantID, &a.Status)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func want(t *testing.T, label string, r *testRec, code int) {
	t.Helper()
	if r.code != code {
		t.Fatalf("%s: got %d, want %d: %s", label, r.code, code, r.body)
	}
}

// A client hands a task to its vendor; the vendor's manager gives it to
// one of its members, who then sees it. Nobody else may take part.
func TestIntegrationVendorQueueThenAssign(t *testing.T) {
	f := newVendorFixture(t)
	assign := fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation)

	for name, body := range map[string]any{
		"another client's vendor": map[string]any{"vendor_org_id": f.otherVendor.ID},
		"an ordinary org":         map[string]any{"vendor_org_id": f.otherClient.ID},
		"a person and a vendor":   map[string]any{"vendor_org_id": f.vendor.ID, "user_id": f.inLinguist.ID},
	} {
		want(t, name, f.as(t, f.owner, f.client, "owner", "POST", assign, body), http.StatusBadRequest)
	}
	want(t, "assign to vendor", f.as(t, f.owner, f.client, "owner", "POST", assign, map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	if a := f.task(t, f.translation); a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID || a.AssignedTo != nil {
		t.Fatalf("task after assign: vendor %v, person %v; want the vendor's queue", a.VendorTenantID, a.AssignedTo)
	}

	want(t, "the vendor accepts", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/accept", map[string]any{"task_ids": []int64{f.translation}}), http.StatusOK)
	queued := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/tasks?view=queued", nil)
	want(t, "vendor queue", queued, http.StatusOK)
	if !strings.Contains(queued.body, fmt.Sprintf(`"step_assignment_id":%d`, f.translation)) {
		t.Fatalf("the queue lacks the task: %s", queued.body)
	}
	// A linguist sees only their own tasks, whatever view they ask for.
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/vendor-work/tasks?view=queued", nil)
	want(t, "a linguist's queue", r, http.StatusOK)
	if !strings.Contains(r.body, `"data":[]`) {
		t.Fatalf("a linguist listed the queue: %s", r.body)
	}

	const toMember = "/api/vendor-work/tasks/assign"
	ids := []int64{f.translation}
	for name, id := range map[string]int64{
		"a disabled member":         f.vDisabled.ID,
		"a member without the pair": f.vNoPair.ID,
		"another vendor's admin":    f.otherAdmin.ID,
		"the client's linguist":     f.inLinguist.ID,
	} {
		want(t, name, f.as(t, f.vAdmin, f.vendor, "admin", "POST", toMember, map[string]any{"task_ids": ids, "user_id": id}), http.StatusBadRequest)
	}
	want(t, "a linguist assigning", f.as(t, f.vLing, f.vendor, "linguist", "POST", toMember, map[string]any{"task_ids": ids, "user_id": f.vLing.ID}), http.StatusForbidden)
	want(t, "another vendor assigning", f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", toMember, map[string]any{"task_ids": ids, "user_id": f.otherAdmin.ID}), http.StatusNotFound)
	want(t, "assign to the member", f.as(t, f.vPM, f.vendor, "project_manager", "POST", toMember, map[string]any{"task_ids": ids, "user_id": f.vLing.ID}), http.StatusOK)
	if a := f.task(t, f.translation); a.AssignedTo == nil || *a.AssignedTo != f.vLing.ID || a.VendorTenantID == nil {
		t.Fatalf("task after assignment: person %v vendor %v", a.AssignedTo, a.VendorTenantID)
	}
	mine := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/vendor-work/tasks", nil)
	if !strings.Contains(mine.body, fmt.Sprintf(`"step_assignment_id":%d`, f.translation)) {
		t.Fatalf("the member does not see the assigned task: %s", mine.body)
	}

	// The client sees the vendor, never its person, wherever a task shows.
	for _, path := range []string{
		fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID),
		fmt.Sprintf("/api/jobs/%d", f.job.ID),
		fmt.Sprintf("/api/projects/%d/jobs", f.project.ID),
		fmt.Sprintf("/api/projects/%d/tasks", f.project.ID),
		"/api/tasks",
	} {
		r := f.as(t, f.owner, f.client, "owner", "GET", path, nil)
		want(t, path, r, http.StatusOK)
		if strings.Contains(r.body, "secret-person") || strings.Contains(r.body, fmt.Sprintf(`"assigned_to":%d`, f.vLing.ID)) {
			t.Errorf("%s shows the vendor's person: %s", path, r.body)
		}
		if !strings.Contains(r.body, "Vendor One") {
			t.Errorf("%s does not name the vendor: %s", path, r.body)
		}
	}

	// A client org has no vendor work.
	want(t, "client on vendor work", f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-work/tasks", nil), http.StatusBadRequest)
}

// The vendor sees only its client's projects that sent it work, and of each
// only its name and the languages of its own tasks: no description, no other
// language, no step or person of the client's.
func TestIntegrationVendorProjects(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE projects SET description = 'secret brief', target_languages = '{de,fr}' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE users SET name = 'Vera Vendor' WHERE id = $1`, f.vLing.ID); err != nil {
		t.Fatal(err)
	}
	frFile := testutil.SeedFile(t, f.q, f.project.ID, "french.txt", db.FileFormatTxt)
	frJob := testutil.SeedJob(t, f.q, frFile.ID, "fr")
	testutil.AssignStep(t, f.q, frJob.ID, f.translationStep, testutil.WorkflowStepSpec{Assignee: &f.inLinguist.ID, Status: "in_progress"})
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)

	list := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/projects", nil)
	want(t, "list", list, http.StatusOK)
	if !strings.Contains(list.body, "Handbook") || !strings.Contains(list.body, `"target_languages":["de"]`) {
		t.Fatalf("the vendor's projects: want Handbook with its own language only: %s", list.body)
	}
	other := f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", "/api/vendor-work/projects", nil)
	want(t, "another vendor's list", other, http.StatusOK)
	if !strings.Contains(other.body, `"data":[]`) {
		t.Fatalf("another vendor sees the project: %s", other.body)
	}

	type detail struct {
		Data struct {
			Project struct {
				TargetLanguages []string `json:"target_languages"`
			} `json:"project"`
			Jobs []struct {
				ID           int64 `json:"id"`
				WorkflowStep *struct {
					ID           int64  `json:"id"`
					AssigneeName string `json:"assignee_name"`
				} `json:"workflow_step"`
			} `json:"jobs"`
			Tasks []struct {
				ID int64 `json:"id"`
			} `json:"tasks"`
		} `json:"data"`
	}
	read := func(label string) (detail, string) {
		t.Helper()
		r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil)
		want(t, label, r, http.StatusOK)
		var d detail
		if err := json.Unmarshal([]byte(r.body), &d); err != nil {
			t.Fatal(err)
		}
		for _, leak := range []string{"secret brief", "ling@client.test", "Translation", "french.txt"} {
			if strings.Contains(r.body, leak) {
				t.Errorf("%s shows the client's %q: %s", label, leak, r.body)
			}
		}
		return d, r.body
	}
	// The client's linguist holds the current step: the vendor sees its own
	// Review task only, and no current task on the job.
	d, body := read("detail")
	if len(d.Data.Tasks) != 1 || d.Data.Tasks[0].ID != f.review || len(d.Data.Jobs) != 1 || d.Data.Jobs[0].ID != f.job.ID ||
		d.Data.Jobs[0].WorkflowStep != nil || len(d.Data.Project.TargetLanguages) != 1 || d.Data.Project.TargetLanguages[0] != "de" {
		t.Fatalf("the vendor's project: want its Review task on the de job only: %s", body)
	}

	// Once Review is current and assigned, the job's current task is the
	// vendor's, named after its member.
	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	want(t, "assign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.review}, "user_id": f.vLing.ID}), http.StatusOK)
	d, body = read("detail after the advance")
	if ws := d.Data.Jobs[0].WorkflowStep; ws == nil || ws.ID != f.review || ws.AssigneeName != "Vera Vendor" {
		t.Fatalf("the job's current task: want the vendor's Review with its member: %s", body)
	}

	want(t, "another vendor's detail", f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil), http.StatusNotFound)
	want(t, "a linguist's project list", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/vendor-work/projects", nil), http.StatusForbidden)
}

// A step that defaults to a vendor sends the job there when it advances.
func TestIntegrationVendorDefaultOnAdvance(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Fatalf("review after advance: status %s vendor %v", a.Status, a.VendorTenantID)
	}
}

// A vendor member who leaves gives their open tasks back to the vendor.
func TestIntegrationVendorMemberRemovalReturnsTasks(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID}), http.StatusOK)
	want(t, "remove", f.as(t, f.vAdmin, f.vendor, "admin", "DELETE", fmt.Sprintf("/api/members/%d", f.vLing.ID), nil), http.StatusNoContent)
	if a := f.task(t, f.translation); a.AssignedTo != nil || a.VendorTenantID == nil {
		t.Fatalf("task after the member left: person %v vendor %v; want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}
}

// The client's automation is the client's: while the client holds the job's
// step, or the vendor's step is done, the vendor's project page shows the job
// idle, with no step label, stop or counts, whatever the client's pipeline
// is doing, stopped on or failed on. On the vendor's own open step the
// vendor sees the job as it is.
func TestIntegrationVendorProjectHidesTheClientsPipeline(t *testing.T) {
	type pipelineCase struct {
		name, status, step string
		noCurrentStep      bool
		vendorHolds        bool
	}
	// newFixture gives the vendor the review step, which the client's
	// translation step comes before.
	newFixture := func(t *testing.T) vendorFixture {
		f := newVendorFixture(t)
		want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
		return f
	}
	check := func(t *testing.T, f vendorFixture, c pipelineCase) {
		ctx := context.Background()
		if _, err := f.pool.Exec(ctx, `UPDATE jobs SET status = $2, current_step = $3, stop_requested_at = now(),
			translated_count = 3, total_count = 6 WHERE id = $1`, f.job.ID, c.status, c.step); err != nil {
			t.Fatal(err)
		}
		if c.noCurrentStep {
			if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET status = 'completed', completed_at = now() WHERE job_id = $1`, f.job.ID); err != nil {
				t.Fatal(err)
			}
			if _, err := f.pool.Exec(ctx, `UPDATE jobs SET current_step_id = NULL WHERE id = $1`, f.job.ID); err != nil {
				t.Fatal(err)
			}
		}
		r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil)
		want(t, "detail", r, http.StatusOK)
		var d struct {
			Data struct {
				Jobs []map[string]any `json:"jobs"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &d); err != nil {
			t.Fatal(err)
		}
		if len(d.Data.Jobs) != 1 {
			t.Fatalf("jobs: %s", r.body)
		}
		j := d.Data.Jobs[0]
		if c.vendorHolds {
			if j["pipeline_status"] != c.status || j["current_step"] != c.step || j["translated_count"] != float64(3) {
				t.Errorf("the vendor does not see its own step's job as it is: %v / %v / %v", j["pipeline_status"], j["current_step"], j["translated_count"])
			}
			return
		}
		if j["pipeline_status"] != "in_progress" || j["current_step"] != pipeline.IdleStep {
			t.Errorf("the vendor sees the client's pipeline: status %v, step %v", j["pipeline_status"], j["current_step"])
		}
		hidden := []string{"stop_requested_at", "translated_count", "total_count"}
		if c.noCurrentStep {
			// The vendor's delivered last step stays, as the vendor's own.
			ws, _ := j["workflow_step"].(map[string]any)
			if ws == nil || ws["id"] != float64(f.review) || ws["status"] != "completed" {
				t.Errorf("the vendor's delivered step: %v", j["workflow_step"])
			}
		} else {
			// The client's step is not the vendor's to see.
			hidden = append(hidden, "workflow_step")
		}
		for _, k := range hidden {
			if j[k] != nil {
				t.Errorf("the vendor sees the client's %s = %v", k, j[k])
			}
		}
	}

	// While the client holds the step: one job, its pipeline moved from one
	// state to the next.
	t.Run("the client's step", func(t *testing.T) {
		f := newFixture(t)
		for _, c := range []pipelineCase{
			{name: "running", status: "in_progress", step: "Running AI step"},
			{name: "failed", status: "failed", step: "AI step (QE+APE): 3 / 8"},
			{name: "stopped", status: "stopped", step: "Stopped — 3 / 6 segments translated"},
		} {
			t.Run(c.name, func(t *testing.T) { check(t, f, c) })
		}
	})
	t.Run("every step done", func(t *testing.T) {
		check(t, newFixture(t), pipelineCase{name: "every step done", status: "in_progress", step: "Running AI step", noCurrentStep: true})
	})
	t.Run("the vendor's own open step", func(t *testing.T) {
		f := newFixture(t)
		want(t, "advance to the vendor's step", f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
		check(t, f, pipelineCase{name: "the vendor's own open step", status: "in_progress", step: "Translating 3 / 6", vendorHolds: true})
	})
}
