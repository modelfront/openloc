package tenantdelete_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// An organization's delete removes the stored files of its projects and
// leaves another organization's alone.
func TestIntegrationDeleteTenant_RemovesTheStoredFilesOfItsProjects(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "closing-files")
	_, otherID := testutil.RegisterUser(t, q, "staying-files")
	closing := testutil.SeedProject(t, q, tenantID, "closing", "en", []string{"de"})
	staying := testutil.SeedProject(t, q, otherID, "staying", "en", []string{"de"})

	store := file.NewMemoryStore()
	for _, projectID := range []int64{closing.ID, closing.ID, staying.ID} {
		if _, err := store.Upload(ctx, projectID, "doc.txt", strings.NewReader("x")); err != nil {
			t.Fatalf("upload: %v", err)
		}
	}
	if _, err := q.MarkTenantDeleting(ctx, tenantID); err != nil {
		t.Fatal(err)
	}

	if err := tenantdelete.New(pool, nil, nil).WithStore(store).Delete(ctx, tenantID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	count := func(projectID int64) int {
		keys, err := store.ListKeys(ctx, fmt.Sprintf("projects/%d/", projectID))
		if err != nil {
			t.Fatal(err)
		}
		return len(keys)
	}
	if n := count(closing.ID); n != 0 {
		t.Errorf("stored files of the deleted organization left: %d", n)
	}
	if n := count(staying.ID); n != 1 {
		t.Errorf("stored files of the other organization = %d, want 1", n)
	}
}

// failingStore is a MemoryStore whose deletes fail while fail is set.
type failingStore struct {
	*file.MemoryStore
	mu   sync.Mutex
	fail bool
}

func (s *failingStore) setFail(v bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.fail = v
}

func (s *failingStore) DeleteKeys(ctx context.Context, keys []string) error {
	s.mu.Lock()
	fail := s.fail
	s.mu.Unlock()
	if fail {
		return errors.New("bucket unavailable")
	}
	return s.MemoryStore.DeleteKeys(ctx, keys)
}

// A bucket delete that fails fails the organization delete before its file
// rows and its row go, so a retry or the sweep finds it again; the next run
// removes what is left.
func TestIntegrationDeleteTenant_BucketFailureKeepsTheOrganizationForTheNextRun(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "closing-files-fail")
	p := testutil.SeedProject(t, q, tenantID, "stuck", "en", []string{"de"})
	testutil.SeedFile(t, q, p.ID, "doc.txt", db.FileFormatTxt)
	store := &failingStore{MemoryStore: file.NewMemoryStore(), fail: true}
	if _, err := store.Upload(ctx, p.ID, "doc.txt", strings.NewReader("x")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	if _, err := q.MarkTenantDeleting(ctx, tenantID); err != nil {
		t.Fatal(err)
	}
	deleter := tenantdelete.New(pool, nil, nil).WithStore(store)
	prefix := fmt.Sprintf("projects/%d/", p.ID)
	stored := func() int {
		keys, err := store.ListKeys(ctx, prefix)
		if err != nil {
			t.Fatal(err)
		}
		return len(keys)
	}

	if err := deleter.Delete(ctx, tenantID); err == nil {
		t.Fatal("delete with a failing bucket returned no error")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1`, tenantID); n != 1 {
		t.Fatalf("organization rows after the failed delete = %d, want 1", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM files WHERE project_id = $1`, p.ID); n != 1 {
		t.Fatalf("file rows after the failed delete = %d, want 1", n)
	}
	if n := stored(); n != 1 {
		t.Fatalf("stored files after the failed delete = %d, want 1", n)
	}

	store.setFail(false)
	if err := deleter.Delete(ctx, tenantID); err != nil {
		t.Fatalf("second delete: %v", err)
	}
	if n := stored(); n != 0 {
		t.Errorf("stored files after the second delete = %d, want 0", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1`, tenantID); n != 0 {
		t.Errorf("organization rows after the second delete = %d, want 0", n)
	}
}

// An organization's delete removes the zips of the integrations it uploaded,
// and leaves those of an organization whose id starts with the same digits
// and the server-wide pre-installed ones.
func TestIntegrationDeleteTenant_RemovesItsIntegrationZips(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "closing-integrations")
	store := file.NewMemoryStore()
	own := []string{
		fmt.Sprintf("extensions/%d/acme-qe/%s.zip", tenantID, strings.Repeat("a", 64)),
		fmt.Sprintf("extensions/%d/acme-qe/%s.zip", tenantID, strings.Repeat("b", 64)),
		fmt.Sprintf("extensions/%d/acme-mt/%s.zip", tenantID, strings.Repeat("c", 64)),
	}
	kept := []string{
		fmt.Sprintf("extensions/%d0/acme-qe/%s.zip", tenantID, strings.Repeat("a", 64)),
		fmt.Sprintf("server-extensions/acme-qe/%s.zip", strings.Repeat("d", 64)),
	}
	for _, key := range append(append([]string{}, own...), kept...) {
		if err := store.Put(ctx, key, strings.NewReader("zip")); err != nil {
			t.Fatalf("put %s: %v", key, err)
		}
	}
	if _, err := q.MarkTenantDeleting(ctx, tenantID); err != nil {
		t.Fatal(err)
	}

	if err := tenantdelete.New(pool, nil, nil).WithStore(store).Delete(ctx, tenantID); err != nil {
		t.Fatalf("Delete: %v", err)
	}

	left, err := store.ListKeys(ctx, "")
	if err != nil {
		t.Fatal(err)
	}
	slices.Sort(left)
	want := append([]string{}, kept...)
	slices.Sort(want)
	if !slices.Equal(left, want) {
		t.Errorf("stored objects after the delete = %v, want %v", left, want)
	}
}
