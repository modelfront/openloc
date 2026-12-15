package pipeline_test

import (
	"context"
	"testing"

	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// A segment the uploaded bilingual file marked confirmed
// (confirmed_via='file_import') never reaches the TM through the
// per-segment write; a person's approval in the same file does.
func TestIntegrationSaveToTM_FileImportConfirmationSkipped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	tenantID, fileID, tms := approvedFile(t, pool, q, 2)
	testutil.Exec(t, pool, `UPDATE translations t SET confirmed_via = 'file_import' FROM segments s
		WHERE s.id = t.segment_id AND s.file_id = $1 AND s.segment_key = 'k1'`, fileID)
	id := func(key string) int64 {
		var id int64
		if err := pool.QueryRow(ctx, `SELECT t.id FROM translations t JOIN segments s ON s.id = t.segment_id
			WHERE s.file_id = $1 AND s.segment_key = $2`, fileID, key).Scan(&id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	entries := func() int {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM translation_memory WHERE tm_id = $1`, tms[0].ID).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil)
	if _, err := svc.SaveToTM(ctx, tenantID, id("k1")); err != nil {
		t.Fatalf("SaveToTM file_import: %v", err)
	}
	if n := entries(); n != 0 {
		t.Fatalf("file_import confirmation wrote %d TM entries, want 0", n)
	}
	if _, err := svc.SaveToTM(ctx, tenantID, id("k2")); err != nil {
		t.Fatalf("SaveToTM user: %v", err)
	}
	if n := entries(); n != 1 {
		t.Errorf("user confirmation wrote %d TM entries, want 1", n)
	}
}
