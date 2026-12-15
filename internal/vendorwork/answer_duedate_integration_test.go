package vendorwork_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"
)

// vendorDeadline is the task's vendor due date, nil when it has none.
func (f vendorFixture) vendorDeadline(t *testing.T, id int64) *time.Time {
	t.Helper()
	var at *time.Time
	if err := f.pool.QueryRow(context.Background(), `SELECT vendor_deadline FROM job_step_assignments WHERE id = $1`, id).Scan(&at); err != nil {
		t.Fatal(err)
	}
	return at
}

// A task the vendor gave its own due date can still be declined: the date
// goes with the vendor.
func TestIntegrationDeclineDropsTheVendorDueDate(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	due := time.Now().Add(72 * time.Hour).UTC().Truncate(time.Second)
	want(t, "set the due date", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": due.Format(time.RFC3339)}), http.StatusOK)
	if got := f.vendorDeadline(t, f.translation); got == nil || !got.Equal(due) {
		t.Fatalf("vendor due date %v, want %v", got, due)
	}

	want(t, "decline", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/decline",
		map[string]any{"task_ids": []int64{f.translation}, "reason": "No reviewer"}), http.StatusOK)
	if got := f.vendorDeadline(t, f.translation); got != nil {
		t.Fatalf("a declined task kept the vendor's due date %v", got)
	}
	wantAnswer(t, "the declined task", f.answer(t, f.translation), "declined")
}

// Approving a proposed deadline earlier than the vendor's own due date moves
// that date back to it, and the vendor's managers hear of it as of any other
// deadline change.
func TestIntegrationApprovedProposalMovesTheVendorDueDate(t *testing.T) {
	f := newNoticeFixture(t)
	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID})
	f.waitNotices(t, f.vPM, 1)
	ownDue := time.Now().Add(8 * 24 * time.Hour).UTC().Truncate(time.Second)
	proposed := time.Now().Add(5 * 24 * time.Hour).UTC().Truncate(time.Second)
	f.do(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/due-date",
		map[string]any{"task_ids": []int64{f.translation}, "due_date": ownDue.Format(time.RFC3339)})
	f.do(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/propose-deadline",
		map[string]any{"task_ids": []int64{f.translation}, "deadline": proposed.Format(time.RFC3339)})

	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/vendor-deadline", f.job.ID, f.translation), map[string]any{"approve": true})
	if got := f.vendorDeadline(t, f.translation); got == nil || !got.Equal(proposed) {
		t.Fatalf("vendor due date after approving %v, want the approved deadline %v", got, proposed)
	}
	got := f.waitNotices(t, f.vPM, 3)
	events := map[string]bool{}
	for _, n := range got {
		if n.tenant != f.vendor.ID {
			t.Fatalf("a notice outside the vendor org: %+v", n)
		}
		events[n.event] = true
	}
	if !events["vendor_deadline_moved"] || !events["vendor_deadline_answered"] {
		t.Fatalf("the vendor manager's notices: %+v, want the verdict and the moved due date", got)
	}
}
