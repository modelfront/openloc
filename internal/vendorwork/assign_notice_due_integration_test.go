package vendorwork_test

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"
)

// A vendor's member given a task hears of the date they work to: the due date
// the vendor set in the same write, never the client's deadline, which the
// vendor's members do not see.
func TestIntegrationVendorAssignNoticeNamesTheVendorDueDate(t *testing.T) {
	f := newNoticeFixture(t)
	ctx := context.Background()
	clientDue := time.Now().Add(30 * 24 * time.Hour).UTC().Truncate(time.Minute)
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET deadline = $1 WHERE id = $2`, clientDue, f.translation); err != nil {
		t.Fatal(err)
	}
	f.do(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation),
		map[string]any{"vendor_org_id": f.vendor.ID})
	f.waitNotices(t, f.vPM, 1)

	vendorDue := time.Now().Add(10 * 24 * time.Hour).UTC().Truncate(time.Minute)
	f.do(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID, "due_date": vendorDue.Format(time.RFC3339)})
	f.waitNotices(t, f.vLing, 1)

	var preview string
	if err := f.pool.QueryRow(ctx, `SELECT body_preview FROM notifications WHERE user_id = $1`, f.vLing.ID).Scan(&preview); err != nil {
		t.Fatal(err)
	}
	if want := vendorDue.Format("Jan 2, 2006"); !strings.Contains(preview, want) {
		t.Errorf("the notice says %q, want the vendor's due date %s in it", preview, want)
	}
	if leak := clientDue.Format("Jan 2, 2006"); strings.Contains(preview, leak) {
		t.Errorf("the notice says %q: it names the client's deadline %s", preview, leak)
	}
}
