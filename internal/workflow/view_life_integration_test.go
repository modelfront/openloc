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
	"openloc/internal/testutil/apptest"
)

// createdStatus reads one created task's status and linguist.
func (f viewFixture) createdStatus(t *testing.T, id int64) (string, *int64) {
	t.Helper()
	var s string
	var who *int64
	if err := f.pool.QueryRow(context.Background(), `SELECT status, assigned_to FROM task_view_tasks WHERE id = $1`, id).Scan(&s, &who); err != nil {
		t.Fatal(err)
	}
	return s, who
}

// A manager reopens a completed task while its files are still on the
// view's step, and its linguist writes its rows again. A manager gives an
// open task another linguist and due date; the new linguist is told.
func TestIntegrationViewReopenAndReassign(t *testing.T) {
	f := newViewFixture(t, "view-reopen")
	router, _ := apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	f.router = router
	v := f.standard(t)
	reps, tm := taskOf(t, v, "repetitions"), taskOf(t, v, "tm_match")
	draft := fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[0], f.tr["A0"])
	if code, body := f.as(t, f.ling1, auth.RoleLinguist, "POST", f.taskPath(v.ID, reps.ID, "complete"), nil); code != http.StatusOK {
		t.Fatalf("complete = %d %s", code, body)
	}
	if code, _ := f.as(t, f.ling1, auth.RoleLinguist, "PUT", draft, map[string]any{"human_text": "Spät"}); code != http.StatusForbidden {
		t.Fatalf("draft in a completed task = %d, want 403", code)
	}
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(v.ID, reps.ID, "reopen"), nil); code != http.StatusOK {
		t.Fatalf("reopen = %d %s", code, body)
	}
	if s, _ := f.createdStatus(t, reps.ID); s != "open" {
		t.Errorf("task after the reopen = %q, want open", s)
	}
	if code, body := f.as(t, f.ling1, auth.RoleLinguist, "PUT", draft, map[string]any{"human_text": "Wieder"}); code != http.StatusOK {
		t.Errorf("draft after the reopen = %d %s, want 200", code, body)
	}

	code, body := f.as(t, f.owner, auth.RoleOwner, "PATCH", f.taskPath(v.ID, tm.ID, ""), map[string]any{"assigned_to": f.ling3, "deadline": "2030-01-02T15:00:00Z"})
	if code != http.StatusOK {
		t.Fatalf("reassign = %d %s", code, body)
	}
	var due time.Time
	var who *int64
	if err := f.pool.QueryRow(context.Background(), `SELECT deadline, assigned_to FROM task_view_tasks WHERE id = $1`, tm.ID).Scan(&due, &who); err != nil {
		t.Fatal(err)
	}
	if who == nil || *who != f.ling3 || !due.Equal(time.Date(2030, 1, 2, 15, 0, 0, 0, time.UTC)) {
		t.Errorf("task after the change: linguist %v, due %v; want ling3 and 2030-01-02 15:00 UTC", who, due)
	}
	testutil.WaitFor(t, func() bool {
		rows, err := f.q.ListNotifications(context.Background(), db.ListNotificationsParams{UserID: f.ling3, TenantID: f.tenantID, PageLimit: 10})
		return err == nil && len(rows) == 2 && strings.Contains(rows[0].Subject, "1 task in a view")
	}, "the new linguist's notice")
}

// Removing a member gives their open view tasks back to nobody. A clear
// that sends a finished job back to its first step reopens the view's tasks
// holding its segments.
func TestIntegrationViewMemberRemovedAndClear(t *testing.T) {
	f := newViewFixture(t, "view-clear")
	v := f.standard(t)
	reps, tm, rest := taskOf(t, v, "repetitions"), taskOf(t, v, "tm_match"), taskOf(t, v, "rest")
	if code, body := f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/members/%d", f.ling1), nil); code != http.StatusOK && code != http.StatusNoContent {
		t.Fatalf("remove ling1 = %d %s", code, body)
	}
	if _, who := f.createdStatus(t, reps.ID); who != nil {
		t.Errorf("ling1's task after they left = %v, want nobody", *who)
	}
	for _, task := range []viewTaskJSON{reps, tm, rest} {
		if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(v.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
	advanceWith(t, f.router, f.jobs[2], map[string]any{}, f.owner, f.tenantID) // C's Review: the workflow ends
	if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", fmt.Sprintf("/api/jobs/%d/clear-translations", f.jobs[2]), map[string]any{"scope": "all"}); code != http.StatusOK {
		t.Fatalf("clear job C = %d %s", code, body)
	}
	// C holds TM (C1) and rest (C0) rows, no repetitions.
	if s, _ := f.createdStatus(t, tm.ID); s != "open" {
		t.Errorf("TM task after clearing C = %q, want open", s)
	}
	if s, _ := f.createdStatus(t, rest.ID); s != "open" {
		t.Errorf("rest task after clearing C = %q, want open", s)
	}
	if s, _ := f.createdStatus(t, reps.ID); s != "completed" {
		t.Errorf("repetitions after clearing C = %q, want completed", s)
	}
}

// A view on the Review step: when the last joined task starts, the view's
// linguists are told it is ready.
func TestIntegrationViewReadyNotice(t *testing.T) {
	f := newViewFixture(t, "view-ready")
	router, _ := apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	f.router = router
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling2},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	subjects := func(userID int64) []string {
		rows, err := f.q.ListNotifications(context.Background(), db.ListNotificationsParams{UserID: userID, TenantID: f.tenantID, PageLimit: 20})
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, r := range rows {
			out = append(out, r.Subject)
		}
		return out
	}
	testutil.WaitFor(t, func() bool { return len(subjects(f.ling2)) == 1 }, "the assignment notice")
	for _, j := range f.jobs {
		advanceWith(t, f.router, j, map[string]any{}, f.owner, f.tenantID)
	}
	for _, u := range []int64{f.ling1, f.ling2} {
		testutil.WaitFor(t, func() bool {
			got := subjects(u)
			return len(got) == 2 && strings.HasPrefix(got[0], "Ready to start: Review")
		}, fmt.Sprintf("user %d's ready notice", u))
	}
}

// A customer's edit of their finished portal request whose last step went
// through a view reopens that step and the view's tasks holding the job's
// segments; the joined task gets no assignee, not even the customer.
func TestIntegrationViewEditReopensTheViewTasks(t *testing.T) {
	f := newViewFixture(t, "view-edit")
	customer := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-edit-customer@test.com", "pw", auth.RoleCustomer)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET created_via = 'portal', created_by = $2 WHERE id = $1`, f.projectID, customer.ID); err != nil {
		t.Fatal(err)
	}
	for _, j := range f.jobs {
		advanceWith(t, f.router, j, map[string]any{}, f.owner, f.tenantID)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", f.viewsPath(), map[string]any{
		"task_ids": f.review[:], "tasks": []map[string]any{{"kind": "repetitions", "assigned_to": f.ling1}},
		"rest": map[string]any{"assigned_to": f.ling2},
	}, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	for _, task := range resp.Data.Tasks {
		if code, body := f.as(t, f.owner, auth.RoleOwner, "POST", f.taskPath(resp.Data.ID, task.ID, "complete"), nil); code != http.StatusOK {
			t.Fatalf("complete %s = %d %s", task.Kind, code, body)
		}
	}
	if s := f.taskStatus(t, f.review[2]); s != "completed" {
		t.Fatalf("C's Review after the view = %q, want completed", s)
	}
	if code, body := f.as(t, customer.ID, auth.RoleCustomer, "PUT", fmt.Sprintf("/api/files/%d/translations/%d/draft", f.files[2], f.tr["C0"]), map[string]any{"human_text": "Korrektur"}); code != http.StatusOK {
		t.Fatalf("the customer's edit of the finished job = %d %s", code, body)
	}
	if s := f.taskStatus(t, f.review[2]); s != "in_progress" {
		t.Errorf("C's Review after the edit = %q, want in_progress", s)
	}
	rest := taskOf(t, resp.Data, "rest")
	if s, _ := f.createdStatus(t, rest.ID); s != "open" {
		t.Errorf("the rest task holding C's segments after the edit = %q, want open", s)
	}
	task, err := f.q.GetCurrentStepForJob(context.Background(), f.review[2])
	if err != nil {
		t.Fatal(err)
	}
	if task.AssignedTo != nil {
		t.Errorf("the reopened joined task has assignee %d, want none", *task.AssignedTo)
	}
}

// Who reads a view: a manager, a linguist with a task of it, and a linguist
// with a task of the org's own on one of its jobs at any step; not a
// linguist with neither. Another org reaches nothing: not the preview of
// this org's tasks, nor a task of this org's view named under its own view.
func TestIntegrationViewReadAndOtherOrg(t *testing.T) {
	f := newViewFixture(t, "view-read")
	v := f.standard(t)
	reviewer := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-read-reviewer@test.com", "pw", auth.RoleLinguist)
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2`, reviewer.ID, f.review[0]); err != nil {
		t.Fatal(err)
	}
	stranger := testutil.SeedUserWithRole(t, f.q, f.tenantID, "view-read-stranger@test.com", "pw", auth.RoleLinguist)
	path := fmt.Sprintf("/api/views/%d", v.ID)
	if code, _ := f.as(t, reviewer.ID, auth.RoleLinguist, "GET", path, nil); code != http.StatusOK {
		t.Errorf("the linguist of a later task on a joined job reads the view: %d, want 200", code)
	}
	if code, _ := f.as(t, stranger.ID, auth.RoleLinguist, "GET", path, nil); code != http.StatusNotFound {
		t.Errorf("a linguist with no task of the view's jobs reads it: %d, want 404", code)
	}

	foreignOwner, foreignTenant := testutil.RegisterUser(t, f.q, "view-read-other")
	other := testutil.SeedProject(t, f.q, foreignTenant, "foreign", "en", []string{"de"})
	otherFile := testutil.SeedFile(t, f.q, other.ID, "x.txt", db.FileFormatTxt)
	otherJob := testutil.SeedJob(t, f.q, otherFile.ID, "de")
	for pos := int32(0); pos < 2; pos++ {
		seg := testutil.SeedSegment(t, f.q, otherFile.ID, "Same again", pos)
		testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	}
	otherTask := testutil.SeedJobStep(t, f.q, other.SettingsProfileID, otherJob.ID, &foreignOwner)
	foreign := func(method, path string, body any) int {
		return testutil.DoRequestWithRole(t, f.router, method, path, body, foreignOwner, foreignTenant, auth.RoleOwner).Code
	}
	if code := foreign("POST", fmt.Sprintf("/api/projects/%d/views/preview", other.ID), map[string]any{
		"task_ids": f.translate[:], "filters": []map[string]any{{"kind": "repetitions"}},
	}); code != http.StatusNotFound {
		t.Errorf("another org's preview of this org's tasks = %d, want 404", code)
	}
	if code := foreign("POST", fmt.Sprintf("/api/projects/%d/views/match-spread", other.ID), map[string]any{
		"task_ids": f.translate[:],
	}); code != http.StatusNotFound {
		t.Errorf("another org's match spread of this org's tasks = %d, want 404", code)
	}
	rec := testutil.DoRequestWithRole(t, f.router, "POST", fmt.Sprintf("/api/projects/%d/views", other.ID), map[string]any{
		"task_ids": []int64{otherTask}, "tasks": []map[string]any{{"kind": "repetitions"}},
	}, foreignOwner, foreignTenant, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var foreignView struct {
		Data viewJSON `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &foreignView)
	reps := taskOf(t, v, "repetitions")
	for _, action := range []string{"complete", "reopen", "reimport"} {
		if code := foreign("POST", fmt.Sprintf("/api/views/%d/tasks/%d/%s", foreignView.Data.ID, reps.ID, action), nil); code != http.StatusNotFound {
			t.Errorf("%s of this org's task under another org's view = %d, want 404", action, code)
		}
	}
	// The download and the upload of a task's XLIFF: another org's manager
	// reaches neither this org's view nor its task under their own view.
	for _, p := range []string{
		fmt.Sprintf("/api/views/%d/tasks/%d/export", v.ID, reps.ID),
		fmt.Sprintf("/api/views/%d/tasks/%d/export", foreignView.Data.ID, reps.ID),
	} {
		if code := foreign("GET", p, nil); code != http.StatusNotFound {
			t.Errorf("another org's GET %s = %d, want 404", p, code)
		}
	}
	if code := foreign("POST", fmt.Sprintf("/api/views/%d/tasks/%d/reimport", v.ID, reps.ID), nil); code != http.StatusNotFound {
		t.Errorf("another org's update from file of this org's view task = %d, want 404", code)
	}
	// This org's task named under the foreign view's id, by this org's manager.
	if code, body := f.as(t, f.owner, auth.RoleOwner, "GET", fmt.Sprintf("/api/views/%d/tasks/%d/export", foreignView.Data.ID, reps.ID), nil); code != http.StatusNotFound {
		t.Errorf("a task named under another view's id = %d %s, want 404", code, body)
	}
	if s, who := f.createdStatus(t, reps.ID); s != "open" || who == nil || *who != f.ling1 {
		t.Errorf("this org's task after the probes = %q held by %v, want open and ling1's", s, who)
	}
}
