package attachbatch_test

import (
	"context"
	"strings"
	"testing"

	"openloc/internal/attachbatch"
)

// A project completed while a batch waits fails each row with the reason;
// the run itself succeeds, so the queue does not retry it.
func TestIntegrationAttachBatchCompletedProjectFailsRows(t *testing.T) {
	f := newFixture(t)
	b := f.batch(t, f.newFile(t, "one.txt", "One\n"), f.newFile(t, "two.txt", "Two\n"))
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = 'completed' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	f.run(t, f.tenant.ID, b.ID)

	got := f.get(t, b.ID)
	for i, row := range got.Files {
		if row.Status != attachbatch.StatusFailed || !strings.Contains(row.Error, "completed") || row.FileID != nil {
			t.Errorf("row %d = %+v, want failed with a reason that names the completed project", i, row)
		}
	}
	if got.Status != attachbatch.StatusDone {
		t.Errorf("batch = %s, want done", got.Status)
	}
	if names := f.projectFiles(t); len(names) != 0 {
		t.Errorf("a completed project got files: %v", names)
	}
}
