package attachbatch_test

import (
	"testing"

	"openloc/internal/attachbatch"
	"openloc/internal/projectarchive"
	"openloc/internal/testutil"
)

// A project archived while a batch waits fails each row with the archive
// message; the run itself succeeds, so the queue does not retry it.
func TestIntegrationAttachBatchArchivedProjectFailsRows(t *testing.T) {
	f := newFixture(t)
	b := f.batch(t, f.newFile(t, "one.txt", "One\n"), f.newFile(t, "two.txt", "Two\n"))
	testutil.SetProjectArchived(t, f.pool, f.project.ID, true)
	f.run(t, f.tenant.ID, b.ID)

	got := f.get(t, b.ID)
	for i, row := range got.Files {
		if row.Status != attachbatch.StatusFailed || row.Error != projectarchive.Message || row.FileID != nil {
			t.Errorf("row %d = %+v, want failed with %q", i, row, projectarchive.Message)
		}
	}
	if got.Status != attachbatch.StatusDone {
		t.Errorf("batch = %s, want done", got.Status)
	}
	if names := f.projectFiles(t); len(names) != 0 {
		t.Errorf("an archived project got files: %v", names)
	}
}
