package flarepkg_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/attachbatch"
	"openloc/internal/file"
	"openloc/internal/testutil"
)

// The batch sweep removes the zip and the row of a package a newer upload
// replaced and of one left waiting for a day. A package waiting for less than
// a day and an imported one stay.
func TestIntegrationFlarePackage_SweepRemovesDiscardedZips(t *testing.T) {
	e := newEnv(t, "FlarePkgSweep")
	ctx := context.Background()
	upload := func(projectID int64) pkgResponse { return e.mustUpload(t, projectID, "Printer.zip", printerZip(t)) }
	first := testutil.SeedProject(t, e.q, e.tenant.ID, "First", "en", []string{"de"})
	replaced := upload(first.ID)
	waiting := upload(first.ID)
	second := testutil.SeedProject(t, e.q, e.tenant.ID, "Second", "en", []string{"de"})
	abandoned := upload(second.ID)
	third := testutil.SeedProject(t, e.q, e.tenant.ID, "Third", "en", []string{"de"})
	imported := upload(third.ID)
	if code, _, body := e.do(t, "POST", fmt.Sprintf("/api/projects/%d/flare-packages/%d/import", third.ID, imported.ID), map[string]any{}); code != http.StatusOK {
		t.Fatalf("import = %d %s", code, body)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE flare_packages SET created_at = now() - interval '25 hours' WHERE id = ANY($1)`, []int64{abandoned.ID, imported.ID}); err != nil {
		t.Fatal(err)
	}
	paths := map[int64]string{}
	for _, id := range []int64{replaced.ID, waiting.ID, abandoned.ID, imported.ID} {
		var p string
		if err := e.pool.QueryRow(ctx, `SELECT storage_path FROM flare_packages WHERE id = $1`, id).Scan(&p); err != nil {
			t.Fatal(err)
		}
		paths[id] = p
	}

	files := file.NewHandler(e.q, e.pool, e.store, &testutil.RecordingEnqueuer{})
	if err := attachbatch.New(e.pool, files, e.store, nil).HandleSweep(ctx, attachbatch.NewSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
	for id, wantKept := range map[int64]bool{replaced.ID: false, abandoned.ID: false, waiting.ID: true, imported.ID: true} {
		var rows int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM flare_packages WHERE id = $1`, id).Scan(&rows); err != nil {
			t.Fatal(err)
		}
		_, err := e.store.Download(ctx, paths[id])
		if wantKept && (rows != 1 || err != nil) {
			t.Errorf("package %d: row %d, zip error %v; want both kept", id, rows, err)
		}
		if !wantKept && (rows != 0 || !errors.Is(err, file.ErrBlobNotFound)) {
			t.Errorf("package %d: row %d, zip error %v; want both removed", id, rows, err)
		}
	}
}
