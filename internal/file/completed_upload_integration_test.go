package file_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
)

// A completed project accepts no new file: the upload is a 409 and nothing
// is stored. A draft and a live project still take uploads.
func TestIntegrationUploadRefusedOnCompletedProject(t *testing.T) {
	f := newDraftUploadFixture(t, "CompletedUpload")
	path := fmt.Sprintf("/api/projects/%d/files", f.draftID)
	setStatus := func(status string) {
		t.Helper()
		if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET status = $1 WHERE id = $2`, status, f.draftID); err != nil {
			t.Fatal(err)
		}
	}

	f.upload(t, "draft.txt", "Hello from a draft\n")

	setStatus("in_progress")
	f.upload(t, "live.txt", "Hello from a live project\n")

	setStatus("completed")
	rec := testutil.DoFileUploadWithRole(t, f.router, path, "late.txt", "Too late\n", f.pm.ID, f.tenant.ID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "completed") {
		t.Errorf("the refusal should say the project is completed: %s", rec.Body.String())
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
	var status string
	if err := f.pool.QueryRow(context.Background(), `SELECT status FROM projects WHERE id = $1`, f.draftID).Scan(&status); err != nil {
		t.Fatal(err)
	}
	if status != "completed" {
		t.Errorf("project status = %q after a refused upload, want completed", status)
	}
}

// The status that counts is the one read inside the upload's transaction: a
// caller holding a project read before it completed is still refused.
func TestIntegrationIngestReadsStatusInTransaction(t *testing.T) {
	f := newDraftUploadFixture(t, "CompletedIngestTx")
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE projects SET status = 'in_progress' WHERE id = $1`, f.draftID); err != nil {
		t.Fatal(err)
	}
	stale, err := f.q.GetProject(ctx, db.GetProjectParams{ID: f.draftID, TenantID: f.tenant.ID})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE projects SET status = 'completed' WHERE id = $1`, f.draftID); err != nil {
		t.Fatal(err)
	}
	h := file.NewHandler(f.q, f.pool, f.store, f.enqueuer)
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: f.tenant.ID, UserID: f.pm.ID, Role: "project_manager"})
	_, err = h.Ingest(ctx, stale, "late.txt", []byte("Too late\n"), file.IngestOptions{})
	if !errors.Is(err, file.ErrProjectCompleted) {
		t.Fatalf("Ingest with a stale in-progress project = %v, want ErrProjectCompleted", err)
	}
	if n := f.count(t, `SELECT count(*) FROM files WHERE project_id = $1`, f.draftID); n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
}
