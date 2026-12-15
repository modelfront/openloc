package workflow_test

import (
	"context"
	"fmt"
	"net/http"
	"sort"
	"strings"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// cancel cancels the view as its project's manager.
func (f viewFixture) cancel(t *testing.T, viewID int64) (int, string) {
	t.Helper()
	return f.as(t, f.owner, auth.RoleProjectManager, "POST", fmt.Sprintf("/api/views/%d/rollback", viewID), nil)
}

// viewCount is how many views the fixture's project has.
func (f viewFixture) viewCount(t *testing.T) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM task_views WHERE project_id = $1`, f.projectID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// Once every task of the view is completed its files have moved on, maybe
// under a later step's linguist: cancelling then would undo their input, so
// it is refused and the view stays.
func TestIntegrationViewCancelRefusedOnceDone(t *testing.T) {
	f := newViewFixture(t, "view-cancel-done")
	v := f.standard(t)
	f.completeAll(t, v)
	for i := range f.review {
		if s := f.taskStatus(t, f.review[i]); s != "in_progress" {
			t.Fatalf("job %c's Review = %s, want in_progress (the view is done)", 'A'+i, s)
		}
	}
	// The reads the pages poll say the view is done, so they offer no
	// cancel and stop waiting for its files.
	if got := f.get(t, v.ID, ""); got.DoneAt == nil {
		t.Error("the done view's done_at is null")
	}
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/projects/%d/tasks", f.projectID), nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var tasks struct {
		Data []struct {
			ID       int64 `json:"id"`
			MovedOn  bool  `json:"task_view_moved_on"`
			ViewTask int64 `json:"task_view_id"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &tasks)
	rows := 0
	for _, row := range tasks.Data {
		if row.ViewTask != v.ID {
			continue
		}
		rows++
		if !row.MovedOn {
			t.Errorf("task %d of the done view says its files have not moved on", row.ID)
		}
	}
	if rows < len(v.Members) {
		t.Errorf("task rows of the view = %d, want one per joined task (%d)", rows, len(v.Members))
	}
	code, body := f.cancel(t, v.ID)
	if code != http.StatusBadRequest || !strings.Contains(body, "moved on") {
		t.Errorf("cancel of a done view = %d %s, want 400 saying its files moved on", code, body)
	}
	if n := f.viewCount(t); n != 1 {
		t.Errorf("views after the refused cancel = %d, want 1", n)
	}
}

// split marks the view as having a segment split since it began, as a
// split does (this fixture's files cannot be split through the route; the
// route itself is tested in internal/segmentedit).
func (f viewFixture) split(t *testing.T, viewID int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), `UPDATE task_views SET segments_changed_at = now() WHERE id = $1`, viewID); err != nil {
		t.Fatal(err)
	}
}

// A segment of the view's files split or joined after the view was built has
// no copy to go back to: Cancel view is refused at once with the reason, and
// a delete of a job or a file of the view is refused with it and deletes
// nothing. The view stays ready with its work.
func TestIntegrationViewCancelRefusedAfterSplit(t *testing.T) {
	f := newViewFixture(t, "view-cancel-split")
	v := f.standard(t)
	f.draftOwn(t)
	f.split(t, v.ID)
	refused := func(what string, code int, body string) {
		t.Helper()
		if code != http.StatusBadRequest || !strings.Contains(body, "split or joined") {
			t.Errorf("%s after a split = %d %s, want 400 naming the split", what, code, body)
		}
	}
	code, body := f.cancel(t, v.ID)
	refused("cancel", code, body)
	code, body = f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/jobs/%d", f.jobs[1]), nil)
	refused("delete job B", code, body)
	code, body = f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/projects/%d/files/%d", f.projectID, f.files[2]), nil)
	refused("delete file C", code, body)
	if got := f.get(t, v.ID, ""); got.State != "ready" || len(got.Members) != 3 {
		t.Errorf("view after the refusals = %s with %d files, want ready with 3", got.State, len(got.Members))
	}
	var jobs int
	if err := f.pool.QueryRow(context.Background(), `SELECT count(*) FROM jobs WHERE id = ANY($1)`, f.jobs[:]).Scan(&jobs); err != nil {
		t.Fatal(err)
	}
	if jobs != 3 {
		t.Errorf("jobs after the refused deletes = %d, want 3", jobs)
	}
	if text := f.text(t, "A0"); text != "Wiederholt" {
		t.Errorf("A0 after the refusals = %q, want the view's work kept", text)
	}
}

// The copy a view takes of each translation keeps every column that makes up
// a segment's state. A column added to translations must be kept by the copy
// (migration, InsertTaskViewSnapshot and RestoreTaskViewSnapshotBatch) or named
// here as left out, or a cancel would leave it as the view's work set it.
func TestIntegrationViewSnapshotCoversTranslations(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	columns := func(table string) map[string]bool {
		rows, err := pool.Query(context.Background(),
			`SELECT column_name FROM information_schema.columns WHERE table_schema = current_schema() AND table_name = $1`, table)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]bool{}
		for rows.Next() {
			var c string
			if err := rows.Scan(&c); err != nil {
				t.Fatal(err)
			}
			out[c] = true
		}
		return out
	}
	// Who the row is, when it was written, and a pipeline's in-flight marker:
	// none of them is the segment's state.
	leftOut := map[string]bool{"id": true, "segment_id": true, "target_language": true, "created_at": true, "updated_at": true, "in_flight_phase": true}
	kept := columns("task_view_snapshots")
	var missing []string
	for c := range columns("translations") {
		if !kept[c] && !leftOut[c] {
			missing = append(missing, c)
		}
	}
	sort.Strings(missing)
	if len(missing) > 0 {
		t.Errorf("translations columns the view copy neither keeps nor leaves out: %v", missing)
	}
}

// Deleting a file of a view in progress cancels the view first, in the same
// transaction: no view points at a deleted file, and the view's other files
// go back to how they were, like a cancel. A view already done is left; the
// file goes as any other.
func TestIntegrationViewDeleteFileCancelsView(t *testing.T) {
	f := newViewFixture(t, "view-delete-file")
	f.standard(t)
	before := f.text(t, "A0")
	f.draftOwn(t)
	if code, body := f.as(t, f.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/jobs/%d", f.jobs[1]), nil); code != http.StatusNoContent {
		t.Fatalf("delete job B = %d %s", code, body)
	}
	if n := f.viewCount(t); n != 0 {
		t.Errorf("views after deleting one of its files = %d, want 0", n)
	}
	if got := f.text(t, "A0"); got != before {
		t.Errorf("A0 after the delete = %q, want %q from before the view", got, before)
	}

	g := newViewFixture(t, "view-delete-done")
	w := g.standard(t)
	g.completeAll(t, w)
	if code, body := g.as(t, g.owner, auth.RoleOwner, "DELETE", fmt.Sprintf("/api/jobs/%d", g.jobs[1]), nil); code != http.StatusNoContent {
		t.Fatalf("delete a file of a done view = %d %s", code, body)
	}
	if n := g.viewCount(t); n != 1 {
		t.Errorf("views after deleting a file of a done view = %d, want 1", n)
	}
}

// A cancel puts back which task's AI sent a segment, with the score that
// task's run wrote.
func TestIntegrationViewCancelRestoresTheSendingTask(t *testing.T) {
	f := newViewFixture(t, "view-cancel-sent")
	v := f.standard(t)
	sentBy := func() *int64 {
		t.Helper()
		var id *int64
		if err := f.pool.QueryRow(context.Background(), `SELECT ai_sent_step_id FROM translations WHERE id = $1`, f.tr["A0"]).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	before := sentBy()
	// The view's AI run scores the segment and marks it sent.
	if _, err := f.pool.Exec(context.Background(), `UPDATE translations SET ai_sent_step_id = $2, qe_note = '12' WHERE id = $1`, f.tr["A0"], f.review[0]); err != nil {
		t.Fatal(err)
	}
	if code, body := f.cancel(t, v.ID); code != http.StatusOK {
		t.Fatalf("cancel = %d %s", code, body)
	}
	if got := sentBy(); (got == nil) != (before == nil) || (got != nil && *got != *before) {
		t.Errorf("sent by %v after the cancel, want %v from before the view", got, before)
	}
}
