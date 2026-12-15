package workflow_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// proposedTask seeds a task of a new job of file with vendor, whose deadline
// proposal waits for the client's verdict.
func proposedTask(t *testing.T, pool *pgxpool.Pool, q db.Querier, file db.File, profileID int64, lang string, vendor int64, deadline, proposed time.Time) int64 {
	t.Helper()
	job := testutil.SeedJob(t, q, file.ID, lang)
	step := seedStep(t, q, profileID, "translate-"+lang, 0)
	id := seedAssignment(t, q, job.ID, step.ID, "in_progress", nil, pgtype.Timestamptz{Time: deadline, Valid: true})
	// Two writes: sending a task to a vendor resets its answer to waiting.
	if _, err := pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, vendor, id); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `UPDATE job_step_assignments
		SET vendor_answer = 'proposed', vendor_proposed_deadline = $1 WHERE id = $2`, proposed, id); err != nil {
		t.Fatal(err)
	}
	return id
}

// taskAnswer reads a task's answer and deadline.
func taskAnswer(t *testing.T, pool *pgxpool.Pool, id int64) (string, time.Time, bool) {
	t.Helper()
	var answer string
	var deadline time.Time
	var proposalOpen bool
	if err := pool.QueryRow(context.Background(),
		`SELECT vendor_answer, deadline, vendor_proposed_deadline IS NOT NULL FROM job_step_assignments WHERE id = $1`, id,
	).Scan(&answer, &deadline, &proposalOpen); err != nil {
		t.Fatal(err)
	}
	return answer, deadline, proposalOpen
}

// The client answers the deadlines its vendors proposed for many tasks in one
// call: all or nothing, scoped to its own tasks, one History event per task
// and one notice per vendor and project naming how many tasks it covers.
func TestIntegrationAnswerVendorDeadlines(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "VerdictCo")
	clientPM := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@verdict.test", "pw", "project_manager")
	ctx := auth.WithClaims(context.Background(), &auth.Claims{UserID: clientPM.ID, TenantID: tenant.ID, Role: "project_manager"})
	vendorA := testutil.SeedVendorTenant(t, q, tenant.ID, "Verdict Vendor A")
	vendorB := testutil.SeedVendorTenant(t, q, tenant.ID, "Verdict Vendor B")
	managerA := testutil.SeedUserWithRole(t, q, vendorA.ID, "pm@verdict-a.test", "pw", "project_manager")
	managerB := testutil.SeedUserWithRole(t, q, vendorB.ID, "admin@verdict-b.test", "pw", "admin")

	deadline := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	proposed := deadline.Add(72 * time.Hour)
	later := deadline.Add(96 * time.Hour)
	p1 := testutil.SeedProject(t, q, tenant.ID, "Verdict one", "en", []string{"de", "fr", "it", "es"})
	f1 := testutil.SeedFile(t, q, p1.ID, "one.txt", db.FileFormatTxt)
	p2 := testutil.SeedProject(t, q, tenant.ID, "Verdict two", "en", []string{"de", "nl"})
	f2 := testutil.SeedFile(t, q, p2.ID, "two.txt", db.FileFormatTxt)
	a1 := proposedTask(t, pool, q, f1, p1.SettingsProfileID, "de", vendorA.ID, deadline, proposed)
	a2 := proposedTask(t, pool, q, f1, p1.SettingsProfileID, "fr", vendorA.ID, deadline, proposed)
	b1 := proposedTask(t, pool, q, f1, p1.SettingsProfileID, "it", vendorB.ID, deadline, later)
	a3 := proposedTask(t, pool, q, f2, p2.SettingsProfileID, "de", vendorA.ID, deadline, later)
	rejected := proposedTask(t, pool, q, f1, p1.SettingsProfileID, "es", vendorA.ID, deadline, proposed)
	waiting := proposedTask(t, pool, q, f2, p2.SettingsProfileID, "nl", vendorA.ID, deadline, proposed)
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_answer = 'waiting', vendor_proposed_deadline = NULL WHERE id = $1`, waiting); err != nil {
		t.Fatal(err)
	}

	other := testutil.SeedTenant(t, q, "OtherVerdictCo")
	otherVendor := testutil.SeedVendorTenant(t, q, other.ID, "Other Verdict Vendor")
	otherProject := testutil.SeedProject(t, q, other.ID, "Theirs", "en", []string{"de"})
	otherFile := testutil.SeedFile(t, q, otherProject.ID, "theirs.txt", db.FileFormatTxt)
	theirs := proposedTask(t, pool, q, otherFile, otherProject.SettingsProfileID, "de", otherVendor.ID, deadline, proposed)

	svc, sent := recordAll(q, pipeline.NewPgxTxRunner(pool))

	refused := func(name string, ids []int64) {
		t.Helper()
		_, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, ids, true)
		var conflict *httputil.ConflictError
		if !errors.As(err, &conflict) {
			t.Fatalf("%s: err = %v, want a conflict", name, err)
		}
		for _, id := range ids {
			if answer, d, open := taskAnswer(t, pool, id); id != waiting && (answer != "proposed" || !d.Equal(deadline) || !open) {
				t.Errorf("%s: task %d is %s due %s (proposal open %v), want it untouched", name, id, answer, d, open)
			}
		}
	}
	refused("another tenant's task", []int64{a1, theirs})
	refused("a task with no proposal", []int64{a1, waiting})
	if n := len(sent()); n != 0 {
		t.Fatalf("a refused verdict sent %d notices", n)
	}
	if _, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, nil, true); err == nil {
		t.Error("an empty verdict was accepted")
	}

	n, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, []int64{a1, a2, b1, a3, a1}, true)
	if err != nil || n != 4 {
		t.Fatalf("approve = %d, %v; want 4 tasks", n, err)
	}
	for id, want := range map[int64]time.Time{a1: proposed, a2: proposed, b1: later, a3: later} {
		if answer, d, open := taskAnswer(t, pool, id); answer != "accepted" || !d.Equal(want) || open {
			t.Errorf("task %d is %s due %s (proposal open %v), want accepted due %s", id, answer, d, open, want)
		}
	}
	if answer, _, open := taskAnswer(t, pool, theirs); answer != "proposed" || !open {
		t.Errorf("the other tenant's task is %s, want its proposal open", answer)
	}
	var events int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM project_events WHERE tenant_id = $1 AND event_type = $2 AND (details->>'approved')::bool`,
		tenant.ID, projectevents.TypeStepVendorDeadlineAnswered).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 4 {
		t.Errorf("History has %d verdict events, want one per task (4)", events)
	}

	type notice struct {
		to, project int64
		count       int
	}
	got := map[notice]notification.Event{}
	for _, e := range sent() {
		if e.Type != notification.EventVendorDeadlineAnswered {
			continue
		}
		k := notice{e.RecipientID, e.ProjectID, e.TaskCount}
		if _, dup := got[k]; dup {
			t.Errorf("two notices for %+v", k)
		}
		got[k] = e
	}
	want := []notice{{managerA.ID, p1.ID, 2}, {managerA.ID, p2.ID, 1}, {managerB.ID, p1.ID, 1}}
	if len(got) != len(want) {
		t.Fatalf("notices = %+v, want one per vendor and project: %+v", got, want)
	}
	for _, k := range want {
		e, ok := got[k]
		if !ok {
			t.Errorf("no notice %+v", k)
			continue
		}
		if !e.Approved || e.ClientOrgName != "VerdictCo" {
			t.Errorf("notice %+v = %+v, want approved by VerdictCo", k, e)
		}
		if k.count == 1 && e.StepName == "" {
			t.Errorf("a one-task notice %+v names no step", k)
		}
		if k.count > 1 && (e.StepName != "" || !e.DeadlineAt.Equal(proposed)) {
			t.Errorf("the notice about %d tasks = %+v, want no step and the shared deadline", k.count, e)
		}
	}

	if _, err := svc.AnswerVendorDeadlines(ctx, tenant.ID, []int64{rejected}, false); err != nil {
		t.Fatalf("reject: %v", err)
	}
	if answer, d, open := taskAnswer(t, pool, rejected); answer != "waiting" || !d.Equal(deadline) || open {
		t.Errorf("the rejected task is %s due %s (proposal open %v), want waiting with its own deadline", answer, d, open)
	}
}

// POST /api/vendor-deadlines is for the client's owners, admins and project
// managers, like the one-task route.
func TestIntegrationAnswerVendorDeadlinesRoute(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	tenant := testutil.SeedTenant(t, q, "VerdictRouteCo")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@verdict-route.test", "pw", "project_manager")
	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "ling@verdict-route.test", "pw", "linguist")
	vendor := testutil.SeedVendorTenant(t, q, tenant.ID, "Verdict Route Vendor")
	project := testutil.SeedProject(t, q, tenant.ID, "Verdict route", "en", []string{"de"})
	file := testutil.SeedFile(t, q, project.ID, "route.txt", db.FileFormatTxt)
	deadline := time.Date(2027, 3, 1, 12, 0, 0, 0, time.UTC)
	id := proposedTask(t, pool, q, file, project.SettingsProfileID, "de", vendor.ID, deadline, deadline.Add(48*time.Hour))

	body := map[string]any{"task_ids": []int64{id}, "approve": true}
	rec := testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/vendor-deadlines", body, linguist.ID, tenant.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/vendor-deadlines", map[string]any{"task_ids": []int64{id}}, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/vendor-deadlines", body, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Answered int `json:"answered"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if resp.Data.Answered != 1 {
		t.Errorf("answered = %d, want 1", resp.Data.Answered)
	}
	if answer, _, _ := taskAnswer(t, pool, id); answer != "accepted" {
		t.Errorf("the task is %s, want accepted", answer)
	}
	rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/vendor-deadlines", body, pm.ID, tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusConflict)
}
