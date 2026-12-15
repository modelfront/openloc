package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// segmentsOf maps each created task's kind to its segments and words.
func segmentsOf(v viewJSON) map[string][2]int32 {
	out := map[string][2]int32{}
	for _, t := range v.Tasks {
		key := t.Kind
		if _, dup := out[key]; dup {
			key += fmt.Sprint(t.ID)
		}
		out[key] = [2]int32{t.Segments, t.Words}
	}
	return out
}

// Each segment goes to the first created task whose filter it matches:
// repetitions take every occurrence of a repeated source text across the
// files (A0 and B0), so A0's TM 100 goes to the TM task only when that task
// is listed first. The rest takes what is left. The preview counts the same,
// and the same filters the other way round give the TM task A0 too and leave
// the repetitions only B0.
func TestIntegrationViewMembershipFirstFilterWins(t *testing.T) {
	f := newViewFixture(t, "view-member")
	repsFirst := []map[string]any{
		{"kind": "repetitions"},
		{"kind": "tm_match", "min_match": 99, "max_match": 101},
	}
	type previewCounts struct {
		Tasks []struct{ Segments int32 } `json:"tasks"`
		Rest  struct{ Segments int32 }   `json:"rest"`
	}
	preview := func(filters []map[string]any) previewCounts {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath()+"/preview", map[string]any{
			"task_ids": f.translate[:], "filters": filters,
		}, f.owner, f.tenantID, auth.RoleOwner)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data previewCounts `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data
	}
	if got := preview(repsFirst); len(got.Tasks) != 2 || got.Tasks[0].Segments != 2 || got.Tasks[1].Segments != 3 || got.Rest.Segments != 3 {
		t.Fatalf("preview (repetitions first) = %+v, want 2, 3 and rest 3", got)
	}
	tmFirst := []map[string]any{{"kind": "tm_match", "min_match": 99, "max_match": 101}, {"kind": "repetitions"}}
	if got := preview(tmFirst); len(got.Tasks) != 2 || got.Tasks[0].Segments != 4 || got.Tasks[1].Segments != 1 || got.Rest.Segments != 3 {
		t.Fatalf("preview (TM first) = %+v, want 4, 1 and rest 3", got)
	}
	// The words bar, whatever the filters take: the pool's repeated segments
	// (A0 and B0, "Repeated line", two words each), then the other segments
	// and words at each TM match percent, highest first, then those with no
	// match.
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath()+"/match-spread", map[string]any{
		"task_ids": f.translate[:],
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var spread struct {
		Data struct {
			Repetitions struct{ Segments, Words int32 } `json:"repetitions"`
			Matches     []struct {
				Match    *int32 `json:"match"`
				Segments int32  `json:"segments"`
				Words    int32  `json:"words"`
			} `json:"matches"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &spread)
	var matches []string
	for _, m := range spread.Data.Matches {
		pct := "none"
		if m.Match != nil {
			pct = fmt.Sprint(*m.Match)
		}
		matches = append(matches, fmt.Sprintf("%s:%d/%d", pct, m.Segments, m.Words))
	}
	if r := spread.Data.Repetitions; r.Segments != 2 || r.Words != 4 {
		t.Errorf("match spread repetitions = %+v, want 2 segments, 4 words", r)
	}
	if got, want := strings.Join(matches, " "), "101:1/1 100:1/1 99:1/1 40:1/1 none:2/2"; got != want {
		t.Errorf("match spread = %s, want %s", got, want)
	}

	v := f.create(t, []map[string]any{
		{"kind": "repetitions", "assigned_to": f.ling1},
		{"kind": "tm_match", "min_match": 99, "max_match": 101, "assigned_to": f.ling2},
	})
	got := segmentsOf(f.get(t, v.ID, "?progress=1"))
	want := map[string][2]int32{"repetitions": {2, 4}, "tm_match": {3, 3}, "rest": {3, 3}}
	for k, w := range want {
		if got[k] != w {
			t.Errorf("%s holds %v segments and words, want %v (all: %v)", k, got[k], w, got)
		}
	}
	// Which task holds which row, read from the editor's index.
	owner := f.rowTasks(t, v)
	wantRows := map[string]string{"A0": "repetitions", "B0": "repetitions", "A1": "tm_match", "B1": "tm_match", "C1": "tm_match",
		"A2": "rest", "B2": "rest", "C0": "rest"}
	if fmt.Sprint(owner) != fmt.Sprint(wantRows) {
		t.Errorf("rows = %v, want %v", owner, wantRows)
	}

	// Previewing tasks already in a view is refused like creating one.
	rec = testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath()+"/preview", map[string]any{
		"task_ids": f.translate[:], "filters": repsFirst,
	}, f.owner, f.tenantID, auth.RoleOwner)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "already in a view") {
		t.Fatalf("preview of tasks already in a view = %d %s, want 400", rec.Code, rec.Body.String())
	}

	// The joined tasks lose their own assignee.
	for _, id := range f.translate {
		task, err := f.q.GetCurrentStepForJob(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if task.AssignedTo != nil || task.TaskViewID != v.ID || !task.Split {
			t.Errorf("joined task %d: assignee %v, view %d, shared %v; want nobody, view %d, shared", id, task.AssignedTo, task.TaskViewID, task.Split, v.ID)
		}
	}
}

// No rest task when the filtered tasks hold every segment; a filtered task
// that would hold nothing is refused.
func TestIntegrationViewRestOnlyWhenNeeded(t *testing.T) {
	f := newViewFixture(t, "view-rest")
	if _, err := f.pool.Exec(context.Background(), `UPDATE translations SET tm_match_percent = 75 WHERE tm_match_percent IS NULL OR tm_match_percent < 99`); err != nil {
		t.Fatal(err)
	}
	// A filter the one before takes everything from: the view fails, with
	// the reason, and a manager cancels it.
	failed := f.create(t, []map[string]any{{"kind": "tm_match", "min_match": 99, "max_match": 101}, {"kind": "tm_match", "min_match": 99, "max_match": 100}})
	if failed.State != "failed" || failed.FailureReason == nil || !strings.Contains(*failed.FailureReason, "Task 2 has no segments") {
		t.Fatalf("a task the one before takes everything from: state %q, reason %v; want failed with the reason", failed.State, failed.FailureReason)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/views/%d/rollback", failed.ID), nil); code != http.StatusOK {
		t.Fatalf("cancel the failed view = %d: %s", code, body)
	}
	v := f.create(t, []map[string]any{
		{"kind": "tm_match", "min_match": 99, "max_match": 101, "assigned_to": f.ling1},
		{"kind": "tm_match", "min_match": 0, "max_match": 98, "assigned_to": f.ling2},
	})
	if len(v.Tasks) != 2 {
		t.Fatalf("tasks = %+v, want the two filtered tasks and no rest", v.Tasks)
	}
	for _, task := range v.Tasks {
		if task.Kind == "rest" {
			t.Errorf("a rest task was created though nothing is left")
		}
	}
}

// Every refusal: tasks of another project, language or step, a completed,
// automated, vendor or split task, a task already in a view, another org's
// task (not found), bad filters; and a linguist on the manager routes.
func TestIntegrationViewRefusals(t *testing.T) {
	f := newViewFixture(t, "view-refuse")
	ctx := context.Background()
	other := testutil.SeedProject(t, f.q, f.tenantID, "other project", "en", []string{"de", "fr"})
	otherFile := testutil.SeedFile(t, f.q, other.ID, "o.txt", db.FileFormatTxt)
	otherJob := testutil.SeedJob(t, f.q, otherFile.ID, "de")
	otherTask := testutil.SeedJobStep(t, f.q, other.SettingsProfileID, otherJob.ID, &f.owner)
	frFile := testutil.SeedFile(t, f.q, f.projectID, "fr.txt", db.FileFormatTxt)
	frJob := testutil.SeedJob(t, f.q, frFile.ID, "fr")
	frTask := testutil.AssignStep(t, f.q, frJob.ID, f.stepTranslate, testutil.WorkflowStepSpec{Status: "in_progress"})
	foreignOwner, foreignTenant := testutil.RegisterUser(t, f.q, "view-refuse-other")
	foreignProj := testutil.SeedProject(t, f.q, foreignTenant, "foreign", "en", []string{"de"})
	foreignJob := testutil.SeedJob(t, f.q, testutil.SeedFile(t, f.q, foreignProj.ID, "x.txt", db.FileFormatTxt).ID, "de")
	foreignTask := testutil.SeedJobStep(t, f.q, foreignProj.SettingsProfileID, foreignJob.ID, &foreignOwner)
	reps := []map[string]any{{"kind": "repetitions"}}
	try := func(name string, ids []int64, tasks []map[string]any, wantCode int, wantText string) {
		t.Helper()
		code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.viewsPath(), map[string]any{"task_ids": ids, "tasks": tasks})
		if code != wantCode || !strings.Contains(body, wantText) {
			t.Errorf("%s = %d %s, want %d %q", name, code, body, wantCode, wantText)
		}
	}
	try("another project", []int64{f.translate[0], otherTask}, reps, 400, "must be in this project")
	try("another language", []int64{f.translate[0], frTask}, reps, 400, "one target language")
	try("another step", []int64{f.translate[0], f.review[1]}, reps, 400, "same workflow step")
	try("another org's task", []int64{f.translate[0], foreignTask}, reps, 404, "")
	// The create locks only the org's own tasks: with another org's task held
	// by a transaction of its own, naming it is refused at once, not after
	// waiting on that org's lock.
	held, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(ctx) }()
	if _, err := held.Exec(ctx, `SELECT id FROM job_step_assignments WHERE id = $1 FOR UPDATE`, foreignTask); err != nil {
		t.Fatal(err)
	}
	answered := make(chan int, 1)
	go func() {
		rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{"task_ids": []int64{f.translate[0], foreignTask}, "tasks": reps}, f.owner, f.tenantID, auth.RoleOwner)
		answered <- rec.Code
	}()
	select {
	case code := <-answered:
		if code != http.StatusNotFound {
			t.Errorf("another org's locked task = %d, want 404", code)
		}
	case <-time.After(3 * time.Second):
		t.Errorf("creating a view with another org's task waited on that org's row lock")
		_ = held.Rollback(ctx)
		<-answered
	}
	try("no task", []int64{}, reps, 400, "Select 1 to")
	try("no filter", f.translate[:2], nil, 400, "1 to 20 filtered tasks")
	try("bad range", f.translate[:2], []map[string]any{{"kind": "tm_match", "min_match": 90, "max_match": 80}}, 400, "TM match range")
	try("bad kind", f.translate[:2], []map[string]any{{"kind": "rest"}}, 400, "repetitions or a TM match range")

	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET status = 'completed' WHERE id = $1`, f.translate[2]); err != nil {
		t.Fatal(err)
	}
	try("a completed task", f.translate[:], reps, 400, "keeps who did it")
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET status = 'in_progress', vendor_tenant_id = $2 WHERE id = $1`,
		f.translate[2], testutil.SeedVendorTenant(t, f.q, f.tenantID, "Vendor Co").ID); err != nil {
		t.Fatal(err)
	}
	try("a vendor task", f.translate[:], reps, 400, "given to a vendor")
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = NULL WHERE id = $1`, f.translate[2]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `INSERT INTO job_step_parts (job_step_assignment_id, start_position) VALUES ($1, 0), ($1, 1)`, f.translate[1]); err != nil {
		t.Fatal(err)
	}
	try("a split task", f.translate[:], reps, 400, "split into parts")
	if _, err := f.pool.Exec(ctx, `DELETE FROM job_step_parts WHERE job_step_assignment_id = $1`, f.translate[1]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET step_type = 'ai' WHERE id = $1`, f.stepTranslate); err != nil {
		t.Fatal(err)
	}
	try("an automated step", f.translate[:], reps, 400, "automated step")
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET step_type = 'human' WHERE id = $1`, f.stepTranslate); err != nil {
		t.Fatal(err)
	}
	v := f.standard(t)
	try("a task already in a view", f.translate[:1], reps, 400, "already in a view")

	// A linguist reaches none of the manager routes, even holding a task.
	ling := auth.RoleLinguist
	for _, c := range []struct{ method, path string }{
		{"GET", f.viewsPath()},
		{"POST", f.viewsPath()},
		{"POST", f.viewsPath() + "/preview"},
		{"POST", f.viewsPath() + "/match-spread"},
		{"POST", fmt.Sprintf("/api/views/%d/rollback", v.ID)},
		{"PATCH", f.taskPath(v.ID, v.Tasks[0].ID, "")},
		{"POST", f.taskPath(v.ID, v.Tasks[0].ID, "reopen")},
	} {
		if code, body := f.as(t, f.ling1, ling, c.method, c.path, map[string]any{}); code != http.StatusForbidden {
			t.Errorf("linguist %s %s = %d, want 403: %s", c.method, c.path, code, body)
		}
	}
	// Another org reads and completes nothing of this view.
	for _, c := range []struct{ method, path string }{
		{"GET", fmt.Sprintf("/api/views/%d", v.ID)},
		{"POST", f.taskPath(v.ID, v.Tasks[0].ID, "complete")},
		{"POST", fmt.Sprintf("/api/views/%d/rollback", v.ID)},
		{"GET", f.viewsPath()},
	} {
		rec := testutil.DoRequestWithRole(t, f.router, c.method, c.path, nil, foreignOwner, foreignTenant, auth.RoleOwner)
		if rec.Code != http.StatusNotFound {
			t.Errorf("another org's owner %s %s = %d, want 404", c.method, c.path, rec.Code)
		}
	}
	// A linguist with no task of the view does not read it.
	stranger := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-refuse-stranger@test.com", "pw", ling)
	if code, _ := f.as(t, stranger.ID, ling, "GET", fmt.Sprintf("/api/views/%d", v.ID), nil); code != http.StatusNotFound {
		t.Errorf("a linguist outside the view reads it: %d", code)
	}
	if code, _ := f.as(t, f.ling1, ling, "GET", fmt.Sprintf("/api/views/%d", v.ID), nil); code != http.StatusOK {
		t.Errorf("a linguist of the view cannot read it: %d", code)
	}
}

// A joined task is shared like a split task: no single, bulk or default
// assign, no split into parts, and no Complete step of its own.
func TestIntegrationViewInitialTaskRefusesItsOwnWork(t *testing.T) {
	f := newViewFixture(t, "view-initial")
	v := f.standard(t)
	owner := auth.RoleOwner
	// The multi-file editor names each file's view, so it offers no
	// Complete step for it.
	index := fmt.Sprintf("/api/projects/%d/editor/index?jobs=%d,%d,%d", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2])
	if code, body := f.as(t, f.owner, owner, "GET", index, nil); code != http.StatusOK || strings.Count(body, fmt.Sprintf(`"step_task_view_id":%d`, v.ID)) != 3 {
		t.Errorf("editor index = %d, want each of the 3 files to name view %d: %.400s", code, v.ID, body)
	}
	stepPath := fmt.Sprintf("/api/jobs/%d/workflow/steps/%d", f.jobs[0], f.translate[0])
	cases := []struct {
		name, method, path string
		body               any
		code               int
	}{
		{"assign step", "POST", stepPath + "/assign", map[string]any{"user_id": f.ling1}, 400},
		{"assign job", "POST", fmt.Sprintf("/api/jobs/%d/assign", f.jobs[0]), map[string]any{"user_id": f.ling1}, 400},
		{"bulk assign", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", f.projectID), map[string]any{"task_ids": []int64{f.translate[0]}, "user_id": f.ling1}, 400},
		{"split", "PUT", stepPath + "/parts", map[string]any{"parts": []map[string]any{{"start_position": 0}, {"start_position": 1}}}, 400},
		{"merge", "PUT", stepPath + "/parts", map[string]any{"parts": []map[string]any{}}, 400},
		{"complete step", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.jobs[0]), map[string]any{}, 409},
	}
	for _, c := range cases {
		if code, body := f.as(t, f.owner, owner, c.method, c.path, c.body); code != c.code {
			t.Errorf("%s on a joined task = %d, want %d: %s", c.name, code, c.code, body)
		}
	}
	if s := f.taskStatus(t, f.translate[0]); s != "in_progress" {
		t.Errorf("joined task after the refusals = %s, want in_progress", s)
	}
}

// Cancel view removes the view and its tasks; translations go back, and the
// joined tasks are normal again: nobody on them, assignable.
func TestIntegrationViewCancel(t *testing.T) {
	f := newViewFixture(t, "view-cancel")
	v := f.standard(t)
	before, beforeStatus := f.text(t, "A0"), f.status(t, "A0")
	f.draftOwn(t)
	if code, body := f.as(t, f.owner, auth.RoleProjectManager, "POST", fmt.Sprintf("/api/views/%d/rollback", v.ID), nil); code != http.StatusOK {
		t.Fatalf("cancel by a manager = %d: %s", code, body)
	}
	var left int
	if err := f.pool.QueryRow(context.Background(), `SELECT (SELECT count(*) FROM task_views) + (SELECT count(*) FROM task_view_members)
		+ (SELECT count(*) FROM task_view_tasks) + (SELECT count(*) FROM task_view_rows)
		+ (SELECT count(*) FROM task_view_snapshots)`).Scan(&left); err != nil {
		t.Fatal(err)
	}
	if left != 0 {
		t.Errorf("%d view rows left after the cancel", left)
	}
	// Cancelling drops the view's work: A0 is back as it was when the view
	// was built, text and status, and its history says why.
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the cancel = %q, want %q from before the view", got, before)
	}
	if got := f.status(t, "A0"); got != beforeStatus {
		t.Errorf("A0's status after the cancel = %s, want %s", got, beforeStatus)
	}
	var restored int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM translation_history
		WHERE translation_id = $1 AND details->>'source' = 'filtered_view_cancel' AND created_by = $2`, f.tr["A0"], f.owner).Scan(&restored); err != nil {
		t.Fatal(err)
	}
	if restored != 1 {
		t.Errorf("history rows for A0's restore = %d, want 1", restored)
	}
	if code, body := f.as(t, f.ling1, auth.RoleLinguist, "GET", fmt.Sprintf("/api/jobs/%d", f.jobs[0]), nil); code != http.StatusForbidden && code != http.StatusNotFound {
		t.Errorf("the view's linguist still opens the job: %d %s", code, body)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.jobs[0], f.translate[0]), map[string]any{"user_id": f.ling2}); code != http.StatusOK {
		t.Errorf("assign after the cancel = %d: %s", code, body)
	}
	var events int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type IN ('workflow.filtered_view_created', 'workflow.filtered_view_rolled_back')`, f.projectID).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 2 {
		t.Errorf("project events for create and cancel = %d, want 2", events)
	}
}
