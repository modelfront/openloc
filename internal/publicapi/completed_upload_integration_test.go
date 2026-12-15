package publicapi_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
)

// The customer API refuses a file for a completed project with a 409, as the
// app route does; a live project still takes it.
func TestIntegrationV1_UploadRefusedOnCompletedProject(t *testing.T) {
	pool, q, router, cleanup := newRouterWithPool(t)
	defer cleanup()
	f := newFixture(t, q, router, "CompletedUploadV1")
	key := f.key(t, "owner")
	path := fmt.Sprintf("/api/v1/projects/%d/files", f.project.ID)

	wantStatus(t, f.client.upload(path, "live.txt", "Hello\n", key), http.StatusCreated)

	if _, err := pool.Exec(context.Background(), `UPDATE projects SET status = 'completed' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	wantStatus(t, f.client.upload(path, "late.txt", "Too late\n", key), http.StatusConflict)
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM files WHERE project_id = $1 AND name = 'late.txt'`, f.project.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("a refused upload left %d file row(s)", n)
	}
}
