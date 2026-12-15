package file_test

import (
	"context"
	"errors"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/projectarchive"
	"openloc/internal/testutil"
)

// liveUploadFixture is a draftUploadFixture whose project is in progress: a
// draft cannot be archived.
func liveUploadFixture(t *testing.T, name string) (draftUploadFixture, context.Context) {
	t.Helper()
	f := newDraftUploadFixture(t, name)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = 'in_progress' WHERE id = $1`, f.draftID); err != nil {
		t.Fatal(err)
	}
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: f.tenant.ID, UserID: f.pm.ID, Role: "project_manager"})
	return f, ctx
}

func (f draftUploadFixture) projectRow(t *testing.T) db.Project {
	t.Helper()
	p, err := f.q.GetProject(context.Background(), db.GetProjectParams{ID: f.draftID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// An upload into a project read as archived is refused before the parse and
// the storage write.
func TestIntegrationIngest_ArchivedProjectRefusedUpFront(t *testing.T) {
	f, ctx := liveUploadFixture(t, "IngestArchivedUpFront")
	testutil.SetProjectArchived(t, f.pool, f.draftID, true)
	h := file.NewHandler(f.q, f.pool, f.store, f.enqueuer)
	stored := f.store.Len()

	_, err := h.Ingest(ctx, f.projectRow(t), "late.txt", []byte("Too late\n"), file.IngestOptions{})
	if !errors.Is(err, projectarchive.ErrArchived) {
		t.Fatalf("upload into an archived project = %v, want ErrArchived", err)
	}
	if got := f.store.Len(); got != stored {
		t.Errorf("stored objects = %d, want %d: a refused upload wrote to storage", got, stored)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
}

// A project archived after the upload read it is refused by the check under
// the lock before the commit: the upload leaves no file and no jobs.
func TestIntegrationIngest_ArchivedMidUploadRefusedUnderTheLock(t *testing.T) {
	f, ctx := liveUploadFixture(t, "IngestArchivedMidUpload")
	h := file.NewHandler(f.q, f.pool, f.store, f.enqueuer)
	readBefore := f.projectRow(t)
	testutil.SetProjectArchived(t, f.pool, f.draftID, true)

	_, err := h.Ingest(ctx, readBefore, "late.txt", []byte("Too late\n"), file.IngestOptions{})
	if !errors.Is(err, projectarchive.ErrArchived) {
		t.Fatalf("upload into a project archived mid-upload = %v, want ErrArchived", err)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
	if n := f.count(t, `SELECT count(*) FROM jobs j JOIN files fl ON fl.id = j.file_id WHERE fl.project_id = $1`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d job(s)", n)
	}
}
