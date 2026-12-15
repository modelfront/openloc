package attachbatch_test

import (
	"testing"

	"openloc/internal/attachbatch"
	"openloc/internal/testutil"
)

// At a plan limit each row fails with the limit's message; the run itself
// succeeds, so the queue does not retry it.
func TestIntegrationAttachBatchPlanLimitFailsRows(t *testing.T) {
	f := newFixture(t)
	b := f.batch(t, f.newFile(t, "one.txt", "One\n"), f.newFile(t, "two.txt", "Two\n"))
	f.files.SetPlanLimits(&testutil.PlanLimit{Reached: true})
	f.run(t, f.tenant.ID, b.ID)

	got := f.get(t, b.ID)
	for i, row := range got.Files {
		if row.Status != attachbatch.StatusFailed || row.Error != testutil.PlanLimitMessage || row.FileID != nil {
			t.Errorf("row %d = %+v, want failed with the limit's message", i, row)
		}
	}
	if got.Status != attachbatch.StatusDone {
		t.Errorf("batch = %s, want done", got.Status)
	}
	if names := f.projectFiles(t); len(names) != 0 {
		t.Errorf("an organization at its limit got files: %v", names)
	}
}
