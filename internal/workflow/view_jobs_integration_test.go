package workflow_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// A view is created at once in the creating state: the joined tasks are
// shared already, but the created tasks take no work, show on no one's
// Tasks list and cannot be completed. The build makes it ready; running the
// build again changes nothing.
func TestIntegrationViewBuildsInTheBackground(t *testing.T) {
	f := newQueuedFixture(t, "view-build")
	v := f.standard(t)
	if v.State != "creating" || len(f.queue.tasks) != 1 {
		t.Fatalf("created view state %q with %d queued tasks, want creating and 1", v.State, len(f.queue.tasks))
	}
	build := f.queue.tasks[0]
	reps := taskOf(t, v, "repetitions")
	ling := auth.RoleLinguist
	if code, _ := f.as(t, f.ling1, ling, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[0], f.tr["A0"]), map[string]any{"human_text": "Zu früh"}); code != http.StatusForbidden {
		t.Errorf("a draft while the view is being created = %d, want 403", code)
	}
	if code, _ := f.as(t, f.ling1, ling, "POST", f.taskPath(v.ID, reps.ID, "complete"), nil); code != http.StatusConflict {
		t.Errorf("completing a task while the view is being created = %d, want 409", code)
	}
	if code, body := f.as(t, f.ling1, ling, "GET", "/api/tasks", nil); code != http.StatusOK || !jsonHasNoRows(body) {
		t.Errorf("ling1's Tasks while the view is being created = %d %s, want none", code, body)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.jobs[0], f.translate[0]), map[string]any{"user_id": f.ling2}); code != http.StatusBadRequest {
		t.Errorf("assigning a joined task while the view is being created = %d %s, want 400", code, body)
	}

	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	if s := f.state(t, v.ID); s != "ready" {
		t.Fatalf("view after the build = %q, want ready", s)
	}
	rows := func() int {
		var n int
		if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM task_view_rows`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	before := rows()
	if err := f.mux.ProcessTask(context.Background(), build); err != nil {
		t.Fatalf("build again: %v", err)
	}
	if after := rows(); after != before || before != 5 {
		t.Errorf("rows after a second build = %d (before %d), want 5 both times", after, before)
	}
	if code, _ := f.as(t, f.ling1, ling, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[0], f.tr["A0"]), map[string]any{"human_text": "Jetzt"}); code != http.StatusOK {
		t.Errorf("a draft in the ready view = %d, want 200", code)
	}
}

func jsonHasNoRows(body string) bool {
	var resp struct {
		Data []json.RawMessage `json:"data"`
	}
	return json.Unmarshal([]byte(body), &resp) == nil && len(resp.Data) == 0
}

// A task naming a view of another org is dropped, not retried, and leaves
// the view as it is.
func TestIntegrationViewJobRefusesAnotherTenant(t *testing.T) {
	f := newQueuedFixture(t, "view-tenant")
	v := f.standard(t)
	_, otherTenant := testutil.RegisterUser(t, f.q, "view-tenant-other")
	body, err := json.Marshal(map[string]any{"view_id": v.ID, "tenant_id": otherTenant, "actor_id": f.owner})
	if err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{f.queue.tasks[0].Type(), "filtered-view:advance"} {
		err := f.mux.ProcessTask(context.Background(), asynq.NewTask(kind, body))
		if !errors.Is(err, asynq.SkipRetry) {
			t.Errorf("%s with another org's tenant = %v, want a skipped retry", kind, err)
		}
	}
	if s := f.state(t, v.ID); s != "creating" {
		t.Errorf("view after another org's build = %q, want creating", s)
	}
}

// The view's last step: completing a created task closes the files whose
// workflow that finishes, on the server. One file's advance fails; the
// others still move on and close, and asynq's retry of the same task moves
// the failed one on.
func TestIntegrationViewAdvanceRetriesAfterPartialFailure(t *testing.T) {
	f := newQueuedFixture(t, "view-retry")
	for _, j := range f.jobs {
		advanceWith(t, f.router, j, map[string]any{}, f.owner, f.tenantID)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling1},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	ctx := context.Background()
	// Job B's Review cannot be completed for now.
	if _, err := f.pool.Exec(ctx, fmt.Sprintf(`
		CREATE FUNCTION refuse_review() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'review refused for the test'; END $$;
		CREATE TRIGGER refuse_review BEFORE UPDATE ON job_step_assignments
		FOR EACH ROW WHEN (OLD.id = %d AND NEW.status = 'completed') EXECUTE FUNCTION refuse_review();`, f.review[1])); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS refuse_review ON job_step_assignments; DROP FUNCTION IF EXISTS refuse_review()`); err != nil {
			t.Errorf("drop the test trigger: %v", err)
		}
	})
	view := f.get(t, resp.Data.ID, "")
	for _, task := range view.Tasks {
		if code, body := f.as(t, f.ling1, auth.RoleLinguist, "POST", f.taskPath(view.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
	failed := append([]*asynq.Task(nil), f.queue.tasks...)
	if err := f.run(t); err == nil {
		t.Fatal("the advance reported no failure though job B's Review was refused")
	}
	jobStatus := func(id int64) string {
		var s string
		if err := f.pool.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1`, id).Scan(&s); err != nil {
			t.Fatal(err)
		}
		return s
	}
	if s := jobStatus(f.jobs[0]); s != "completed" {
		t.Errorf("job A after the advance = %q, want completed (closed on the server)", s)
	}
	if s := f.taskStatus(t, f.review[1]); s != "in_progress" {
		t.Errorf("job B's Review after the refused advance = %q, want in_progress", s)
	}
	if _, err := f.pool.Exec(ctx, `DROP TRIGGER refuse_review ON job_step_assignments; DROP FUNCTION refuse_review()`); err != nil {
		t.Fatal(err)
	}
	// asynq's retry runs the failed tasks again.
	for _, task := range failed {
		if err := f.mux.ProcessTask(ctx, task); err != nil {
			t.Fatalf("retry: %v", err)
		}
	}
	if s := jobStatus(f.jobs[1]); s != "completed" {
		t.Errorf("job B after the retry = %q, want completed", s)
	}
}

// A portal request whose last step went through a view: the worker closes
// its jobs, and the request's customer is told it is finished, as when the
// editor closes a job.
func TestIntegrationViewClosesPortalRequest(t *testing.T) {
	f := newQueuedFixture(t, "view-portal")
	customer := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-portal-customer@test.com", "pw", auth.RoleCustomer)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET created_via = 'portal', created_by = $2, status = 'in_progress' WHERE id = $1`, f.projectID, customer.ID); err != nil {
		t.Fatal(err)
	}
	for _, j := range f.jobs {
		advanceWith(t, f.router, j, map[string]any{}, f.owner, f.tenantID)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling1},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	for _, task := range f.get(t, resp.Data.ID, "").Tasks {
		if code, body := f.as(t, f.ling1, auth.RoleLinguist, "POST", f.taskPath(resp.Data.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
	if err := f.run(t); err != nil {
		t.Fatalf("advance: %v", err)
	}
	var told bool
	for _, e := range *f.notices {
		told = told || e.RecipientID == customer.ID
	}
	if !told {
		t.Errorf("the customer got no notice when the view closed their request's last job: %+v", *f.notices)
	}
}

// A build that fails on its last try, here on a context already cancelled
// (a timed-out try), leaves the view failed with a reason a manager reads.
func TestIntegrationViewBuildFailsOnItsLastTry(t *testing.T) {
	f := newQueuedFixture(t, "view-last-try")
	v := f.standard(t)
	defer workflow.SetLastViewTry(true)()
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := f.mux.ProcessTask(ctx, f.queue.tasks[0]); err == nil {
		t.Fatal("a build on a cancelled context reported no error")
	}
	if s := f.state(t, v.ID); s != "failed" {
		t.Errorf("view after its last try failed = %q, want failed", s)
	}
}

// A queue that refuses the build: the request fails, and the view it wrote
// is failed rather than left being created for ever.
func TestIntegrationViewFailedEnqueueFailsTheView(t *testing.T) {
	f := newQueuedFixture(t, "view-enqueue")
	f.queue.refuse = true
	code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.translate[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
	})
	if code != http.StatusInternalServerError {
		t.Fatalf("create with the queue down = %d %s, want 500", code, body)
	}
	var state, reason string
	if err := f.pool.QueryRow(context.Background(), `SELECT state, COALESCE(failure_reason, '') FROM task_views WHERE project_id = $1`, f.projectID).Scan(&state, &reason); err != nil {
		t.Fatal(err)
	}
	if state != "failed" || reason == "" {
		t.Errorf("view after a refused enqueue = %q (%q), want failed with a reason", state, reason)
	}
}

// The sweep fails a view still being created after the build's whole retry
// window, and leaves a view created a moment ago; a second sweep changes
// nothing.
func TestIntegrationViewSweepFailsLostBuilds(t *testing.T) {
	f := newQueuedFixture(t, "view-sweep")
	create := func(task int64) int64 {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
			"task_ids": []int64{task}, "tasks": []map[string]any{{"kind": "tm_match", "min_match": 0, "max_match": 101}},
		}, f.owner, f.tenantID, auth.RoleOwner)
		testutil.AssertStatus(t, rec, http.StatusCreated)
		var resp struct {
			Data viewJSON `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data.ID
	}
	old, fresh := create(f.translate[0]), create(f.translate[1])
	if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET created_at = now() - interval '2 days' WHERE id = $1`, old); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if err := f.mux.ProcessTask(context.Background(), workflow.NewViewSweepTask()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
	}
	if s := f.state(t, old); s != "failed" {
		t.Errorf("the lost build's view = %q, want failed", s)
	}
	if s := f.state(t, fresh); s != "creating" {
		t.Errorf("the fresh view = %q, want creating", s)
	}
}

// completedView makes a view of the Review tasks, builds it and completes
// its created tasks, and returns the advances the completions queued.
func (f queuedFixture) completedView(t *testing.T) []*asynq.Task {
	t.Helper()
	for _, j := range f.jobs {
		advanceWith(t, f.router, j, map[string]any{}, f.owner, f.tenantID)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling1},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	for _, task := range f.get(t, resp.Data.ID, "").Tasks {
		if code, body := f.as(t, f.ling1, auth.RoleLinguist, "POST", f.taskPath(resp.Data.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
	advances := append([]*asynq.Task(nil), f.queue.tasks...)
	f.queue.tasks = f.queue.tasks[:0]
	if len(advances) < 2 {
		t.Fatalf("%d advances queued, want one per completed task", len(advances))
	}
	return advances
}

// closedOnce checks that each job of the view was closed exactly once.
func (f queuedFixture) closedOnce(t *testing.T) {
	t.Helper()
	for _, j := range f.jobs {
		var events int
		if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM project_events WHERE job_id = $1 AND event_type = 'job.completed'`, j).Scan(&events); err != nil {
			t.Fatal(err)
		}
		if events != 1 {
			t.Errorf("job %d closed %d times, want once", j, events)
		}
	}
}

// Two sweeps of one view, one after the other or at the same time, close
// each file once. At the same time, each close is slowed down so the other
// sweep reaches the same file while the first one is still closing it.
func TestIntegrationViewSweepsCloseEachFileOnce(t *testing.T) {
	t.Run("one after the other", func(t *testing.T) {
		f := newQueuedFixture(t, "view-sweeps-seq")
		for _, task := range f.completedView(t) {
			if err := f.mux.ProcessTask(context.Background(), task); err != nil {
				t.Fatalf("advance: %v", err)
			}
		}
		f.closedOnce(t)
	})
	t.Run("at the same time", func(t *testing.T) {
		f := newQueuedFixture(t, "view-sweeps-par")
		advances := f.completedView(t)
		ctx := context.Background()
		if _, err := f.pool.Exec(ctx, fmt.Sprintf(`
			CREATE FUNCTION slow_close() RETURNS trigger LANGUAGE plpgsql AS $$
			BEGIN PERFORM pg_sleep(0.1); RETURN NEW; END $$;
			CREATE TRIGGER slow_close BEFORE UPDATE ON jobs
			FOR EACH ROW WHEN (OLD.id IN (%d, %d, %d) AND NEW.status = 'completed' AND OLD.status <> 'completed') EXECUTE FUNCTION slow_close();`,
			f.jobs[0], f.jobs[1], f.jobs[2])); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() {
			if _, err := f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS slow_close ON jobs; DROP FUNCTION IF EXISTS slow_close()`); err != nil {
				t.Errorf("drop the test trigger: %v", err)
			}
		})
		errs := make(chan error, 2)
		for _, task := range advances[:2] {
			go func() { errs <- f.mux.ProcessTask(ctx, task) }()
		}
		for range 2 {
			if err := <-errs; err != nil {
				t.Errorf("advance: %v", err)
			}
		}
		f.closedOnce(t)
	})
}

// A close whose status write fails closes nothing: no job.completed event, an
// error so the sweep is retried, and the retry closes the file once. The
// write fails once, through a trigger on a sequence, which a rollback does
// not reset.
func TestIntegrationViewCloseFailedStatusWriteClosesOnce(t *testing.T) {
	f := newQueuedFixture(t, "view-close-fail")
	advances := f.completedView(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, fmt.Sprintf(`
		CREATE SEQUENCE fail_close_once;
		CREATE FUNCTION fail_close_once() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN
			IF nextval('fail_close_once') = 1 THEN RAISE EXCEPTION 'test: the status write fails'; END IF;
			RETURN NEW;
		END $$;
		CREATE TRIGGER fail_close_once BEFORE UPDATE ON jobs
		FOR EACH ROW WHEN (OLD.id = %d AND NEW.status = 'completed' AND OLD.status <> 'completed') EXECUTE FUNCTION fail_close_once();`,
		f.jobs[0])); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), `DROP TRIGGER IF EXISTS fail_close_once ON jobs; DROP FUNCTION IF EXISTS fail_close_once(); DROP SEQUENCE IF EXISTS fail_close_once`); err != nil {
			t.Errorf("drop the test trigger: %v", err)
		}
	})
	if err := f.mux.ProcessTask(ctx, advances[0]); err == nil {
		t.Error("the sweep whose close failed returned no error: it would not be retried")
	}
	var events int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM project_events WHERE job_id = $1 AND event_type = 'job.completed'`, f.jobs[0]).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("job.completed events after a failed close = %d, want 0", events)
	}
	if err := f.mux.ProcessTask(ctx, advances[1]); err != nil {
		t.Fatalf("retry: %v", err)
	}
	f.closedOnce(t)
}
