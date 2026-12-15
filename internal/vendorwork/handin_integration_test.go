package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// handInFixture is an actingFixture whose router writes notifications.
func newHandInFixture(t *testing.T) actingFixture {
	t.Helper()
	f := newActingFixture(t)
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	return f
}

// readyRow is a task of the vendor's Tasks list, as far as a hand-in goes.
type readyRow struct {
	ID          int64   `json:"step_assignment_id"`
	ReadyAt     *string `json:"vendor_ready_at"`
	ReadyByName string  `json:"ready_by_name"`
	ReadyNote   *string `json:"vendor_ready_note"`
	IsLastStep  bool    `json:"is_last_step"`
}

func (f actingFixture) vendorTasks(t *testing.T, as string, view string) []readyRow {
	t.Helper()
	u, role := f.vLing, "linguist"
	if as == "admin" {
		u, role = f.vAdmin, "admin"
	}
	r := f.as(t, u, f.vendor, role, "GET", "/api/vendor-work/tasks?view="+view, nil)
	want(t, "tasks "+view, r, http.StatusOK)
	var out struct {
		Data []readyRow `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func (f actingFixture) readyCount(t *testing.T) int {
	t.Helper()
	r := f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks/ready-count", nil)
	want(t, "ready count", r, http.StatusOK)
	var out struct {
		Data struct {
			Count int `json:"count"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data.Count
}

func (f actingFixture) noticeCount(t *testing.T, userID, tenantID int64, event string) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications WHERE user_id = $1 AND tenant_id = $2 AND event_type = $3`, userID, tenantID, event).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// A vendor's linguist completing a task hands it in: the client's task stays
// in progress and shows nothing of it, the linguist can no longer reach it,
// and the vendor's managers hear of it and see it as ready to deliver.
func TestIntegrationVendorLinguistHandsIn(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)

	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{"comment": "Watch the brand names"})
	want(t, "the linguist completes", r, http.StatusOK)
	if !strings.Contains(r.body, `"handed_in"`) {
		t.Fatalf("the completion was not a hand-in: %s", r.body)
	}
	if got := f.task(t, f.translation); got.Status != "in_progress" {
		t.Fatalf("the client's task is %s, want in_progress", got.Status)
	}

	// The client sees the task in progress and nothing of the hand-in.
	steps := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, "the client's steps", steps, http.StatusOK)
	var listed struct {
		Data []map[string]any `json:"data"`
	}
	if err := json.Unmarshal([]byte(steps.body), &listed); err != nil {
		t.Fatal(err)
	}
	for _, s := range listed.Data {
		for _, k := range []string{"vendor_ready_at", "vendor_ready_by", "vendor_ready_note"} {
			if s[k] != nil {
				t.Errorf("the client sees %s = %v", k, s[k])
			}
		}
	}

	// The linguist's access ends: the editor, completing the job, the list.
	wantRefused(t, "the linguist opens it", f.as(t, f.vLing, f.vendor, "linguist", "GET", index, nil), "vendor_task_required")
	wantRefused(t, "the linguist completes the job", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/complete", f.job.ID), nil), "vendor_task_required")
	if mine := f.vendorTasks(t, "linguist", "mine"); len(mine) != 0 {
		t.Errorf("the linguist's list still has the task: %+v", mine)
	}

	// The vendor's managers see it waiting, with who handed it in and why.
	ready := f.vendorTasks(t, "admin", "ready")
	if len(ready) != 1 || ready[0].ID != f.translation || ready[0].ReadyAt == nil || ready[0].ReadyByName != f.vLing.Name ||
		ready[0].ReadyNote == nil || *ready[0].ReadyNote != "Watch the brand names" {
		t.Fatalf("ready to deliver: %+v", ready)
	}
	if ready[0].IsLastStep {
		t.Error("a task with a Review step after it reads as the job's last step")
	}
	if n := f.readyCount(t); n != 1 {
		t.Errorf("ready count %d, want 1", n)
	}
	want(t, "the admin still opens it", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), http.StatusOK)

	// Another vendor of the same client sees nothing of it, and a linguist
	// has no count.
	sibling, sibAdmin := f.siblingVendor(t, testutil.SeedJob(t, f.q, f.fileID, "fr").ID)
	r = f.as(t, sibAdmin, sibling, "admin", "GET", "/api/vendor-work/tasks/ready-count", nil)
	want(t, "another vendor's count", r, http.StatusOK)
	if !strings.Contains(r.body, `"count":0`) {
		t.Errorf("another vendor counts the hand-in: %s", r.body)
	}
	r = f.as(t, sibAdmin, sibling, "admin", "GET", "/api/vendor-work/tasks?view=ready", nil)
	want(t, "another vendor's ready list", r, http.StatusOK)
	if !strings.Contains(r.body, `"data":[]`) {
		t.Errorf("another vendor lists the hand-in: %s", r.body)
	}
	want(t, "a linguist's count", f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/vendor-work/tasks/ready-count", nil), http.StatusForbidden)

	for _, u := range []struct {
		id   int64
		name string
		want int
	}{{f.vAdmin.ID, "admin", 1}, {f.vPM.ID, "project manager", 1}, {f.vLing.ID, "linguist", 0}, {f.owner.ID, "client owner", 0}} {
		uid, w := u.id, u.want
		if w > 0 {
			testutil.WaitFor(t, func() bool { return f.noticeCount(t, uid, f.vendor.ID, "vendor_task_ready") >= w }, u.name+"'s notice")
		} else {
			testutil.Settle()
		}
		if got := f.noticeCount(t, uid, f.vendor.ID, "vendor_task_ready") + f.noticeCount(t, uid, f.client.ID, "vendor_task_ready"); got != w {
			t.Errorf("%s has %d ready notices, want %d", u.name, got, w)
		}
	}

	// The linguist cannot complete it a second time.
	wantRefused(t, "the linguist completes twice", f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{}), "vendor_task_required")
}

// A manager sends a handed-in task back: the linguist works it again and is
// told. Sending it back again is refused, as is any other vendor or a
// linguist trying it.
func TestIntegrationVendorSendBack(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	sendBack := map[string]any{"task_ids": []int64{f.translation}}
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{}), http.StatusOK)

	want(t, "a linguist sends back", f.as(t, f.vLing, f.vendor, "linguist", "POST", "/api/vendor-work/tasks/send-back", sendBack), http.StatusForbidden)
	want(t, "another vendor sends back", f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", "/api/vendor-work/tasks/send-back", sendBack), http.StatusConflict)

	want(t, "the PM sends back", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/send-back", sendBack), http.StatusOK)
	want(t, "the linguist opens it again", f.as(t, f.vLing, f.vendor, "linguist", "GET", index, nil), http.StatusOK)
	if mine := f.vendorTasks(t, "linguist", "mine"); len(mine) != 1 || mine[0].ReadyAt != nil {
		t.Errorf("the linguist's list: %+v, want the task, not ready", mine)
	}
	if n := f.readyCount(t); n != 0 {
		t.Errorf("ready count %d after the send-back", n)
	}
	testutil.WaitFor(t, func() bool { return f.noticeCount(t, f.vLing.ID, f.vendor.ID, "rejection") == 1 }, "the linguist's sent-back notice")

	want(t, "send back twice", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/send-back", sendBack), http.StatusConflict)
}

// A manager delivers a handed-in task: the client's step completes and the
// next one starts with the manager's comment as its hand-off note, whatever
// the linguist wrote on handing in; the hand-in ends with the step.
func TestIntegrationVendorDelivers(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{"comment": "Watch the brand names"}), http.StatusOK)

	r := f.as(t, f.vAdmin, f.vendor, "admin", "POST", advance, map[string]any{"comment": "Brand names follow your style guide"})
	want(t, "deliver", r, http.StatusOK)
	if !strings.Contains(r.body, `"advanced"`) {
		t.Fatalf("delivery did not advance: %s", r.body)
	}
	if got := f.task(t, f.translation); got.Status != "completed" {
		t.Errorf("the client's task is %s after delivery", got.Status)
	}
	var note *string
	var readyLeft bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT (SELECT handoff_note FROM job_step_assignments WHERE id = $1),
		        EXISTS (SELECT 1 FROM job_step_assignments WHERE id = $2 AND vendor_ready_at IS NOT NULL)`,
		f.review, f.translation).Scan(&note, &readyLeft); err != nil {
		t.Fatal(err)
	}
	wantNote(t, "the next step", note, "Brand names follow your style guide")
	if readyLeft {
		t.Error("the delivered task is still marked ready to deliver")
	}
	if n := f.readyCount(t); n != 0 {
		t.Errorf("ready count %d after delivery", n)
	}
}

// A manager may hand in their own work instead of delivering it, and the
// multi-file editor's Complete hands in a linguist's step too.
func TestIntegrationVendorManagerHandsIn(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	r := f.as(t, f.vAdmin, f.vendor, "admin", "POST", advance, map[string]any{"hand_in": true})
	want(t, "the admin hands in", r, http.StatusOK)
	if !strings.Contains(r.body, `"handed_in"`) {
		t.Fatalf("the admin's hand-in advanced: %s", r.body)
	}
	if n := f.readyCount(t); n != 1 {
		t.Errorf("ready count %d, want 1", n)
	}
	// The other managers hear of it; the one who handed it in does not.
	testutil.WaitFor(t, func() bool { return f.noticeCount(t, f.vPM.ID, f.vendor.ID, "vendor_task_ready") == 1 }, "the PM's ready notice")
	testutil.Settle()
	if n := f.noticeCount(t, f.vAdmin.ID, f.vendor.ID, "vendor_task_ready"); n != 0 {
		t.Errorf("the admin who handed it in got %d ready notices", n)
	}

	g := newHandInFixture(t)
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", g.project.ID, g.job.ID)
	r = g.as(t, g.vLing, g.vendor, "linguist", "POST", complete, map[string]any{"steps": map[string]int64{fmt.Sprint(g.job.ID): g.translation}})
	want(t, "the multi-file Complete", r, http.StatusOK)
	if !strings.Contains(r.body, `"outcome":"handed_in"`) {
		t.Fatalf("the multi-file Complete did not hand in: %s", r.body)
	}
	if got := g.task(t, g.translation); got.Status != "in_progress" {
		t.Errorf("the client's task is %s", got.Status)
	}
}

// A hand-in ends when the task changes under it: the client taking the task
// back to its own linguist leaves nothing waiting for delivery.
func TestIntegrationVendorHandInEndsWithTheTask(t *testing.T) {
	f := newHandInFixture(t)
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	want(t, "the client takes it back", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"user_id": f.inLinguist.ID}), http.StatusOK)
	var ready bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT vendor_ready_at IS NOT NULL OR vendor_ready_by IS NOT NULL OR vendor_ready_note IS NOT NULL FROM job_step_assignments WHERE id = $1`,
		f.translation).Scan(&ready); err != nil {
		t.Fatal(err)
	}
	if ready {
		t.Error("the task the client took back is still handed in")
	}
}

// A vendor's linguist cannot close the job around the hand-in: on the final
// step, completing the job is refused while the step is in progress.
func TestIntegrationVendorLinguistCannotCompleteTheJob(t *testing.T) {
	f := newHandInFixture(t)
	ctx := context.Background()
	f.vendorHoldsFinalStep(t)
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/complete", f.job.ID), nil)
	want(t, "the linguist completes the job", r, http.StatusForbidden)
	var status string
	if err := f.pool.QueryRow(ctx, `SELECT status FROM jobs WHERE id = $1`, f.job.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status == "completed" {
		t.Error("the job was completed past the vendor's managers")
	}
}

// vendorHoldsFinalStep makes the fixture's Review, the job's last step, the
// current step and the vendor's linguist's.
func (f actingFixture) vendorHoldsFinalStep(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, q := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE job_step_assignments SET status = 'completed', completed_at = now() WHERE id = $1`, []any{f.translation}},
		{`UPDATE job_step_assignments SET status = 'in_progress', started_at = now(), vendor_tenant_id = $1, assigned_to = $2 WHERE id = $3`, []any{f.vendor.ID, f.vLing.ID, f.review}},
		{`UPDATE jobs SET current_step_id = $1 WHERE id = $2`, []any{f.review, f.job.ID}},
	} {
		if _, err := f.pool.Exec(ctx, q.sql, q.args...); err != nil {
			t.Fatal(err)
		}
	}
}

// A step that does not run for the job's language is no step of the job: the
// step before it is the job's last, though the project lists a later one.
func TestIntegrationVendorLastStepIsTheJobsOwn(t *testing.T) {
	f := newHandInFixture(t)
	ctx := context.Background()
	// Review runs for French only, so the German job has no task for it.
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET language_scope = 'only', scope_languages = '{fr}' WHERE id = $1`, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `DELETE FROM job_step_assignments WHERE id = $1`, f.review); err != nil {
		t.Fatal(err)
	}
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), nil)
	want(t, "the linguist completes", r, http.StatusOK)
	if !strings.Contains(r.body, `"handed_in"`) {
		t.Fatalf("the completion was not a hand-in: %s", r.body)
	}
	ready := f.vendorTasks(t, "admin", "ready")
	if len(ready) != 1 || ready[0].ID != f.translation {
		t.Fatalf("ready to deliver: %+v", ready)
	}
	if !ready[0].IsLastStep {
		t.Error("the job's only step does not read as its last step: a later step of the project does not run for its language")
	}
}

// Delivering the last step of a job closes the job in the same request: the
// vendor's access ends with the step, so a second request could not.
func TestIntegrationVendorDeliversTheFinalStep(t *testing.T) {
	f := newHandInFixture(t)
	f.vendorHoldsFinalStep(t)
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
	body := map[string]any{"steps": map[string]int64{fmt.Sprint(f.job.ID): f.review}}
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", complete, body)
	want(t, "the linguist hands in", r, http.StatusOK)
	if !strings.Contains(r.body, `"outcome":"handed_in"`) {
		t.Fatalf("the linguist's Complete did not hand in: %s", r.body)
	}
	// The Deliver dialog offers no comment on it: nobody works the job next.
	if ready := f.vendorTasks(t, "admin", "ready"); len(ready) != 1 || !ready[0].IsLastStep {
		t.Errorf("the handed-in final step does not read as the job's last step: %+v", ready)
	}
	r = f.as(t, f.vAdmin, f.vendor, "admin", "POST", complete, body)
	want(t, "the admin delivers", r, http.StatusOK)
	if !strings.Contains(r.body, `"outcome":"completed"`) {
		t.Fatalf("the delivery did not complete the job: %s", r.body)
	}
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM jobs WHERE id = $1`, f.job.ID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "completed" {
		t.Errorf("the job is %s after the last step was delivered", status)
	}
}

// The client completing a handed-in step itself never passes the vendor's
// hand-in comment on: the hand-in is the vendor's own.
func TestIntegrationClientNeverGetsTheHandInComment(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{"comment": "Internal: ask Vera first"}), http.StatusOK)
	want(t, "the client completes it", f.as(t, f.owner, f.client, "owner", "POST", advance, map[string]any{}), http.StatusOK)
	var note *string
	if err := f.pool.QueryRow(context.Background(), `SELECT handoff_note FROM job_step_assignments WHERE id = $1`, f.review).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note != nil {
		t.Errorf("the client's hand-off carries the vendor's comment %q", *note)
	}
}

// The editor tells the vendor's managers a file's step is handed in, so its
// Complete step only delivers; the client's editor never says so.
func TestIntegrationEditorShowsTheHandInToTheVendorOnly(t *testing.T) {
	f := newHandInFixture(t)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	handedIn := func(who string) bool {
		t.Helper()
		r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil)
		if who == "client" {
			r = f.as(t, f.owner, f.client, "owner", "GET", index, nil)
		}
		want(t, who+" opens the editor", r, http.StatusOK)
		var out struct {
			Data struct {
				Files []map[string]any `json:"files"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &out); err != nil {
			t.Fatal(err)
		}
		if len(out.Data.Files) != 1 {
			t.Fatalf("%s: files %+v", who, out.Data.Files)
		}
		return out.Data.Files[0]["step_handed_in"] == true
	}

	if handedIn("vendor") {
		t.Fatal("the step reads as handed in before the hand-in")
	}
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if !handedIn("vendor") {
		t.Error("the vendor's admin does not see the hand-in")
	}
	if handedIn("client") {
		t.Error("the client sees the vendor's hand-in")
	}
}
