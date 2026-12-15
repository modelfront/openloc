package projectdelete_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"

	"openloc/internal/file"
	"openloc/internal/projectdelete"
	"openloc/internal/testutil"
)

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

func putBlob(t *testing.T, store *file.MemoryStore, key string) {
	t.Helper()
	if err := store.Put(context.Background(), key, strings.NewReader("x")); err != nil {
		t.Fatalf("put %s: %v", key, err)
	}
}

func storedKeys(t *testing.T, store *file.MemoryStore, prefix string) []string {
	t.Helper()
	keys, err := store.ListKeys(context.Background(), prefix)
	if err != nil {
		t.Fatalf("list %s: %v", prefix, err)
	}
	slices.Sort(keys)
	return keys
}

// A purge removes the project's stored files and nothing else: not a key
// whose project id only starts with the same digits, not another
// organization's files, not objects outside the projects/ layout.
func TestIntegrationProjectPurge_RemovesTheProjectsStoredFilesOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "purge-files")
	_, otherTenant := testutil.RegisterUser(t, q, "purge-files-other")
	s := seedProject(t, pool, q, tenantID, "Stored", 3, "de")
	kept := seedProject(t, pool, q, otherTenant, "OtherOrg", 3, "de")

	store := file.NewMemoryStore()
	for i := range 3 {
		if _, err := store.Upload(ctx, s.project.ID, fmt.Sprintf("doc%d.txt", i), strings.NewReader("x")); err != nil {
			t.Fatalf("upload: %v", err)
		}
	}
	// Same leading digits as the purged project: project 12 against 123.
	lookalike := fmt.Sprintf("projects/%d3/1_doc.txt", s.project.ID)
	putBlob(t, store, lookalike)
	otherOrg, err := store.Upload(ctx, kept.project.ID, "doc.txt", strings.NewReader("x"))
	if err != nil {
		t.Fatalf("upload: %v", err)
	}
	outside := fmt.Sprintf("chat-uploads/%d/1/abc-doc.txt", tenantID)
	putBlob(t, store, outside)

	markDeleted(t, q, tenantID, s.project.ID)
	if err := projectdelete.New(pool, nil).WithStore(store).Purge(ctx, tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}

	if left := storedKeys(t, store, fmt.Sprintf("projects/%d/", s.project.ID)); len(left) != 0 {
		t.Errorf("stored files of the purged project left: %d", len(left))
	}
	for _, key := range []string{lookalike, otherOrg, outside} {
		if got := storedKeys(t, store, key); len(got) != 1 {
			t.Errorf("object %q removed by another project's purge", key)
		}
	}
	if n := projectRows(t, pool, s); n != 0 {
		t.Errorf("rows left after the purge = %d, want 0", n)
	}
}

// A bucket delete that fails fails the purge and keeps the project row
// marked deleted, so a retry or the sweep finds it again; the next purge
// removes what is left.
func TestIntegrationProjectPurge_BucketFailureKeepsTheProjectForTheNextPurge(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "purge-files-fail")
	s := seedProject(t, pool, q, tenantID, "Stuck", 3, "de")
	store := &failingStore{MemoryStore: file.NewMemoryStore(), fail: true}
	if _, err := store.Upload(ctx, s.project.ID, "doc.txt", strings.NewReader("x")); err != nil {
		t.Fatalf("upload: %v", err)
	}
	markDeleted(t, q, tenantID, s.project.ID)
	purger := projectdelete.New(pool, nil).WithStore(store)

	if err := purger.Purge(ctx, tenantID, s.project.ID); err == nil {
		t.Fatal("purge with a failing bucket returned no error")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM projects WHERE id = $1 AND deleted_at IS NOT NULL`, s.project.ID); n != 1 {
		t.Fatalf("project row after the failed purge = %d, want 1 marked deleted", n)
	}
	prefix := fmt.Sprintf("projects/%d/", s.project.ID)
	if got := storedKeys(t, store.MemoryStore, prefix); len(got) != 1 {
		t.Fatalf("stored files after the failed purge = %d, want 1", len(got))
	}

	store.setFail(false)
	if err := purger.Purge(ctx, tenantID, s.project.ID); err != nil {
		t.Fatalf("second purge: %v", err)
	}
	if got := storedKeys(t, store.MemoryStore, prefix); len(got) != 0 {
		t.Errorf("stored files after the second purge = %d, want 0", len(got))
	}
	if n := projectRows(t, pool, s); n != 0 {
		t.Errorf("rows left after the second purge = %d, want 0", n)
	}
}

// A purge of a project that is not marked deleted removes none of its files.
func TestIntegrationProjectPurge_LeavesALiveProjectsFilesAlone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	_, tenantID := testutil.RegisterUser(t, q, "purge-files-live")
	s := seedProject(t, pool, q, tenantID, "Live", 3, "de")
	store := file.NewMemoryStore()
	if _, err := store.Upload(ctx, s.project.ID, "doc.txt", strings.NewReader("x")); err != nil {
		t.Fatalf("upload: %v", err)
	}

	if err := projectdelete.New(pool, nil).WithStore(store).Purge(ctx, tenantID, s.project.ID); err != nil {
		t.Fatalf("purge: %v", err)
	}
	if got := storedKeys(t, store, fmt.Sprintf("projects/%d/", s.project.ID)); len(got) != 1 {
		t.Errorf("stored files of a live project after a purge = %d, want 1", len(got))
	}
}
