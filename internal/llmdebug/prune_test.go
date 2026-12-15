package llmdebug

import (
	"context"
	"errors"
	"reflect"
	"slices"
	"sort"
	"strings"
	"testing"
	"time"
)

type fakePruneStore struct {
	keys    []string
	deleted []string
	listErr error
	delErr  error
	// listed records every ListKeys prefix, to check what one call loads.
	listed []string
	// listErrAt makes ListKeys of that one prefix fail.
	listErrAt string
}

func (f *fakePruneStore) ListKeys(_ context.Context, prefix string) ([]string, error) {
	f.listed = append(f.listed, prefix)
	if prefix == f.listErrAt {
		return nil, errors.New("list failed")
	}
	var out []string
	for _, k := range f.keys {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, f.listErr
}

func (f *fakePruneStore) ListFolders(_ context.Context, prefix string) ([]string, error) {
	seen := map[string]bool{}
	var out []string
	for _, k := range f.keys {
		rest, ok := strings.CutPrefix(k, prefix)
		if !ok {
			continue
		}
		if dir, _, ok := strings.Cut(rest, "/"); ok && !seen[dir] {
			seen[dir] = true
			out = append(out, prefix+dir+"/")
		}
	}
	return out, f.listErr
}

func (f *fakePruneStore) DeleteKeys(_ context.Context, keys []string) error {
	if f.delErr != nil {
		return f.delErr
	}
	f.deleted = append(f.deleted, keys...)
	return nil
}

// orgKey is a key Store would write for tenant at second sec holding calls.
func orgKey(tenant int64, sec, calls int) string {
	return objectKey(DefaultKeyPrefix, tenant, at(sec), uint64(sec), calls, "pod-a")
}

func prune(t *testing.T, fs *fakePruneStore, opts PrunerOpts) []string {
	t.Helper()
	if opts.Now == nil {
		// The keys are dated by at(); a minute later none is near MaxAge.
		opts.Now = func() time.Time { return at(60) }
	}
	n, err := NewPruner(fs, opts).Prune(context.Background())
	if err != nil {
		t.Fatalf("Prune: %v", err)
	}
	if n != len(fs.deleted) {
		t.Errorf("Prune reported %d, deleted %d", n, len(fs.deleted))
	}
	sort.Strings(fs.deleted)
	return fs.deleted
}

// Each org keeps its newest Keep calls, counted from the keys alone; the
// object that crosses Keep stays whole, everything older goes.
func TestPruner_KeepsEachOrgsNewestCalls(t *testing.T) {
	fs := &fakePruneStore{keys: []string{
		orgKey(1, 4, 3), // newest
		orgKey(1, 3, 3), // reaches 6 ≥ Keep 5: kept whole
		orgKey(1, 2, 3), // older than the kept calls
		orgKey(1, 1, 1),
		orgKey(2, 1, 2), // a quiet org keeps its old calls
	}}
	got := prune(t, fs, PrunerOpts{Keep: 5})
	want := []string{orgKey(1, 1, 1), orgKey(1, 2, 3)}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

// Name order must be time order across pods: the unix-ms leads the name.
func TestPruner_OrdersByTimeAcrossPods(t *testing.T) {
	older := objectKey(DefaultKeyPrefix, 1, at(1), 99, 5, "pod-z")
	newer := objectKey(DefaultKeyPrefix, 1, at(2), 1, 5, "pod-a")
	fs := &fakePruneStore{keys: []string{older, newer}}
	got := prune(t, fs, PrunerOpts{Keep: 5})
	if !reflect.DeepEqual(got, []string{older}) {
		t.Errorf("deleted %v, want only the older object %s", got, older)
	}
}

// A deleted org's folder goes whole; the calls made outside any org (folder 0)
// are never asked about.
func TestPruner_DeletesTheFolderOfAGoneOrg(t *testing.T) {
	fs := &fakePruneStore{keys: []string{orgKey(1, 1, 1), orgKey(2, 1, 1), orgKey(2, 2, 1), orgKey(0, 1, 1)}}
	var asked []int64
	live := func(_ context.Context, ids []int64) ([]int64, error) {
		asked = append(asked, ids...)
		return []int64{1}, nil
	}
	got := prune(t, fs, PrunerOpts{Keep: 10, Live: live})
	want := []string{orgKey(2, 1, 1), orgKey(2, 2, 1)}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deleted %v, want org 2's folder %v", got, want)
	}
	sort.Slice(asked, func(i, j int) bool { return asked[i] < asked[j] })
	if !reflect.DeepEqual(asked, []int64{1, 2}) {
		t.Errorf("asked about %v, want [1 2] (never org 0)", asked)
	}
}

// Objects of the date-prefixed layout go; a key it cannot read stays, since it
// might not be ours.
func TestPruner_DeletesTheDateLayoutAndLeavesUnknownKeys(t *testing.T) {
	fs := &fakePruneStore{keys: []string{
		"llm-debug/2026-08-21/pod-a-1-1.ndjson",
		"llm-debug/readme.txt",
		"llm-debug/t/abc/0000000000001-1-1-pod.ndjson",
		"llm-debug/t/1/garbage.ndjson",
		orgKey(1, 1, 1),
	}}
	got := prune(t, fs, PrunerOpts{Keep: 10})
	if !reflect.DeepEqual(got, []string{"llm-debug/2026-08-21/pod-a-1-1.ndjson"}) {
		t.Errorf("deleted %v, want only the date-layout object", got)
	}
}

func TestPruner_NothingStaleSkipsTheDeleteCall(t *testing.T) {
	fs := &fakePruneStore{keys: []string{orgKey(1, 1, 1)}}
	if got := prune(t, fs, PrunerOpts{}); got != nil {
		t.Errorf("nothing was stale, so DeleteKeys should not have been called; got %v", got)
	}
}

func TestPruner_PropagatesErrors(t *testing.T) {
	listBoom := errors.New("list exploded")
	if _, err := NewPruner(&fakePruneStore{listErr: listBoom}, PrunerOpts{}).Prune(context.Background()); !errors.Is(err, listBoom) {
		t.Errorf("list error should propagate, got %v", err)
	}

	delBoom := errors.New("delete exploded")
	fs := &fakePruneStore{keys: []string{"llm-debug/2026-08-01/pod-a-1-1.ndjson"}, delErr: delBoom}
	if _, err := NewPruner(fs, PrunerOpts{}).Prune(context.Background()); !errors.Is(err, delBoom) {
		t.Errorf("delete error should propagate, got %v", err)
	}

	// Without knowing which orgs are alive, nothing is deleted.
	liveBoom := errors.New("db down")
	fs = &fakePruneStore{keys: []string{orgKey(1, 1, 1)}}
	live := func(context.Context, []int64) ([]int64, error) { return nil, liveBoom }
	if _, err := NewPruner(fs, PrunerOpts{Live: live}).Prune(context.Background()); !errors.Is(err, liveBoom) {
		t.Errorf("live error should propagate, got %v", err)
	}
	if fs.deleted != nil {
		t.Errorf("deleted %v while the live check failed", fs.deleted)
	}
}

// The keys Store writes are the keys the prune counts.
func TestPruner_CountsTheKeysStoreWrites(t *testing.T) {
	fs := newFakeStore()
	s := pausedStore(t, fs, StoreOpts{BatchSize: 100, Host: "pod-a", Now: fixedNow(at(1))})
	ctx := WithMeta(context.Background(), Meta{TenantID: 7})
	for range 3 {
		s.Record(ctx, Entry{Kind: KindMT, Time: at(1)})
	}
	go s.run()
	waitFor(t, "put", func() bool { return fs.count() == 1 })
	var keys []string
	for k := range fs.all() {
		keys = append(keys, k)
	}
	if len(keys) != 1 {
		t.Fatalf("wrote %d objects, want 1", len(keys))
	}
	o, ok := parseKey(DefaultKeyPrefix, keys[0])
	if !ok || o.tenant != 7 || o.calls != 3 {
		t.Fatalf("parseKey(%q) = %+v, %v; want tenant 7 with 3 calls", keys[0], o, ok)
	}
}

// A feed marker goes with its object, and markers past the feed's newest
// platformWindow calls go too; the objects themselves stay.
func TestPruner_KeepsMarkersOfTheNewestFeedCalls(t *testing.T) {
	half := platformWindow/2 + 1
	newest, middle, oldest := orgKey(1, 3, half), orgKey(2, 2, half), orgKey(3, 1, half)
	pruned := orgKey(1, 1, 1)
	marker := func(k string) string { o, _ := parseKey(DefaultKeyPrefix, k); return feedKey(DefaultKeyPrefix, o) }
	fs := &fakePruneStore{keys: []string{
		newest, middle, oldest, marker(newest), marker(middle), marker(oldest),
		marker(pruned),                           // its object is already gone
		marker(orgKey(1, 2, 1)), orgKey(1, 2, 1), // past org 1's kept calls
	}}
	got := prune(t, fs, PrunerOpts{Keep: half})
	want := []string{marker(oldest), marker(pruned), marker(orgKey(1, 2, 1)), orgKey(1, 2, 1)}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

// Calls past MaxAge go even when the org is quiet and they are among its
// newest Keep: a deleted project's prompts and segment text must not outlive
// it by months. Their feed markers go with them.
func TestPruner_DeletesCallsPastMaxAge(t *testing.T) {
	now := at(0).Add(30 * 24 * time.Hour)
	old := orgKey(1, 0, 1)   // exactly MaxAge old
	fresh := orgKey(1, 1, 1) // a second younger
	marker := func(k string) string { o, _ := parseKey(DefaultKeyPrefix, k); return feedKey(DefaultKeyPrefix, o) }
	fs := &fakePruneStore{keys: []string{old, fresh, marker(old), marker(fresh)}}
	got := prune(t, fs, PrunerOpts{Keep: 1000, MaxAge: 30 * 24 * time.Hour, Now: func() time.Time { return now }})
	want := []string{marker(old), old}
	sort.Strings(want)
	if !reflect.DeepEqual(got, want) {
		t.Errorf("deleted %v, want %v", got, want)
	}
}

// With no MaxAge set, the prune uses DefaultMaxAge.
func TestPruner_DefaultMaxAge(t *testing.T) {
	old := orgKey(1, 0, 1)
	fs := &fakePruneStore{keys: []string{old}}
	got := prune(t, fs, PrunerOpts{Now: func() time.Time { return at(0).Add(DefaultMaxAge) }})
	if !reflect.DeepEqual(got, []string{old}) {
		t.Errorf("deleted %v, want %v", got, []string{old})
	}
}

// The prune loads one org's folder at a time, never every org's keys at once,
// so its memory grows with the largest org rather than with the org count.
func TestPruner_ListsOneOrgFolderAtATime(t *testing.T) {
	fs := &fakePruneStore{keys: []string{orgKey(1, 1, 1), orgKey(2, 1, 1), orgKey(3, 1, 1)}}
	prune(t, fs, PrunerOpts{})
	for _, p := range fs.listed {
		if p == DefaultKeyPrefix+"/" || p == allTenantsPrefix(DefaultKeyPrefix) {
			t.Errorf("listed %q, which holds every org's keys", p)
		}
	}
	for _, id := range []int64{1, 2, 3} {
		if !slices.Contains(fs.listed, tenantPrefix(DefaultKeyPrefix, id)) {
			t.Errorf("org %d's folder was not listed on its own; listed %v", id, fs.listed)
		}
	}
}

// A folder that cannot be listed fails the prune: nothing of that org is
// deleted, and the feed markers stay for the next run.
func TestPruner_StopsWhenAnOrgFolderCannotBeListed(t *testing.T) {
	marker := func(k string) string { o, _ := parseKey(DefaultKeyPrefix, k); return feedKey(DefaultKeyPrefix, o) }
	stale2 := orgKey(2, 1, 1)
	fs := &fakePruneStore{
		keys:      []string{orgKey(2, 2, 1), stale2, marker(stale2)},
		listErrAt: tenantPrefix(DefaultKeyPrefix, 2),
	}
	opts := PrunerOpts{Keep: 1, Now: func() time.Time { return at(60) }}
	if _, err := NewPruner(fs, opts).Prune(context.Background()); err == nil {
		t.Fatal("want the listing error, got nil")
	}
	if len(fs.deleted) != 0 {
		t.Errorf("deleted %v, want nothing", fs.deleted)
	}
}
