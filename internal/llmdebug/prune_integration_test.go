package llmdebug_test

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/llmdebug"
	"openloc/internal/testutil"
)

// memPruneStore is a bucket holding only keys.
type memPruneStore struct{ keys []string }

func (m *memPruneStore) ListKeys(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for _, k := range m.keys {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}

func (m *memPruneStore) ListFolders(_ context.Context, prefix string) ([]string, error) {
	var out []string
	for _, k := range m.keys {
		if rest, ok := strings.CutPrefix(k, prefix); ok {
			if dir, _, ok := strings.Cut(rest, "/"); ok && !slices.Contains(out, prefix+dir+"/") {
				out = append(out, prefix+dir+"/")
			}
		}
	}
	return out, nil
}

func (m *memPruneStore) DeleteKeys(_ context.Context, keys []string) error {
	m.keys = slices.DeleteFunc(m.keys, func(k string) bool { return slices.Contains(keys, k) })
	return nil
}

// The prune asks the database which orgs are alive: an approved org keeps its
// folder, an org being deleted and an id with no org lose theirs, and the
// calls made outside any org stay.
func TestIntegrationPrune_DeletesTheFoldersOfOrgsThatAreGone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	live := testutil.SeedTenant(t, q, "Live Org")
	closing := testutil.SeedTenant(t, q, "Closing Org")
	if _, err := pool.Exec(context.Background(), `UPDATE tenants SET status = 'deleting' WHERE id = $1`, closing.ID); err != nil {
		t.Fatal(err)
	}
	missing := closing.ID + 100000

	key := func(tenant int64) string {
		return fmt.Sprintf("llm-debug/t/%d/1787306401000-1-1-pod-a.ndjson", tenant)
	}
	bucket := &memPruneStore{keys: []string{key(live.ID), key(closing.ID), key(missing), key(0)}}
	p := llmdebug.NewPruner(bucket, llmdebug.PrunerOpts{
		Live: db.New(pool).ListLiveTenantIDsIn,
		// A minute after the keys' time, so only the org check deletes.
		Now: func() time.Time { return time.UnixMilli(1787306401000).Add(time.Minute) },
	})
	if _, err := p.Prune(context.Background()); err != nil {
		t.Fatalf("prune: %v", err)
	}
	slices.Sort(bucket.keys)
	want := []string{key(0), key(live.ID)}
	slices.Sort(want)
	if !slices.Equal(bucket.keys, want) {
		t.Errorf("left %v, want only the live org's folder and folder 0 %v", bucket.keys, want)
	}
}
