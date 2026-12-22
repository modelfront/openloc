package flarepkg_test

import (
	"context"
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/projectdelete"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// wantZip checks that the zip stored at path is there, or is gone.
func (e *env) wantZip(t *testing.T, what, path string, kept bool) {
	t.Helper()
	_, err := e.store.Download(context.Background(), path)
	if kept && err != nil {
		t.Errorf("%s: zip error %v, want it kept", what, err)
	}
	if !kept && !errors.Is(err, file.ErrBlobNotFound) {
		t.Errorf("%s: zip error %v, want it removed", what, err)
	}
}

// Deleting a project for good removes the stored zips of its packages, a
// replaced one included, and leaves another project's zip. Deleting the
// organization removes that one too.
func TestIntegrationFlarePackage_DeletesRemoveTheStoredZips(t *testing.T) {
	e := newEnv(t, "FlarePkgPurge")
	ctx := context.Background()
	gone := testutil.SeedProject(t, e.q, e.tenant.ID, "Gone", "en", []string{"de"})
	kept := testutil.SeedProject(t, e.q, e.tenant.ID, "Kept", "en", []string{"de"})
	replaced := e.storagePath(t, e.mustUpload(t, gone.ID, "Printer.zip", printerZip(t)).ID)
	waiting := e.storagePath(t, e.mustUpload(t, gone.ID, "Printer.zip", printerZip(t)).ID)
	other := e.storagePath(t, e.mustUpload(t, kept.ID, "Printer.zip", printerZip(t)).ID)

	if n, err := e.q.MarkProjectDeleted(ctx, db.MarkProjectDeletedParams{ID: gone.ID, TenantID: e.tenant.ID}); err != nil || n != 1 {
		t.Fatalf("mark project deleted: rows %d, err %v", n, err)
	}
	if err := projectdelete.New(e.pool, nil).WithStore(e.store).Purge(ctx, e.tenant.ID, gone.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	e.wantZip(t, "replaced package of the purged project", replaced, false)
	e.wantZip(t, "waiting package of the purged project", waiting, false)
	e.wantZip(t, "package of the other project", other, true)
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM flare_packages WHERE project_id = $1`, gone.ID); n != 0 {
		t.Errorf("package rows of the purged project = %d, want 0", n)
	}

	if _, err := e.q.MarkTenantDeleting(ctx, e.tenant.ID); err != nil {
		t.Fatal(err)
	}
	if err := tenantdelete.New(e.pool, nil, nil).WithStore(e.store).Delete(ctx, e.tenant.ID); err != nil {
		t.Fatalf("delete organization: %v", err)
	}
	e.wantZip(t, "package of the deleted organization", other, false)
	if n := testutil.CountRows(t, e.pool, `SELECT count(*) FROM flare_packages WHERE tenant_id = $1`, e.tenant.ID); n != 0 {
		t.Errorf("package rows of the deleted organization = %d, want 0", n)
	}
}
