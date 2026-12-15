package translation_test

import (
	"context"
	"fmt"
	"reflect"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentbulk"
	"openloc/internal/testutil"
)

// lockedRow seeds a locked translation of a fresh segment in the file.
func (f *lockFixture) lockedRow(t *testing.T, fileID int64, lang, source string) int64 {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, fileID, source, 1)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, lang, db.TranslationStatusApproved)
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE translations SET locked = true, active_text = $1 WHERE id = $2`, source, tr.ID); err != nil {
		t.Fatalf("lock row: %v", err)
	}
	return tr.ID
}

// A bulk unlock touches only the job's own rows. A locked id from the same
// file's other language, another file or another tenant comes back not_found
// and stays locked.
func TestIntegrationBulkUnlock_OnlyJobRows(t *testing.T) {
	f := setupLock(t)
	ctx := context.Background()
	own := f.lockedRow(t, f.fileID, "de", "own")
	sameFileFr := f.lockedRow(t, f.fileID, "fr", "fr row")

	project := testutil.SeedProject(t, f.q, f.tenantID, "Other file", "en", []string{"de"})
	otherFile := testutil.SeedFile(t, f.q, project.ID, "other.txt", db.FileFormatTxt)
	testutil.SeedJob(t, f.q, otherFile.ID, "de")
	otherFileRow := f.lockedRow(t, otherFile.ID, "de", "other file row")

	other := testutil.SeedTenant(t, f.q, "UnlockOtherCo")
	otherProject := testutil.SeedProject(t, f.q, other.ID, "Theirs", "en", []string{"de"})
	theirFile := testutil.SeedFile(t, f.q, otherProject.ID, "theirs.txt", db.FileFormatTxt)
	testutil.SeedJob(t, f.q, theirFile.ID, "de")
	otherTenantRow := f.lockedRow(t, theirFile.ID, "de", "their row")

	rec := f.post(t, fmt.Sprintf("/api/jobs/%d/translations/unlock", f.jobID), f.pmID, "project_manager",
		map[string]any{"translation_ids": []int64{own, sameFileFr, otherFileRow, otherTenantRow}})
	res := decodeResult(t, rec)

	if !reflect.DeepEqual(res.Applied, []int64{own}) {
		t.Errorf("applied = %v, want [%d]", res.Applied, own)
	}
	got := map[int64]segmentbulk.SkipReason{}
	for _, s := range res.Skipped {
		got[s.ID] = s.Reason
	}
	want := map[int64]segmentbulk.SkipReason{
		sameFileFr: segmentbulk.NotFound, otherFileRow: segmentbulk.NotFound, otherTenantRow: segmentbulk.NotFound,
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skipped = %v, want %v", got, want)
	}

	locked := func(id int64) bool {
		var v bool
		if err := f.pool.QueryRow(ctx, `SELECT locked FROM translations WHERE id = $1`, id).Scan(&v); err != nil {
			t.Fatalf("read row %d: %v", id, err)
		}
		return v
	}
	if locked(own) {
		t.Error("the job's own row stayed locked")
	}
	for name, id := range map[string]int64{"same file other language": sameFileFr, "other file": otherFileRow, "other tenant": otherTenantRow} {
		if !locked(id) {
			t.Errorf("row of %s got unlocked", name)
		}
	}
}
