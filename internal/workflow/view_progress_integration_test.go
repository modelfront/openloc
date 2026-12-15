package workflow_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// freshConfirmed counts each created task's confirmed segments from the rows
// themselves: what the stored counters must always equal.
func (f viewFixture) freshConfirmed(t *testing.T, viewID int64) map[int64]int32 {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `
		SELECT task_view_task_of(m.job_step_assignment_id, s.position), COUNT(*) FILTER (WHERE t.status <> 'needs_review')
		FROM task_view_members m
		JOIN job_step_assignments jsa ON jsa.id = m.job_step_assignment_id
		JOIN jobs j ON j.id = jsa.job_id
		JOIN segments s ON s.file_id = j.file_id
		JOIN translations t ON t.segment_id = s.id AND t.target_language = j.target_language
		WHERE m.task_view_id = $1 GROUP BY 1`, viewID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	out := map[int64]int32{}
	for rows.Next() {
		var id int64
		var n int32
		if err := rows.Scan(&id, &n); err != nil {
			t.Fatal(err)
		}
		out[id] = n
	}
	return out
}

// storedConfirmed reads each created task's confirmed segments as the view's
// progress shows them.
func (f viewFixture) storedConfirmed(t *testing.T, viewID int64) map[int64]int32 {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, "GET", fmt.Sprintf("/api/views/%d?progress=1", viewID), nil, f.owner, f.tenantID, auth.RoleOwner)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var resp struct {
		Data struct {
			Tasks []struct {
				ID        int64 `json:"id"`
				Confirmed int32 `json:"confirmed"`
			} `json:"tasks"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	out := map[int64]int32{}
	for _, task := range resp.Data.Tasks {
		out[task.ID] = task.Confirmed
	}
	return out
}

// The confirmed counters follow every write that changes whether a row is
// confirmed: a confirm, a draft over a confirmed row, a clear, a
// propagation across files, a segment split and its join.
func TestIntegrationViewConfirmedCountersFollowWrites(t *testing.T) {
	f := newViewFixture(t, "view-progress")
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET segment_key = 'line:' || (position + 1) WHERE file_id = $1`, f.files[0]); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE translations SET status = 'approved' WHERE id = $1`, f.tr["B1"]); err != nil {
		t.Fatal(err)
	}
	v := f.standard(t)
	check := func(step string) {
		t.Helper()
		fresh, stored := f.freshConfirmed(t, v.ID), f.storedConfirmed(t, v.ID)
		for _, task := range v.Tasks {
			if fresh[task.ID] != stored[task.ID] {
				t.Errorf("after %s: %s task stores %d confirmed, the rows say %d", step, task.Kind, stored[task.ID], fresh[task.ID])
			}
		}
	}
	check("the build")
	owner := func(method, path string, body any) {
		t.Helper()
		if code, resp := f.as(t, f.owner, auth.RoleOwner, method, path, body); code != http.StatusOK {
			t.Fatalf("%s %s = %d %s", method, path, code, resp)
		}
	}
	filesA := fmt.Sprintf("/api/files/%d/translations", f.files[0])
	owner("PUT", fmt.Sprintf("%s/%d", filesA, f.tr["A0"]), map[string]any{"human_text": "Wiederholt"})
	check("a confirm")
	owner("PUT", fmt.Sprintf("%s/%d/draft", filesA, f.tr["A0"]), map[string]any{"human_text": "Wiederholt neu"})
	check("a draft over a confirmed row")
	owner("PUT", fmt.Sprintf("%s/%d", filesA, f.tr["A0"]), map[string]any{"human_text": "Wiederholt"})
	owner("POST", fmt.Sprintf("/api/projects/%d/editor/propagate?jobs=%d,%d,%d", f.projectID, f.jobs[0], f.jobs[1], f.jobs[2]), map[string]any{
		"source_text": "Repeated line", "target_language": "de", "human_text": "Wiederholt", "exclude_id": f.tr["A0"],
	})
	check("a propagation across files")
	owner("POST", fmt.Sprintf("/api/files/%d/translations/%d/clear", f.files[1], f.tr["B1"]), nil)
	check("a clear")
	owner("PUT", fmt.Sprintf("%s/%d", filesA, f.tr["A1"]), map[string]any{"human_text": "Alpha DE"})
	updatedAt := func(id int64) string {
		var ts time.Time
		if err := f.pool.QueryRow(ctx, `SELECT updated_at FROM translations WHERE id = $1`, id).Scan(&ts); err != nil {
			t.Fatal(err)
		}
		return ts.Format(time.RFC3339Nano)
	}
	owner("POST", fmt.Sprintf("/api/jobs/%d/segments/split", f.jobs[0]), map[string]any{"translation_id": f.tr["A1"], "offset": 2, "expected_updated_at": updatedAt(f.tr["A1"])})
	check("a segment split")
	var pieces []int64
	rows, err := f.pool.Query(ctx, `SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1 AND s.position = 1 AND t.target_language = 'de' ORDER BY s.sub_position`, f.files[0])
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		pieces = append(pieces, id)
	}
	rows.Close()
	if len(pieces) != 2 {
		t.Fatalf("pieces after the split = %v, want 2", pieces)
	}
	owner("POST", fmt.Sprintf("/api/jobs/%d/segments/join", f.jobs[0]), map[string]any{"rows": []map[string]any{
		{"translation_id": pieces[0], "expected_updated_at": updatedAt(pieces[0])},
		{"translation_id": pieces[1], "expected_updated_at": updatedAt(pieces[1])},
	}})
	check("a join")
}

// progressRows reads the view's stored counter rows, to see that nothing
// changed.
func (f viewFixture) progressRows(t *testing.T, viewID int64) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `
		SELECT COALESCE(string_agg(p.job_step_assignment_id || ':' || p.task_view_task_id || '=' || p.confirmed, ',' ORDER BY 1), '')
		FROM task_view_progress p JOIN task_view_tasks vt ON vt.id = p.task_view_task_id
		WHERE vt.task_view_id = $1`, viewID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}

// A write that commits after the build counted, but whose trigger ran while
// the view was still being created, is counted by the recount once the view
// is ready. Here the trigger is kept from seeing the ready view by setting
// the view back to creating for the write; the retried build recounts.
func TestIntegrationViewRecountsAfterTheBuild(t *testing.T) {
	f := newQueuedFixture(t, "view-recount")
	ctx := context.Background()
	v := f.standard(t)
	build := f.queue.tasks[0]
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	f.straddle(t, v.ID, f.tr["A0"], f.tr["B2"], f.tr["C1"])
	if err := f.mux.ProcessTask(ctx, build); err != nil {
		t.Fatalf("build again: %v", err)
	}
	if !f.countsMatch(t, v) {
		t.Error("the retried build did not recount")
	}
}

// Bulk writes to a file in no view leave the counters as they are.
func TestIntegrationViewCountersIgnoreFilesInNoView(t *testing.T) {
	f := newViewFixture(t, "view-progress-other")
	ctx := context.Background()
	v := f.standard(t)
	file := testutil.SeedFile(t, f.q, f.projectID, "view-progress-other-D.txt", db.FileFormatTxt)
	testutil.SeedJob(t, f.q, file.ID, "de")
	for pos := range 50 {
		sg := testutil.SeedSegment(t, f.q, file.ID, fmt.Sprintf("Line %d", pos), int32(pos))
		testutil.SeedTranslation(t, f.q, sg.ID, "de", db.TranslationStatusNeedsReview)
	}
	before := f.progressRows(t, v.ID)
	if before == "" {
		t.Fatal("the view stores no counters")
	}
	for _, stmt := range []string{
		`UPDATE translations t SET status = 'approved' FROM segments s WHERE s.id = t.segment_id AND s.file_id = $1`,
		`DELETE FROM translations t USING segments s WHERE s.id = t.segment_id AND s.file_id = $1`,
	} {
		if _, err := f.pool.Exec(ctx, stmt, file.ID); err != nil {
			t.Fatalf("%s: %v", stmt, err)
		}
		if after := f.progressRows(t, v.ID); after != before {
			t.Errorf("counters after %q = %s, want %s", stmt, after, before)
		}
	}
}

// straddle changes rows' status the way a write whose trigger ran while the
// view was being created does: the counters do not see it.
func (f viewFixture) straddle(t *testing.T, viewID int64, ids ...int64) {
	t.Helper()
	ctx := context.Background()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE task_views SET state = 'creating' WHERE id = $1`, []any{viewID}},
		{`UPDATE translations SET status = 'approved' WHERE id = ANY($1)`, []any{ids}},
		{`UPDATE task_views SET state = 'ready' WHERE id = $1`, []any{viewID}},
	} {
		if _, err := f.pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// countsMatch reports whether every created task stores what its rows say.
func (f viewFixture) countsMatch(t *testing.T, v viewJSON) bool {
	t.Helper()
	fresh, stored := f.freshConfirmed(t, v.ID), f.storedConfirmed(t, v.ID)
	for _, task := range v.Tasks {
		if fresh[task.ID] != stored[task.ID] {
			return false
		}
	}
	return true
}

// A recount that fails does not keep the linguists from hearing about their
// tasks, and the retried build recounts without telling them again.
func TestIntegrationViewBuildTellsLinguistsOnceThoughRecountFails(t *testing.T) {
	f := newQueuedFixture(t, "view-recount-notice")
	ctx := context.Background()
	v := f.standard(t)
	build := f.queue.tasks[0]
	restore := workflow.FailMemberRecounts(1)
	err := f.mux.ProcessTask(ctx, build)
	restore()
	if err == nil {
		t.Fatal("the build reported no error though a recount failed")
	}
	f.straddle(t, v.ID, f.tr["A0"], f.tr["B2"], f.tr["C1"])
	if err := f.mux.ProcessTask(ctx, build); err != nil {
		t.Fatalf("retried build: %v", err)
	}
	for _, u := range []int64{f.ling1, f.ling2, f.ling3} {
		if n := f.events.to(u); n != 1 {
			t.Errorf("linguist %d got %d notices, want 1", u, n)
		}
	}
	if !f.countsMatch(t, v) {
		t.Error("the retried build did not recount")
	}
}

// The periodic sweep counts a recently ready view again, so a write that
// committed after the build's own recount is counted; a view ready for
// longer than the window is left alone.
func TestIntegrationViewSweepRecountsRecentlyReadyViews(t *testing.T) {
	f := newQueuedFixture(t, "view-sweep-recount")
	ctx := context.Background()
	v := f.standard(t)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	f.straddle(t, v.ID, f.tr["A0"], f.tr["C1"])
	if err := f.mux.ProcessTask(ctx, workflow.NewViewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if !f.countsMatch(t, v) {
		t.Error("the sweep did not recount a view that became ready just now")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE task_views SET ready_at = now() - interval '2 days' WHERE id = $1`, v.ID); err != nil {
		t.Fatal(err)
	}
	f.straddle(t, v.ID, f.tr["B2"])
	if err := f.mux.ProcessTask(ctx, workflow.NewViewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	if f.countsMatch(t, v) {
		t.Error("the sweep recounted a view that has been ready for two days")
	}
}

// A recount locks only the counters of the joined task it counts: a write to
// another joined task's rows goes through, one to its own rows waits.
func TestIntegrationViewRecountLocksOneTask(t *testing.T) {
	f := newViewFixture(t, "view-recount-lock")
	ctx := context.Background()
	f.standard(t)
	held, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = held.Rollback(ctx) }()
	if err := db.New(held).LockTaskViewMemberProgress(ctx, f.translate[0]); err != nil {
		t.Fatal(err)
	}
	write := func(trID int64, timeout string) error {
		tx, err := f.pool.Begin(ctx)
		if err != nil {
			t.Fatal(err)
		}
		defer func() { _ = tx.Rollback(ctx) }()
		if _, err := tx.Exec(ctx, "SET LOCAL lock_timeout = '"+timeout+"'"); err != nil {
			t.Fatal(err)
		}
		if _, err := tx.Exec(ctx, `UPDATE translations SET status = 'approved' WHERE id = $1`, trID); err != nil {
			return err
		}
		return tx.Commit(ctx)
	}
	if err := write(f.tr["B1"], "5s"); err != nil {
		t.Errorf("a write to another task's rows during the recount: %v", err)
	}
	if err := write(f.tr["A2"], "300ms"); err == nil {
		t.Error("a write to the recounted task's rows did not wait for the recount")
	}
}

// The sweep queues one recount per view that became ready within the window,
// and none for a view ready for longer.
func TestIntegrationViewSweepQueuesOneRecountPerView(t *testing.T) {
	f := newViewFixture(t, "view-sweep-queue")
	ctx := context.Background()
	v := f.standard(t)
	queue := &viewQueueStub{}
	mux := asynq.NewServeMux()
	workflow.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), nil).WithViews(queue, nil).RegisterViewHandlers(mux)
	recounts := func() []int64 {
		t.Helper()
		queue.tasks = nil
		if err := mux.ProcessTask(ctx, workflow.NewViewSweepTask()); err != nil {
			t.Fatalf("sweep: %v", err)
		}
		var views []int64
		for _, task := range queue.tasks {
			var p struct {
				ViewID   int64 `json:"view_id"`
				TenantID int64 `json:"tenant_id"`
			}
			if err := json.Unmarshal(task.Payload(), &p); err != nil {
				t.Fatal(err)
			}
			if task.Type() != "filtered-view:recount" || p.TenantID != f.tenantID {
				t.Errorf("the sweep queued %s for tenant %d", task.Type(), p.TenantID)
			}
			views = append(views, p.ViewID)
		}
		return views
	}
	if got := recounts(); len(got) != 1 || got[0] != v.ID {
		t.Errorf("the sweep queued recounts of views %v, want %d once", got, v.ID)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE task_views SET ready_at = now() - interval '2 days' WHERE id = $1`, v.ID); err != nil {
		t.Fatal(err)
	}
	if got := recounts(); len(got) != 0 {
		t.Errorf("the sweep queued recounts of views %v for a view ready two days ago, want none", got)
	}
}

// A recount task with a joined task that fails returns an error, so asynq
// tries it again and reports a failure for good; the next try recounts.
func TestIntegrationViewRecountTaskFailsWithAFailedMember(t *testing.T) {
	f := newQueuedFixture(t, "view-recount-task")
	ctx := context.Background()
	v := f.standard(t)
	if err := f.run(t); err != nil {
		t.Fatalf("build: %v", err)
	}
	body, err := json.Marshal(map[string]int64{"view_id": v.ID, "tenant_id": f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	task := asynq.NewTask("filtered-view:recount", body)
	f.straddle(t, v.ID, f.tr["A0"])
	restore := workflow.FailMemberRecounts(1)
	err = f.mux.ProcessTask(ctx, task)
	restore()
	if err == nil {
		t.Fatal("a recount with a failed joined task reported no error")
	}
	if err := f.mux.ProcessTask(ctx, task); err != nil {
		t.Fatalf("the next try: %v", err)
	}
	if !f.countsMatch(t, v) {
		t.Error("the next try did not recount")
	}
}
