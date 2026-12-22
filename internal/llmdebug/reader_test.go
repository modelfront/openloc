package llmdebug

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// fakeReaderStore serves canned objects and counts downloads, so tests can
// assert that immutable objects are parsed once rather than on every poll.
type fakeReaderStore struct {
	mu      sync.Mutex
	objects map[string]string
	listErr error
	getErr  map[string]error
	// block makes a download wait until its ctx is done, like a wedged store.
	block       map[string]bool
	downloads   map[string]int
	afterCalls  int
	afterStarts []string // the start key of each ListKeysAfter
	fullLists   int      // ListKeys calls
}

func newFakeReaderStore() *fakeReaderStore {
	return &fakeReaderStore{
		objects:   map[string]string{},
		getErr:    map[string]error{},
		block:     map[string]bool{},
		downloads: map[string]int{},
	}
}

// add stores entries as one object of tenant written by pod at second ms, the
// way Store names it, and returns its key.
func (f *fakeReaderStore) add(tenant int64, pod string, ms int, entries ...Entry) string {
	k := objectKey(DefaultKeyPrefix, tenant, at(ms), uint64(ms), len(entries), pod)
	f.put(k, entries...)
	return k
}

func (f *fakeReaderStore) put(key string, entries ...Entry) {
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	for _, e := range entries {
		if err := enc.Encode(e); err != nil {
			panic(err)
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.objects[key] = buf.String()
	// Store writes a feed marker beside every object.
	if o, ok := parseKey(DefaultKeyPrefix, key); ok {
		f.objects[feedKey(DefaultKeyPrefix, o)] = ""
	}
}

func (f *fakeReaderStore) ListKeys(_ context.Context, prefix string) ([]string, error) {
	f.mu.Lock()
	f.fullLists++
	f.mu.Unlock()
	return f.list(prefix)
}

func (f *fakeReaderStore) list(prefix string) ([]string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.listErr != nil {
		return nil, f.listErr
	}
	var out []string
	for k := range f.objects {
		if strings.HasPrefix(k, prefix) {
			out = append(out, k)
		}
	}
	return out, nil
}

// ListKeysAfter is the start-after listing *file.Storage offers.
func (f *fakeReaderStore) ListKeysAfter(ctx context.Context, prefix, startAfter string) ([]string, error) {
	f.mu.Lock()
	f.afterCalls++
	f.afterStarts = append(f.afterStarts, startAfter)
	f.mu.Unlock()
	keys, err := f.list(prefix)
	var out []string
	for _, k := range keys {
		if k > startAfter {
			out = append(out, k)
		}
	}
	return out, err
}

func (f *fakeReaderStore) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	f.mu.Lock()
	blocked := f.block[key]
	f.mu.Unlock()
	if blocked {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if err := f.getErr[key]; err != nil {
		return nil, err
	}
	body, ok := f.objects[key]
	if !ok {
		return nil, fmt.Errorf("no such key %q", key)
	}
	f.downloads[key]++
	return io.NopCloser(strings.NewReader(body)), nil
}

func (f *fakeReaderStore) downloadCount(key string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.downloads[key]
}

func (f *fakeReaderStore) remove(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.objects, key)
}

func at(sec int) time.Time {
	return time.Date(2026, 8, 21, 10, 0, sec, 0, time.UTC)
}

func TestReader_MergesBothPodsInTimeOrder(t *testing.T) {
	fs := newFakeReaderStore()
	// Interleaved in time but written by different pods into different objects —
	// the prod shape. The feed has to present one ordered stream.
	fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)}, Entry{Kind: KindMT, Time: at(3)})
	fs.add(2, "pod-b", 2, Entry{Kind: KindQE, Time: at(2)}, Entry{Kind: KindAPE, Time: at(4)})

	got, last := NewReader(fs, "", 0).Since(0)
	if len(got) != 4 {
		t.Fatalf("got %d entries, want 4", len(got))
	}
	wantKinds := []string{KindMT, KindQE, KindMT, KindAPE} // by time: 1,2,3,4
	for i, want := range wantKinds {
		if got[i].Kind != want {
			t.Errorf("entry %d kind = %s, want %s (ordering is wrong)", i, got[i].Kind, want)
		}
	}
	if last != uint64(at(4).UnixMicro()) {
		t.Errorf("last cursor = %d, want the newest entry's time %d", last, at(4).UnixMicro())
	}
}

// The cursor must be derived from content, not from a per-process counter:
// several replicas with no sticky sessions means consecutive polls hit
// different pods.
func TestReader_CursorIsEntryTimeSoAnyReplicaAgrees(t *testing.T) {
	fs := newFakeReaderStore()
	fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)}, Entry{Kind: KindQE, Time: at(2)})

	// Two independent Readers = two pods serving alternating polls.
	podA, podB := NewReader(fs, "", 0), NewReader(fs, "", 0)

	first, cursor := podA.Since(0)
	if len(first) != 2 {
		t.Fatalf("first poll returned %d, want 2", len(first))
	}
	second, cursor2 := podB.Since(cursor)
	if len(second) != 0 {
		t.Errorf("second pod re-served %d entries for the same cursor — the viewer would duplicate them", len(second))
	}
	if cursor2 != cursor {
		t.Errorf("cursor drifted between replicas: %d vs %d", cursor2, cursor)
	}

	fs.add(1, "pod-b", 5, Entry{Kind: KindAPE, Time: at(9)})
	third, _ := podB.Since(cursor)
	if len(third) != 1 || third[0].Kind != KindAPE {
		t.Errorf("after a new object, got %+v, want exactly the APE entry", third)
	}
}

func TestReader_PollsDoNotRedownloadImmutableObjects(t *testing.T) {
	fs := newFakeReaderStore()
	k := fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)})
	r := NewReader(fs, "", 0)

	_, cursor := r.Since(0)
	for range 5 {
		_, cursor = r.Since(cursor)
	}
	if _, ok := r.TenantSnapshot(context.Background(), 1); !ok {
		t.Fatal("tenant snapshot incomplete")
	}
	if n := fs.downloadCount(k); n != 1 {
		t.Errorf("object downloaded %d times across 7 reads, want 1 — the cache isn't working", n)
	}
}

// Pruned objects leave the cache.
func TestReader_ForgetsPrunedObjects(t *testing.T) {
	fs := newFakeReaderStore()
	oldKey := fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)})
	fs.add(1, "pod-a", 5, Entry{Kind: KindQE, Time: at(5)})
	r := NewReader(fs, "", 0)

	if got, _ := r.TenantSnapshot(context.Background(), 1); len(got) != 2 {
		t.Fatalf("want 2 entries before prune, got %d", len(got))
	}
	fs.remove(oldKey)
	got, _ := r.TenantSnapshot(context.Background(), 1)
	if len(got) != 1 || got[0].Kind != KindQE {
		t.Errorf("after prune got %+v, want only the surviving entry", got)
	}
	r.mu.Lock()
	cached, entries := len(r.cache), r.entries
	r.mu.Unlock()
	if cached != 1 || entries != 1 {
		t.Errorf("cache holds %d objects / %d calls after prune, want 1 / 1", cached, entries)
	}
}

// The cache drops the least recently read objects past maxCachedEntries.
func TestReader_CacheIsBounded(t *testing.T) {
	fs := newFakeReaderStore()
	big := make([]Entry, maxCachedEntries/2+1)
	for i := range big {
		big[i] = Entry{Time: at(1)}
	}
	first := fs.add(1, "pod-a", 1, big...)
	fs.add(2, "pod-a", 2, big...)
	r := NewReader(fs, "", len(big))
	r.TenantSnapshot(context.Background(), 1)
	r.TenantSnapshot(context.Background(), 2)

	r.mu.Lock()
	_, kept := r.cache[first]
	entries := r.entries
	r.mu.Unlock()
	if kept || entries > maxCachedEntries {
		t.Errorf("cache holds %d calls (first object kept: %v), want ≤ %d with the older object dropped", entries, kept, maxCachedEntries)
	}
}

// A first poll must not return everything.
func TestReader_CapsOnePollAndReturnsTheNewest(t *testing.T) {
	fs := newFakeReaderStore()
	total := maxPerPoll + 50
	entries := make([]Entry, 0, total)
	for i := range total {
		entries = append(entries, Entry{Kind: KindMT, Time: at(0).Add(time.Duration(i) * time.Second)})
	}
	fs.add(1, "pod-a", 1, entries...)

	got, last := NewReader(fs, "", 0).Since(0)
	if len(got) != maxPerPoll {
		t.Fatalf("returned %d entries, want the %d cap", len(got), maxPerPoll)
	}
	wantFirst := at(0).Add(time.Duration(total-maxPerPoll) * time.Second)
	if !got[0].Time.Equal(wantFirst) {
		t.Errorf("window starts at %v, want %v (oldest-first would show stale calls)", got[0].Time, wantFirst)
	}
	if last != uint64(entries[total-1].Time.UnixMicro()) {
		t.Error("cursor must advance to the newest entry even when the window is capped")
	}
}

// A storage failure answers "nothing new" without moving the cursor back, and
// a snapshot says it is partial.
func TestReader_ListErrorIsNothingNew(t *testing.T) {
	fs := newFakeReaderStore()
	fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)})
	r := NewReader(fs, "", 0)
	_, cursor := r.Since(0)

	fs.mu.Lock()
	fs.listErr = errors.New("object store is down")
	fs.mu.Unlock()

	got, last := r.Since(cursor)
	if len(got) != 0 || last != cursor {
		t.Errorf("during an outage: %d entries, cursor %d; want 0 and %d", len(got), last, cursor)
	}
	if _, complete := r.TenantSnapshot(context.Background(), 1); complete {
		t.Error("a failed list must report a partial snapshot")
	}
}

// One unreadable object must not blank the feed, and must not be retried on
// every poll.
func TestReader_SkipsUnreadableObject(t *testing.T) {
	fs := newFakeReaderStore()
	fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1)})
	bad := fs.add(1, "pod-b", 2, Entry{Kind: KindQE, Time: at(2)})
	fs.getErr[bad] = errors.New("truncated")

	r := NewReader(fs, "", 0)
	got, _ := r.Since(0)
	if len(got) != 1 || got[0].Kind != KindMT {
		t.Errorf("got %+v, want just the readable entry", got)
	}
	r.mu.Lock()
	_, cached := r.cache[bad]
	r.mu.Unlock()
	if !cached {
		t.Error("unreadable key should be cached as empty to stop repeated retries")
	}
}

func TestReader_SkipsCorruptLinesWithinAnObject(t *testing.T) {
	fs := newFakeReaderStore()
	k := objectKey(DefaultKeyPrefix, 1, at(1), 1, 3, "pod-a")
	valid, _ := json.Marshal(Entry{Kind: KindMT, Time: at(1)})
	fs.put(k)
	fs.mu.Lock()
	fs.objects[k] = string(valid) + "\n{not json\n\n" + string(valid) + "\n"
	fs.mu.Unlock()

	got, _ := NewReader(fs, "", 0).Since(0)
	if len(got) != 2 {
		t.Errorf("got %d entries, want the 2 parseable ones", len(got))
	}
}

// Bodies are capped at 32 KiB each, so a single line can exceed bufio.Scanner's
// default 64 KiB limit once request and response are both near the cap.
func TestReader_HandlesLinesLargerThanTheDefaultScannerBuffer(t *testing.T) {
	fs := newFakeReaderStore()
	big := strings.Repeat("x", maxBodyCapture)
	fs.add(1, "pod-a", 1, Entry{Kind: KindMT, Time: at(1), RequestBody: big, ResponseBody: big})

	got, _ := NewReader(fs, "", 0).Since(0)
	if len(got) != 1 {
		t.Fatalf("a maxed-out entry was dropped: got %d entries", len(got))
	}
	if len(got[0].RequestBody) != maxBodyCapture {
		t.Errorf("request body truncated on read: %d bytes", len(got[0].RequestBody))
	}
}

func TestReader_EmptyPrefixYieldsNothing(t *testing.T) {
	got, last := NewReader(newFakeReaderStore(), "", 0).Since(0)
	if len(got) != 0 || last != 0 {
		t.Errorf("empty bucket → (%d entries, cursor %d), want (0, 0)", len(got), last)
	}
}

// An org reads only its own folder, and the folder decides the org whatever
// the line says.
func TestReader_TenantSnapshotReadsOnlyTheOrgsFolder(t *testing.T) {
	fs := newFakeReaderStore()
	fs.add(1, "pod-a", 1, Entry{User: "org 1", Time: at(1)})
	other := fs.add(2, "pod-a", 2, Entry{User: "org 2", Time: at(2), TenantID: 1})
	fs.add(0, "pod-a", 3, Entry{User: "no org", Time: at(3)})

	got, complete := NewReader(fs, "", 0).TenantSnapshot(context.Background(), 1)
	if !complete || len(got) != 1 || got[0].User != "org 1" || got[0].TenantID != 1 {
		t.Errorf("org 1 sees %+v (complete %v), want only its own call", got, complete)
	}
	if n := fs.downloadCount(other); n != 0 {
		t.Errorf("org 2's object was downloaded %d times for org 1's read", n)
	}
	got, _ = NewReader(fs, "", 0).TenantSnapshot(context.Background(), 2)
	if len(got) != 1 || got[0].TenantID != 2 {
		t.Errorf("a line claiming another org must take its folder's: %+v", got)
	}
}

// An org sees its newest keep calls, and older objects are never downloaded.
func TestReader_TenantSnapshotKeepsTheNewestCalls(t *testing.T) {
	fs := newFakeReaderStore()
	oldest := fs.add(1, "pod-a", 1, Entry{User: "a", Time: at(1)})
	fs.add(1, "pod-a", 2, Entry{User: "b", Time: at(2)}, Entry{User: "c", Time: at(3)})
	fs.add(1, "pod-b", 4, Entry{User: "d", Time: at(4)})

	got, _ := NewReader(fs, "", 2).TenantSnapshot(context.Background(), 1)
	var users []string
	for _, e := range got {
		users = append(users, e.User)
	}
	if !slices.Equal(users, []string{"d", "c"}) {
		t.Errorf("got %v, want the 2 newest [d c]", users)
	}
	if n := fs.downloadCount(oldest); n != 0 {
		t.Errorf("an object past the kept calls was downloaded %d times", n)
	}
}

// A call's id opens that call from any replica, until the prune deletes it.
func TestReader_CallByID(t *testing.T) {
	fs := newFakeReaderStore()
	k := fs.add(3, "pod-a", 1, Entry{User: "first", Time: at(1)}, Entry{User: "second", Time: at(2)})
	snap, _ := NewReader(fs, "", 0).TenantSnapshot(context.Background(), 3)
	if len(snap) != 2 || snap[0].ID == "" || snap[0].ID == snap[1].ID {
		t.Fatalf("ids not assigned: %+v", snap)
	}

	other := NewReader(fs, "", 0) // another pod, cold cache
	got, err := other.Call(context.Background(), snap[0].ID)
	if err != nil || got.User != "second" || got.TenantID != 3 || got.ID != snap[0].ID {
		t.Fatalf("Call = %+v, %v; want the second call of org 3", got, err)
	}

	fs.remove(k)
	other2 := NewReader(fs, "", 0)
	if _, err := other2.Call(context.Background(), snap[0].ID); !errors.Is(err, ErrCallNotFound) {
		t.Errorf("a pruned call: err %v, want ErrCallNotFound", err)
	}
}

// An id that is not one Reader made never reaches storage.
func TestReader_CallRejectsForeignIDs(t *testing.T) {
	fs := newFakeReaderStore()
	k := fs.add(1, "pod-a", 1, Entry{Time: at(1)})
	rel := strings.TrimPrefix(k, DefaultKeyPrefix+"/")
	enc := func(s string) string { return base64.RawURLEncoding.EncodeToString([]byte(s)) }
	r := NewReader(fs, "", 0)
	for name, id := range map[string]string{
		"not base64":      "%%%",
		"no line":         enc(rel),
		"line past calls": enc(rel + "#1"),
		"negative line":   enc(rel + "#-1"),
		"other prefix":    enc("../secrets/file.ndjson#0"),
		"traversal":       enc("t/1/../../files/x.ndjson#0"),
		"empty":           "",
	} {
		if _, err := r.Call(context.Background(), id); !errors.Is(err, ErrCallNotFound) {
			t.Errorf("%s: err %v, want ErrCallNotFound", name, err)
		}
	}
	if len(fs.downloads) != 0 {
		t.Errorf("foreign ids reached storage: %v", fs.downloads)
	}
}

// A failed load is skipped for failedRetry, then tried again; a call link
// tries it again at once, so a passing storage error never reads as "gone".
func TestReader_RetriesAFailedObject(t *testing.T) {
	fs := newFakeReaderStore()
	k := fs.add(1, "pod-a", 1, Entry{User: "kept", Time: at(1)})
	fs.getErr[k] = errors.New("storage hiccup")
	now := at(100)
	r := NewReader(fs, "", 0)
	r.now = func() time.Time { return now }

	if got, _ := r.TenantSnapshot(context.Background(), 1); len(got) != 0 {
		t.Fatalf("a failing object returned %d calls", len(got))
	}
	fs.mu.Lock()
	delete(fs.getErr, k)
	fs.mu.Unlock()

	if got, _ := r.TenantSnapshot(context.Background(), 1); len(got) != 0 || fs.downloadCount(k) != 0 {
		t.Errorf("retried before failedRetry: %d calls, %d downloads", len(got), fs.downloadCount(k))
	}
	o, _ := parseKey(DefaultKeyPrefix, k)
	if e, err := r.Call(context.Background(), callID(DefaultKeyPrefix, o, 0)); err != nil || e.User != "kept" {
		t.Errorf("a call link to the object: %+v, %v; want it loaded again", e, err)
	}

	// Another reader still holding the failure retries once failedRetry passed.
	r2 := NewReader(fs, "", 0)
	r2.now = func() time.Time { return now }
	r2.put(k, nil, now)
	now = now.Add(failedRetry)
	if got, _ := r2.TenantSnapshot(context.Background(), 1); len(got) != 1 {
		t.Errorf("after failedRetry: %d calls, want the object read again", len(got))
	}
}

// The cross-org feed lists only the markers, never an org's folder.
func TestReader_FeedListsOnlyTheMarkers(t *testing.T) {
	fs := &listSpy{fakeReaderStore: newFakeReaderStore()}
	fs.add(1, "pod-a", 1, Entry{User: "a", Time: at(1)})
	fs.add(2, "pod-a", 2, Entry{User: "b", Time: at(2)})
	got, _ := NewReader(fs, "", 0).Snapshot(context.Background())
	if len(got) != 2 {
		t.Fatalf("feed: %d calls, want 2", len(got))
	}
	if !slices.Equal(fs.prefixes, []string{feedPrefix(DefaultKeyPrefix)}) {
		t.Errorf("listed %v, want only the feed folder", fs.prefixes)
	}
}

type listSpy struct {
	*fakeReaderStore
	prefixes []string
}

func (l *listSpy) ListKeys(ctx context.Context, prefix string) ([]string, error) {
	l.prefixes = append(l.prefixes, prefix)
	return l.fakeReaderStore.ListKeys(ctx, prefix)
}

// A feed poll lists only the markers after the newest one seen, and the
// whole folder again after feedRelist, which drops pruned markers.
func TestReader_FeedListsOnlyNewMarkers(t *testing.T) {
	fs := newFakeReaderStore()
	old := fs.add(1, "pod-a", 1, Entry{User: "a", Time: at(1)})
	now := at(100)
	r := NewReader(fs, "", 0)
	r.now = func() time.Time { return now }

	if got, _ := r.Snapshot(context.Background()); len(got) != 1 || fs.afterCalls != 0 {
		t.Fatalf("first poll: %d calls, %d start-after listings; want 1 and a whole listing", len(got), fs.afterCalls)
	}
	fs.add(2, "pod-b", 2, Entry{User: "b", Time: at(2)})
	if got, _ := r.Snapshot(context.Background()); len(got) != 2 || fs.afterCalls != 1 {
		t.Errorf("second poll: %d calls, %d start-after listings; want 2 and one", len(got), fs.afterCalls)
	}

	// The prune deletes the old object and its marker.
	o, _ := parseKey(DefaultKeyPrefix, old)
	fs.remove(old)
	fs.remove(feedKey(DefaultKeyPrefix, o))
	now = now.Add(feedRelist)
	got, _ := r.Snapshot(context.Background())
	if len(got) != 1 || got[0].User != "b" || slices.Contains(r.feedKeys, feedKey(DefaultKeyPrefix, o)) {
		t.Errorf("after feedRelist: %+v, markers %v; want only b", got, r.feedKeys)
	}

}

// many returns n calls at t, for an object that fills the feed's window.
func many(n int, user string, t time.Time) []Entry {
	es := make([]Entry, n)
	for i := range es {
		es[i] = Entry{User: user, Time: t}
	}
	return es
}

func users(es []Entry) map[string]int {
	out := map[string]int{}
	for _, e := range es {
		out[e.User]++
	}
	return out
}

// The relist starts a little before the oldest marker kept, not at the start
// of the folder, and finds a marker a pod with a slower clock wrote behind
// the cursor.
func TestReader_FeedRelistStartsBeforeTheWindow(t *testing.T) {
	fs := newFakeReaderStore()
	fs.add(1, "pod-z", 0, Entry{User: "ancient", Time: at(0)})
	fs.add(1, "pod-a", 500, many(platformWindow/2, "window", at(500))...)
	fs.add(1, "pod-a", 600, many(platformWindow/2, "window", at(600))...)
	now := at(1000)
	r := NewReader(fs, "", 0)
	r.now = func() time.Time { return now }
	r.Snapshot(context.Background())

	// Written after the first listing, inside the window but 30 seconds
	// behind the cursor.
	fs.add(2, "pod-b", 570, Entry{User: "late", Time: at(570)})
	if got := users(mustSnapshot(t, r)); got["late"] != 0 {
		t.Fatalf("a poll before the relist found the marker behind the cursor: %v", got)
	}
	now = now.Add(feedRelist)
	fulls := fs.fullLists
	got := users(mustSnapshot(t, r))
	if got["late"] != 1 {
		t.Errorf("after the relist: %v, want the late call", got)
	}
	start := fs.afterStarts[len(fs.afterStarts)-1]
	if start <= feedPrefix(DefaultKeyPrefix) || start >= feedKey(DefaultKeyPrefix, object{ms: at(570).UnixMilli()}) {
		t.Errorf("the relist started after %q, want a key between the folder's start and the late marker", start)
	}
	if fs.fullLists != fulls {
		t.Error("a relist whose window was full listed the whole folder")
	}
}

// One pod's markers of one millisecond sort in the order it wrote them, so a
// poll between two puts of one flush finds the second one next time, whatever
// the two orgs' ids.
func TestReader_FeedFindsMarkersOfOneMillisecondInWriteOrder(t *testing.T) {
	fs := newFakeReaderStore()
	first := objectKey(DefaultKeyPrefix, 9, at(1), 5, 1, "pod-a")
	fs.put(first, Entry{User: "org 9", Time: at(1)})
	r := NewReader(fs, "", 0)
	r.now = func() time.Time { return at(2) }
	r.Snapshot(context.Background())

	second := objectKey(DefaultKeyPrefix, 3, at(1), 6, 1, "pod-a")
	fs.put(second, Entry{User: "org 3", Time: at(1)})
	if got := users(mustSnapshot(t, r)); got["org 3"] != 1 || fs.afterCalls != 1 {
		t.Errorf("the next poll: %v after %d start-after listings, want org 3's call from one", got, fs.afterCalls)
	}
}

// When the prune has deleted markers inside the window, the relist reads the
// whole folder so older markers fill the window again.
func TestReader_FeedRefillsTheWindowAfterAPrune(t *testing.T) {
	fs := newFakeReaderStore()
	half := platformWindow/2 + 1
	fs.add(1, "pod-a", 0, many(half, "older", at(0))...)
	gone := fs.add(1, "pod-a", 3600, many(half, "pruned", at(3600))...)
	fs.add(1, "pod-a", 7200, many(half, "newest", at(7200))...)
	now := at(8000)
	r := NewReader(fs, "", 0)
	r.now = func() time.Time { return now }
	if got := users(mustSnapshot(t, r)); got["older"] != 0 {
		t.Fatalf("the window holds more than it needs: %v", got)
	}

	o, _ := parseKey(DefaultKeyPrefix, gone)
	fs.remove(gone)
	fs.remove(feedKey(DefaultKeyPrefix, o))
	now = now.Add(feedRelist)
	if got := users(mustSnapshot(t, r)); got["older"] != platformWindow-half || got["newest"] != half {
		t.Errorf("after the prune: %v, want the newest calls and the older ones filling the window", got)
	}
}

func mustSnapshot(t *testing.T, r *Reader) []Entry {
	t.Helper()
	es, complete := r.Snapshot(context.Background())
	if !complete {
		t.Fatal("snapshot incomplete")
	}
	return es
}

// A call link with a made-up id does not grow the cache.
func TestReader_CallLinksDoNotFillTheCache(t *testing.T) {
	fs := newFakeReaderStore()
	r := NewReader(fs, "", 0)
	for i := range 50 {
		k := objectKey(DefaultKeyPrefix, int64(i), at(i), 1, 1, "pod")
		o, _ := parseKey(DefaultKeyPrefix, k)
		if _, err := r.Call(context.Background(), callID(DefaultKeyPrefix, o, 0)); !errors.Is(err, ErrCallNotFound) {
			t.Fatalf("made-up id: err %v, want ErrCallNotFound", err)
		}
	}
	if n := len(r.cache); n != 0 {
		t.Errorf("the cache holds %d objects after made-up call links, want 0", n)
	}
}

// Reader and Ring are both the routes' Log.
func TestReader_ImplementsLog(t *testing.T) {
	var _ Log = NewReader(newFakeReaderStore(), "", 0)
	var _ Log = NewRing(1)
}
