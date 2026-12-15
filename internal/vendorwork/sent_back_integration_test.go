package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
)

// returnedRow is a task of the vendor's Tasks list, as far as a return goes.
type returnedRow struct {
	ID               int64   `json:"step_assignment_id"`
	AssignedTo       *int64  `json:"assigned_to"`
	ReturnedAt       *string `json:"vendor_returned_at"`
	ReturnedFromName string  `json:"returned_from_name"`
	ReturnReason     *string `json:"vendor_return_reason"`
	ReturnNote       *string `json:"vendor_return_note"`
}

func (f actingFixture) returnedTasks(t *testing.T, as, view string) []returnedRow {
	t.Helper()
	u, role := f.vLing, "linguist"
	if as == "admin" {
		u, role = f.vAdmin, "admin"
	}
	r := f.as(t, u, f.vendor, role, "GET", "/api/vendor-work/tasks?view="+view, nil)
	want(t, "tasks "+view, r, http.StatusOK)
	var out struct {
		Data []returnedRow `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &out); err != nil {
		t.Fatal(err)
	}
	return out.Data
}

func (f actingFixture) returnedCount(t *testing.T) int {
	t.Helper()
	r := f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks/returned-count", nil)
	want(t, "returned count", r, http.StatusOK)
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

// noticesQuoting counts the notices of one person in one organization whose
// row holds text.
func (f actingFixture) noticesQuoting(t *testing.T, userID, tenantID int64, text string) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications n WHERE n.user_id = $1 AND n.tenant_id = $2 AND n::text LIKE '%' || $3 || '%'`,
		userID, tenantID, text).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return n
}

// deliverAndReject has the vendor deliver its Translation task, and the
// client send the job back from Review with reason.
func (f actingFixture) deliverAndReject(t *testing.T, reason string) {
	t.Helper()
	f.handInAndDeliver(t)
	want(t, "the client sends the job back", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID), map[string]any{"reason": reason}), http.StatusOK)
}

// A client sending the job back to a vendor's task hands it to the vendor's
// admins and project managers: the task leaves its linguist, who cannot open
// it and hears nothing; the managers read the client's reason on the Sent
// back list and in their notice. What a manager passes on with the task is
// all the linguist reads; the client's own words never reach them.
func TestIntegrationClientRejectionGoesToTheVendorsManagers(t *testing.T) {
	f := newHandInFixture(t)
	f.named(t)
	const reason, note = "The tone is too formal for this customer", "Please make the greeting warmer"
	f.deliverAndReject(t, reason)
	steps := fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID)

	// The task is the vendor's, in progress, with nobody on it.
	if got := f.task(t, f.translation); got.Status != "in_progress" || got.VendorTenantID == nil || *got.VendorTenantID != f.vendor.ID || got.AssignedTo != nil {
		t.Fatalf("the reopened task is %+v, want in progress with the vendor and nobody on it", got)
	}
	wantRefused(t, "the linguist opens the job", f.as(t, f.vLing, f.vendor, "linguist", "GET", steps, nil), "vendor_task_required")
	if mine := f.returnedTasks(t, "linguist", "mine"); len(mine) != 0 {
		t.Errorf("the linguist's list has the sent-back task: %+v", mine)
	}

	// The managers see it on the Sent back list, with why and who had it.
	back := f.returnedTasks(t, "admin", "returned")
	if len(back) != 1 || back[0].ID != f.translation || back[0].ReturnedAt == nil || back[0].ReturnedFromName != "Vera Vendor" ||
		back[0].ReturnReason == nil || *back[0].ReturnReason != reason || back[0].ReturnNote != nil {
		t.Fatalf("sent back list: %+v", back)
	}
	if queued := f.returnedTasks(t, "admin", "queued"); len(queued) != 0 {
		t.Errorf("the sent-back task is also in the Unassigned list: %+v", queued)
	}
	if n := f.returnedCount(t); n != 1 {
		t.Errorf("returned count %d, want 1", n)
	}
	testutil.WaitFor(t, func() bool {
		return f.noticesQuoting(t, f.vAdmin.ID, f.vendor.ID, reason) == 1 && f.noticesQuoting(t, f.vPM.ID, f.vendor.ID, reason) == 1
	}, "the managers' sent-back notices")
	testutil.Settle()
	if n := f.noticeCount(t, f.vLing.ID, f.vendor.ID, "rejection"); n != 0 {
		t.Errorf("the linguist got %d sent-back notices", n)
	}

	// A manager passes it on with a comment of their own.
	want(t, "pass on", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID, "note": note}), http.StatusOK)
	if n := f.returnedCount(t); n != 0 {
		t.Errorf("returned count %d after passing on", n)
	}
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", steps, nil)
	want(t, "the linguist's steps", r, http.StatusOK)
	if !strings.Contains(r.body, fmt.Sprintf(`"vendor_return_note":%q`, note)) {
		t.Errorf("the linguist's steps lack the manager's comment: %s", r.body)
	}
	if strings.Contains(r.body, "too formal") {
		t.Errorf("the linguist's steps carry the client's reason: %s", r.body)
	}
	mine := f.returnedTasks(t, "linguist", "mine")
	if len(mine) != 1 || mine[0].ReturnNote == nil || *mine[0].ReturnNote != note || mine[0].ReturnReason != nil || mine[0].ReturnedFromName != "" {
		t.Errorf("the linguist's task: %+v, want the manager's comment and nothing of the client's", mine)
	}
	testutil.WaitFor(t, func() bool { return f.noticesQuoting(t, f.vLing.ID, f.vendor.ID, note) == 1 }, "the linguist's notice with the manager's comment")
	testutil.Settle()
	if n := f.noticesQuoting(t, f.vLing.ID, f.vendor.ID, "too formal"); n != 0 {
		t.Errorf("%d of the linguist's notices quote the client's reason", n)
	}

	// The manager reads both; the client reads its own reason and nothing of
	// the vendor's.
	r = f.as(t, f.vAdmin, f.vendor, "admin", "GET", steps, nil)
	want(t, "the manager's steps", r, http.StatusOK)
	if !strings.Contains(r.body, "too formal") || !strings.Contains(r.body, note) {
		t.Errorf("the manager's steps lack the client's reason or the comment passed on: %s", r.body)
	}
	r = f.as(t, f.owner, f.client, "owner", "GET", steps, nil)
	want(t, "the client's steps", r, http.StatusOK)
	if !strings.Contains(r.body, "too formal") {
		t.Errorf("the client's steps lost its own reason: %s", r.body)
	}
	if strings.Contains(r.body, "warmer") || strings.Contains(r.body, `"vendor_returned_at":"`) {
		t.Errorf("the client's steps carry the vendor's record of the return: %s", r.body)
	}

	// The return ends with the round of work: delivered again, nothing of it is left.
	f.handInAndDeliver(t)
	if f.returnLeft(t, f.translation) != 0 {
		t.Error("the delivered task still carries the return")
	}
}

// A vendor's own reviewer sending the job back to the vendor's linguist is
// the vendor's own business: the linguist keeps the task, hears of it and
// reads their colleague's reason.
func TestIntegrationVendorsOwnRejectionGoesStraightToItsLinguist(t *testing.T) {
	f := newHandInFixture(t)
	f.named(t)
	f.handInAndDeliver(t)
	// The vendor holds the Review step too, with its admin on it.
	want(t, "send Review to the vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign Review", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.review}, "user_id": f.vAdmin.ID}), http.StatusOK)

	const reason = "Two numbers differ from the source"
	want(t, "the vendor's reviewer sends it back", f.as(t, f.vAdmin, f.vendor, "admin", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID), map[string]any{"reason": reason}), http.StatusOK)

	if got := f.task(t, f.translation); got.Status != "in_progress" || got.AssignedTo == nil || *got.AssignedTo != f.vLing.ID {
		t.Fatalf("the reopened task is %+v, want in progress with the linguist", got)
	}
	if back := f.returnedTasks(t, "admin", "returned"); len(back) != 0 {
		t.Errorf("the Sent back list holds a task its linguist has: %+v", back)
	}
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, "the linguist's steps", r, http.StatusOK)
	if !strings.Contains(r.body, fmt.Sprintf(`"vendor_return_note":%q`, reason)) {
		t.Errorf("the linguist's steps lack their colleague's reason: %s", r.body)
	}
	testutil.WaitFor(t, func() bool { return f.noticeCount(t, f.vLing.ID, f.vendor.ID, "rejection") == 1 }, "the linguist's sent-back notice")

	// The reason is the vendor's internal note: the client reads it neither on
	// the job's steps nor in the project's history.
	r = f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, "the client's steps", r, http.StatusOK)
	if strings.Contains(r.body, "Two numbers differ") {
		t.Errorf("the client's steps carry the vendor's own reason: %s", r.body)
	}
	var rejected, quoted int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE event_type = 'workflow.step_rejected'),
		        count(*) FILTER (WHERE details::text LIKE '%Two numbers differ%')
		 FROM project_events WHERE project_id = $1`, f.project.ID).Scan(&rejected, &quoted); err != nil {
		t.Fatal(err)
	}
	if rejected != 1 {
		t.Fatalf("%d step-rejected events in the project's history, want 1", rejected)
	}
	if quoted != 0 {
		t.Error("the project's history quotes the vendor's own reason")
	}

	// The vendor's own project page still says why: its managers read the
	// reason on the step that sent the job back.
	r = f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil)
	want(t, "the vendor's project page", r, http.StatusOK)
	if !strings.Contains(r.body, fmt.Sprintf(`"rejection_reason":%q`, reason)) {
		t.Errorf("the vendor's project page lost its own reviewer's reason: %s", r.body)
	}

	// Giving the task to someone else with no comment of one's own keeps what
	// the colleague wrote.
	want(t, "reassign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vPM.ID}), http.StatusOK)
	var note *string
	if err := f.pool.QueryRow(context.Background(), `SELECT vendor_return_note FROM job_step_assignments WHERE id = $1`, f.translation).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note == nil || *note != reason {
		t.Errorf("after the reassignment the task's comment is %v, want the colleague's reason", note)
	}
}

// returnLeft counts what is left of a return on a task: 0 when it ended.
func (f actingFixture) returnLeft(t *testing.T, id int64) int {
	t.Helper()
	var left int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM job_step_assignments WHERE id = $1
		 AND (vendor_returned_at IS NOT NULL OR vendor_returned_from IS NOT NULL OR vendor_return_reason IS NOT NULL OR vendor_return_note IS NOT NULL)`,
		id).Scan(&left); err != nil {
		t.Fatal(err)
	}
	return left
}

// A return ends when the task leaves the vendor: the client giving it to one
// of its own people takes nothing of the vendor's record along.
func TestIntegrationReturnEndsWhenTheTaskLeavesTheVendor(t *testing.T) {
	f := newHandInFixture(t)
	f.deliverAndReject(t, "Wrong terms")
	if f.returnLeft(t, f.translation) != 1 {
		t.Fatal("the sent-back task carries no return")
	}
	want(t, "the client takes the task", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"user_id": f.inLinguist.ID}), http.StatusOK)
	if got := f.task(t, f.translation); got.VendorTenantID != nil {
		t.Fatalf("the task is still the vendor's: %+v", got)
	}
	if f.returnLeft(t, f.translation) != 0 {
		t.Error("the task the client took still carries the vendor's return")
	}
}

// The comment passed on is checked like any note, and means something only on
// a task that was sent back.
func TestIntegrationPassOnCommentIsChecked(t *testing.T) {
	f := newHandInFixture(t)
	assign := func(note string) *testRec {
		return f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
			map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID, "note": note})
	}
	// Not sent back: the comment is dropped.
	want(t, "a comment on a task that was not sent back", assign("Start with the glossary"), http.StatusOK)
	var note *string
	if err := f.pool.QueryRow(context.Background(), `SELECT vendor_return_note FROM job_step_assignments WHERE id = $1`, f.translation).Scan(&note); err != nil {
		t.Fatal(err)
	}
	if note != nil {
		t.Errorf("a task that was not sent back carries the comment %q", *note)
	}

	f.deliverAndReject(t, "Wrong terms")
	want(t, "a comment that is too long", assign(strings.Repeat("a", 4001)), http.StatusBadRequest)
	if got := f.task(t, f.translation); got.AssignedTo != nil {
		t.Errorf("a refused pass-on assigned the task to %d", *got.AssignedTo)
	}
}

// On the vendor's project page, the step that sent a job back shows a reason
// only when there is one: a comment the vendor's manager passes on after the
// client sent the job back without a reason is not the reason.
func TestIntegrationPassedOnCommentIsNotTheRejectionReason(t *testing.T) {
	f := newHandInFixture(t)
	f.handInAndDeliver(t)
	// The vendor holds the Review step too; the client sends the job back
	// from it, with no reason.
	want(t, "send Review to the vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign Review", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.review}, "user_id": f.vAdmin.ID}), http.StatusOK)
	want(t, "the client sends the job back", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID), map[string]any{}), http.StatusOK)
	if back := f.returnedTasks(t, "admin", "returned"); len(back) != 1 || back[0].ID != f.translation {
		t.Fatalf("sent back list: %+v", back)
	}
	want(t, "pass on", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID, "note": "Please recheck the numbers"}), http.StatusOK)

	r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil)
	want(t, "the vendor's project page", r, http.StatusOK)
	if strings.Contains(r.body, `"rejection_reason":"Please recheck the numbers"`) {
		t.Errorf("the vendor's project page shows the comment passed on as the reason the client gave: %s", r.body)
	}
}
