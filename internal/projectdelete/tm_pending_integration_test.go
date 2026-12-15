package projectdelete_test

import (
	"context"
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectdelete"
	"openloc/internal/testutil"
)

// Purging a deleted project deletes its pending TM entries and keeps its
// confirmed ones, whose project link clears.
func TestIntegrationProjectPurge_DropsPendingTMEntries(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	_, tenantID := testutil.RegisterUser(t, q, "tmpending")
	s := seedProject(t, pool, q, tenantID, "Pending", 1, "de")
	tm := testutil.SeedTM(t, q, tenantID, "Purge TM")
	for _, status := range []string{"pending", "confirmed"} {
		testutil.Exec(t, pool, `
			INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
			                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
			VALUES ($1, 'en', 'de', 'Hello', 'Hallo', md5('Hello'), md5('Hallo'), '', '', '', $2::tm_entry_status, $3, 'editor')`,
			tm.ID, status, s.project.ID)
	}
	markDeleted(t, q, tenantID, s.project.ID)

	if err := projectdelete.New(pool, nil).Purge(context.Background(), tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	pending := testutil.CountRows(t, pool, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND status = 'pending'`, tm.ID)
	unlinked := testutil.CountRows(t, pool, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND status = 'confirmed' AND project_id IS NULL`, tm.ID)
	if pending != 0 || unlinked != 1 {
		t.Fatalf("after the purge: %d pending entries (want 0), %d confirmed entries without a project (want 1)", pending, unlinked)
	}
}

// The purge's link step clears the confirmed entries' project link of the
// deleted project only, in batches, while the project row still exists: no
// other project's entry loses its link.
func TestIntegrationProjectPurge_TMLinkStepClearsOnlyTheDeletedProject(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "tmlinks")
	gone := seedProject(t, pool, q, tenantID, "Gone", 1, "de")
	kept := seedProject(t, pool, q, tenantID, "Kept", 1, "de")
	tm := testutil.SeedTM(t, q, tenantID, "Links TM")
	for i, projectID := range []int64{gone.project.ID, gone.project.ID, kept.project.ID} {
		testutil.Exec(t, pool, `
			INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
			                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
			VALUES ($1, 'en', 'de', $2, 'x', md5($2), md5('x'), '', '', '', 'confirmed', $3, 'editor')`,
			tm.ID, fmt.Sprintf("Source %d", i), projectID)
	}
	markDeleted(t, q, tenantID, gone.project.ID)

	for {
		n, err := q.PurgeDeletedProjectTMLinkBatch(ctx, db.PurgeDeletedProjectTMLinkBatchParams{ProjectID: gone.project.ID, Lim: 1})
		if err != nil {
			t.Fatal(err)
		}
		if n == 0 {
			break
		}
	}
	linked := func(projectID int64) int64 {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM translation_memory WHERE tm_id = $1 AND project_id = $2`, tm.ID, projectID)
	}
	if g, k := linked(gone.project.ID), linked(kept.project.ID); g != 0 || k != 1 {
		t.Fatalf("entries linked to the deleted project %d (want 0), to the kept one %d (want 1)", g, k)
	}
	if n, err := q.PurgeDeletedProjectTMLinkBatch(ctx, db.PurgeDeletedProjectTMLinkBatchParams{ProjectID: kept.project.ID, Lim: 10}); err != nil || n != 0 {
		t.Fatalf("link step on a live project cleared %d links (err %v), want 0", n, err)
	}
}
