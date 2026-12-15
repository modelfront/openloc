package file_test

import (
	"context"
	"errors"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
)

// The InTx hook runs in the file's own transaction: what it writes commits
// with the file, and its error leaves no file behind.
func TestIntegrationIngestInTx(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "intx")
	owner := testutil.SeedUser(t, q, tenant.ID, "intx@test.com", "pass")
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: tenant.ID, UserID: owner.ID, Role: auth.RoleOwner})
	project := testutil.SeedProject(t, q, tenant.ID, "InTx", "en", []string{"de"})
	h := file.NewHandler(q, pool, file.NewMemoryStore(), &testutil.RecordingEnqueuer{})
	count := func(name string) int {
		t.Helper()
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM files WHERE project_id = $1 AND name = $2`, project.ID, name).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}

	refused := errors.New("the caller's record refused")
	_, err := h.Ingest(ctx, project, "refused.txt", []byte("Refused\n"), file.IngestOptions{
		InTx: func(context.Context, *db.Queries, db.File) error { return refused },
	})
	if !errors.Is(err, refused) {
		t.Fatalf("ingest error = %v, want the hook's error", err)
	}
	if n := count("refused.txt"); n != 0 {
		t.Fatalf("a refused hook left %d file rows", n)
	}

	var seen int64
	res, err := h.Ingest(ctx, project, "kept.txt", []byte("Kept\n"), file.IngestOptions{
		InTx: func(ctx context.Context, q *db.Queries, f db.File) error {
			// The file row is visible inside the transaction.
			got, err := q.GetFile(ctx, f.ID)
			seen = got.ID
			return err
		},
	})
	if err != nil {
		t.Fatalf("ingest: %v", err)
	}
	if seen != res.File.ID || count("kept.txt") != 1 {
		t.Fatalf("hook saw file %d, ingest returned %d", seen, res.File.ID)
	}
}
