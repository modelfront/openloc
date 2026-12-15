package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An organization delete that runs in the request (no worker queue) removes
// the stored files of the organization's projects.
func TestIntegrationDeleteTenantInRequest_RemovesTheStoredFiles(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	ownerID, tenantID := testutil.RegisterUser(t, q, "closing-in-request")
	p := testutil.SeedProject(t, q, tenantID, "closing", "en", []string{"de"})
	store := file.NewMemoryStore()
	if _, err := store.Upload(ctx, p.ID, "doc.txt", strings.NewReader("x")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	router := apptest.NewTestRouterWithStorage(pool, nil, store)

	testutil.AssertStatus(t, testutil.DoRequestWithRole(t, router, http.MethodDelete,
		"/api/tenants/current", nil, ownerID, tenantID, "owner"), http.StatusAccepted)

	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1`, tenantID); n != 0 {
		t.Fatalf("organization rows after the delete = %d, want 0", n)
	}
	keys, err := store.ListKeys(ctx, fmt.Sprintf("projects/%d/", p.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(keys) != 0 {
		t.Errorf("stored files left after the organization delete: %d", len(keys))
	}
}
