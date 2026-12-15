package vendorwork_test

import (
	"context"
	"testing"
)

// A bare write of assigned_to on a waiting vendor task accepts it, instead of
// failing the rule that only an accepted task goes to one of the vendor's
// people: code that knows nothing of answers can still give a queued task to
// a person.
func TestIntegrationPersonOnWaitingTaskAccepts(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	wantAnswer(t, "a sent task", f.answer(t, f.translation), "waiting")

	if _, err := f.pool.Exec(context.Background(),
		`UPDATE job_step_assignments SET assigned_to = $1 WHERE id = $2 AND vendor_tenant_id = $3`,
		f.vLing.ID, f.translation, f.vendor.ID); err != nil {
		t.Fatalf("a bare assigned_to write: %v", err)
	}
	got := f.answer(t, f.translation)
	wantAnswer(t, "a person given a waiting task", got, "accepted")
	if got.assignedTo == nil || *got.assignedTo != f.vLing.ID {
		t.Errorf("assigned to %v, want the linguist %d", got.assignedTo, f.vLing.ID)
	}
}
