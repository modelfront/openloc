package vendorwork_test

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

// noticeFixture is a vendorFixture whose router writes notifications.
type noticeFixture struct {
	vendorFixture
	router http.Handler
}

func newNoticeFixture(t *testing.T) noticeFixture {
	t.Helper()
	f := noticeFixture{vendorFixture: newVendorFixture(t)}
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	return f
}

func (f noticeFixture) do(t *testing.T, u db.User, tenant db.Tenant, role, method, path string, body any) {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, f.router, method, path, body, u.ID, tenant.ID, role)
	if rec.Code != http.StatusOK {
		t.Fatalf("%s %s: %d %s", method, path, rec.Code, rec.Body.String())
	}
}

type notice struct {
	tenant int64
	event  string
}

// notices is what u has had, oldest first.
func (f noticeFixture) notices(t *testing.T, u db.User) []notice {
	t.Helper()
	rows, err := f.pool.Query(context.Background(), `SELECT tenant_id, event_type FROM notifications WHERE user_id = $1 ORDER BY id`, u.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []notice
	for rows.Next() {
		var n notice
		if err := rows.Scan(&n.tenant, &n.event); err != nil {
			t.Fatal(err)
		}
		out = append(out, n)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return out
}

// wantAssignment checks u's newest assignment notice names the step and the
// task's file.
func (f noticeFixture) wantAssignment(t *testing.T, u db.User, event, step string) {
	t.Helper()
	var subject string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT subject FROM notifications WHERE user_id = $1 AND event_type = $2 ORDER BY id DESC LIMIT 1`, u.ID, event).Scan(&subject); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(subject, step) || !strings.Contains(subject, "handbook.txt") {
		t.Errorf("the assignment notice says %q, want the %s step of handbook.txt", subject, step)
	}
}

// waitNotices waits until u has n notices and returns them: notices go out
// on a detached goroutine.
func (f noticeFixture) waitNotices(t *testing.T, u db.User, n int) []notice {
	t.Helper()
	testutil.WaitFor(t, func() bool { return len(f.notices(t, u)) >= n }, fmt.Sprintf("%d notices for %s", n, u.Email))
	return f.notices(t, u)
}

// A task entering the vendor's queue rings its enabled admins and project
// managers, in the vendor org; an assignment rings the member there.
func TestIntegrationVendorTaskNotices(t *testing.T) {
	f := newNoticeFixture(t)
	pmOff := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "pm-off@vendor.test", "pw", "project_manager")
	if _, err := f.pool.Exec(context.Background(), `UPDATE memberships SET disabled_at = now() WHERE user_id = $1`, pmOff.ID); err != nil {
		t.Fatal(err)
	}
	received := notice{f.vendor.ID, "vendor_task_received"}

	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID})
	for _, u := range []db.User{f.vAdmin, f.vPM} {
		if got := f.waitNotices(t, u, 1); len(got) != 1 || got[0] != received {
			t.Fatalf("%s's notices: %+v, want one %+v", u.Email, got, received)
		}
	}

	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID})
	if got := f.waitNotices(t, f.vLing, 1); len(got) != 1 || got[0] != (notice{f.vendor.ID, "assignment"}) {
		t.Fatalf("the member's notices: %+v, want one assignment in the vendor org", got)
	}
	f.wantAssignment(t, f.vLing, "assignment", "Translation")
	for _, u := range []db.User{pmOff, f.vNoPair, f.otherAdmin, f.owner} {
		if got := f.notices(t, u); len(got) != 0 {
			t.Errorf("%s got notices: %+v", u.Email, got)
		}
	}
}

// A bulk assignment tells the member about the tasks that are newly theirs:
// for one task in a project an assignment, or a heads-up when its step waits
// for an earlier one; the count for several; nothing for a task they already
// had.
func TestIntegrationVendorBulkAssignNotices(t *testing.T) {
	f := newNoticeFixture(t)
	second := testutil.SeedProject(t, f.q, f.client.ID, "Second", "en", []string{"de"})
	var queued []int64
	for i := 0; i < 2; i++ {
		file := testutil.SeedFile(t, f.q, second.ID, fmt.Sprintf("second-%d.txt", i), db.FileFormatTxt)
		job := testutil.SeedJob(t, f.q, file.ID, "de")
		ids := testutil.SeedWorkflow(t, f.q, second.SettingsProfileID, job.ID,
			testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})
		queued = append(queued, ids[0])
	}
	for _, id := range append([]int64{f.translation, f.review}, queued...) {
		if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = $2`, f.vendor.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID})
	f.waitNotices(t, f.vLing, 1)

	f.do(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": append([]int64{f.translation, f.review}, queued...), "user_id": f.vLing.ID})
	f.waitNotices(t, f.vLing, 3)
	testutil.Settle()
	got := f.notices(t, f.vLing)
	assignments, received := 0, 0
	for _, n := range got[1:] {
		if n.tenant != f.vendor.ID {
			t.Fatalf("a notice outside the vendor org: %+v", n)
		}
		switch n.event {
		case "assignment_upcoming":
			assignments++
		case "vendor_task_received":
			received++
		}
	}
	if len(got) != 3 || assignments != 1 || received != 1 {
		t.Fatalf("the member's notices after the bulk assignment: %+v, want one heads-up (Handbook's Review, waiting for Translation) and one count (Second)", got[1:])
	}
	f.wantAssignment(t, f.vLing, "assignment_upcoming", "Review")
	var count string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT subject FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_received'`, f.vLing.ID).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if want := "2 tasks"; !strings.Contains(count, want) {
		t.Errorf("the count notice says %q, want %q in it", count, want)
	}
}

// A decline and a deadline proposal ring whoever sent the task, in the
// client org; with no sender (a step's default), the project's creator. The
// client's verdict on a deadline rings the vendor's managers. Nobody else
// hears of it.
func TestIntegrationVendorAnswerNotices(t *testing.T) {
	f := newNoticeFixture(t)
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.test", "pw", "project_manager")
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET created_by = $1 WHERE id = $2`, pm.ID, f.project.ID); err != nil {
		t.Fatal(err)
	}
	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID})
	// The Review task reaches the vendor through its step's default: no sender.
	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.review); err != nil {
		t.Fatal(err)
	}
	f.waitNotices(t, f.vAdmin, 1)
	f.waitNotices(t, f.vPM, 1)

	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/propose-deadline",
		map[string]any{"task_ids": []int64{f.translation}, "deadline": time.Now().Add(96 * time.Hour).UTC().Format(time.RFC3339)})
	if got := f.waitNotices(t, f.owner, 1); got[0] != (notice{f.client.ID, "vendor_deadline_proposed"}) {
		t.Fatalf("the sender's notices: %+v, want a proposal in the client org", got)
	}
	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/vendor-deadline", f.job.ID, f.translation), map[string]any{"approve": true})
	// Each manager has had one notice so far: the task arriving.
	for _, u := range []db.User{f.vAdmin, f.vPM} {
		if got := f.waitNotices(t, u, 2); got[1] != (notice{f.vendor.ID, "vendor_deadline_answered"}) {
			t.Fatalf("%s's notices: %+v, want the verdict in the vendor org", u.Email, got)
		}
	}

	f.do(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/decline",
		map[string]any{"task_ids": []int64{f.review}, "reason": "Out of scope"})
	if got := f.waitNotices(t, pm, 1); got[0] != (notice{f.client.ID, "vendor_task_declined"}) {
		t.Fatalf("the project creator's notices: %+v, want a decline in the client org", got)
	}
	var preview string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT body_preview FROM notifications WHERE user_id = $1 AND event_type = 'vendor_task_declined'`, pm.ID).Scan(&preview); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(preview, "Vendor One") || !strings.Contains(preview, "Out of scope") || strings.Contains(preview, "pm@vendor") {
		t.Errorf("the decline notice says %q, want the vendor and the reason, never its member", preview)
	}
	testutil.Settle()
	if got := f.notices(t, f.owner); len(got) != 1 {
		t.Errorf("the owner heard of the other task's decline: %+v", got)
	}
	for _, u := range []db.User{f.vLing, f.inLinguist, f.otherAdmin} {
		if got := f.notices(t, u); len(got) != 0 {
			t.Errorf("%s got notices: %+v", u.Email, got)
		}
	}
}

// A vendor admin who takes tasks from the queue themself is not told about
// them: one task, or several of a project.
func TestIntegrationVendorSelfAssignNoNotice(t *testing.T) {
	f := newNoticeFixture(t)
	for _, id := range []int64{f.translation, f.review} {
		if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = $2`, f.vendor.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vAdmin.ID})
	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation, f.review}, "user_id": f.vPM.ID})
	f.waitNotices(t, f.vPM, 1)
	f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation, f.review}, "user_id": f.vAdmin.ID})
	testutil.Settle()
	if got := f.notices(t, f.vAdmin); len(got) != 0 {
		t.Errorf("the admin assigned the tasks to themself and got notices: %+v", got)
	}
}
