package llmdebug

// Reader reads back what Store wrote: one org's calls for the org's pages, the
// newest calls of every org for the platform page, and one call by its id.
//
// Two design points that are not obvious:
//
//   - **The cursor is entry time, not a sequence.** Ring.Seq is assigned
//     per-process, and prod runs several replicas with no sticky sessions:
//     consecutive polls land on different pods, so a pod-local counter would
//     produce duplicates and gaps. Entry.Time in microseconds is derived from
//     content, so every pod computes the same cursor for the same entry. Seq
//     is overwritten with it on load.
//
//   - **Objects are immutable, so parsing is cached by key.** A read lists the
//     folder (cheap) and downloads only keys it has not seen, several at a
//     time. The cache holds at most maxCachedEntries calls and maxCachedObjects
//     objects, and drops the least recently read objects first. An object that failed to load is tried
//     again after failedRetry, and a call link always tries it again.
//
//   - **The cross-org feed lists markers, not folders.** Every object has a
//     marker under feed/ (keys.go), in time order. A poll lists only the
//     markers after the newest one it has seen, when the store can (afterLister),
//     and every feedRelist the markers from a little before the oldest one it
//     keeps, which drops pruned markers and picks up one a pod with a slower
//     clock wrote behind the cursor. The prune keeps
//     markers for the newest platformWindow calls only.

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"sort"
	"strings"
	"sync"
	"time"

	"golang.org/x/sync/errgroup"

	"openloc/internal/logging"
)

// afterLister lists the keys under prefix that sort after startAfter.
// *file.Storage implements it; a store without it gets a full listing on
// every feed poll.
type afterLister interface {
	ListKeysAfter(ctx context.Context, prefix, startAfter string) ([]string, error)
}

// readerStore is the storage seam for reading — list + get. *file.Storage
// satisfies it.
type readerStore interface {
	ListKeys(ctx context.Context, prefix string) ([]string, error)
	Download(ctx context.Context, key string) (io.ReadCloser, error)
}

const (
	// DefaultKeep is how many calls each org keeps: the reader shows them and
	// the prune deletes what is older.
	DefaultKeep = 1000

	// maxPerPoll bounds one response of the platform feed. When more is new,
	// the NEWEST are returned and the cursor jumps forward.
	maxPerPoll = 200

	// platformWindow is how many calls of all orgs together the platform page
	// and the cross-org search read.
	platformWindow = 2000

	// maxCachedEntries bounds parsed-call memory: an entry is up to 96 KiB of
	// bodies and document context plus its prompts.
	maxCachedEntries = 10000

	// maxCachedObjects bounds the cache's keys, so objects that hold few or no
	// calls cannot grow it either.
	maxCachedObjects = 5000

	// feedRelist is how often the feed lists its whole window again.
	feedRelist = time.Minute

	// listTimeout / getTimeout bound one read's storage work so a wedged object
	// store surfaces as an empty feed rather than a hanging request.
	listTimeout = 10 * time.Second
	getTimeout  = 15 * time.Second

	// snapshotTimeout bounds one search's storage work, list and loads together:
	// a request waits at most this long for a cold cache.
	snapshotTimeout = 20 * time.Second

	// loadConcurrency is how many objects one read downloads at once.
	loadConcurrency = 8

	// failedRetry is how long a read skips an object whose load failed.
	failedRetry = time.Minute
)

// Reader implements Log over the objects Store wrote.
type Reader struct {
	store  readerStore
	prefix string
	keep   int
	now    func() time.Time

	mu      sync.Mutex
	cache   map[string]*cachedObject
	entries int    // calls held by cache
	tick    uint64 // read counter for least-recently-read eviction

	feedMu     sync.Mutex
	feedKeys   []string  // the feed's markers seen, ascending
	feedListed time.Time // when the feed's window was last listed again
}

type cachedObject struct {
	entries  []Entry
	used     uint64
	failedAt time.Time // zero when the object loaded
}

// errSkipped is a cached load failure a read does not retry yet.
var errSkipped = errors.New("llm debug object failed to load recently")

// NewReader returns a Reader over prefix (defaults to DefaultKeyPrefix) that
// shows each org's last keep calls (defaults to DefaultKeep).
func NewReader(store readerStore, prefix string, keep int) *Reader {
	if prefix == "" {
		prefix = DefaultKeyPrefix
	}
	if keep <= 0 {
		keep = DefaultKeep
	}
	return &Reader{store: store, prefix: prefix, keep: keep, now: time.Now, cache: map[string]*cachedObject{}}
}

// TenantSnapshot returns one org's last calls, newest first, and whether the
// read finished in time. Implements Log.
func (r *Reader) TenantSnapshot(ctx context.Context, tenantID int64) ([]Entry, bool) {
	folder := tenantPrefix(r.prefix, tenantID)
	list := func(ctx context.Context) ([]string, error) {
		keys, err := r.store.ListKeys(ctx, folder)
		if err == nil {
			r.forgetMissing(folder, keys)
		}
		return keys, err
	}
	return r.snapshot(ctx, folder, list, r.keep, func(k string) (object, bool) { return parseKey(r.prefix, k) })
}

// Snapshot returns the newest calls of every org, newest first, found through
// the feed markers. Implements Snapshotter.
func (r *Reader) Snapshot(ctx context.Context) ([]Entry, bool) {
	return r.snapshot(ctx, feedPrefix(r.prefix), r.feedListing, platformWindow, func(k string) (object, bool) { return parseFeedKey(r.prefix, k) })
}

// feedListing returns the feed's markers for the newest platformWindow calls:
// the markers after the newest one seen, added to those seen before, or the
// window listed again every feedRelist.
func (r *Reader) feedListing(ctx context.Context) ([]string, error) {
	r.feedMu.Lock()
	defer r.feedMu.Unlock()
	folder := feedPrefix(r.prefix)
	after, incremental := r.store.(afterLister)
	if incremental && len(r.feedKeys) > 0 && r.now().Sub(r.feedListed) < feedRelist {
		fresh, err := after.ListKeysAfter(ctx, folder, r.feedKeys[len(r.feedKeys)-1])
		if err != nil {
			return nil, err
		}
		r.feedKeys = r.trimFeed(append(r.feedKeys, fresh...))
		return slices.Clone(r.feedKeys), nil
	}
	var keys []string
	var err error
	if incremental && len(r.feedKeys) > 0 {
		// The relist starts a little before the oldest marker kept, so it
		// reads the window and what came after, not every marker the prune
		// has yet to delete.
		keys, err = after.ListKeysAfter(ctx, folder, r.relistFloor())
		// The prune deleted markers inside the window: the older ones that
		// belong in it now sit below the floor, so list the whole folder,
		// which the prune has just made short.
		if err == nil && feedCalls(r.trimFeed(keys), r.prefix) < platformWindow {
			keys, err = r.store.ListKeys(ctx, folder)
		}
	} else {
		keys, err = r.store.ListKeys(ctx, folder)
	}
	if err != nil {
		return nil, err
	}
	r.feedKeys = r.trimFeed(keys)
	r.feedListed = r.now()
	return slices.Clone(r.feedKeys), nil
}

// feedCalls is how many calls the markers name.
func feedCalls(markers []string, prefix string) int {
	n := 0
	for _, m := range markers {
		if o, ok := parseFeedKey(prefix, m); ok {
			n += o.calls
		}
	}
	return n
}

// feedSkew is how far before the oldest kept marker a relist starts, to pick
// up a marker a pod with a slower clock wrote there.
const feedSkew = time.Minute

// relistFloor is the key a relist starts after: feedSkew before the oldest
// marker kept.
func (r *Reader) relistFloor() string {
	o, ok := parseFeedKey(r.prefix, r.feedKeys[0])
	if !ok {
		return ""
	}
	floor := max(o.ms-feedSkew.Milliseconds(), 0)
	return fmt.Sprintf("%s%013d", feedPrefix(r.prefix), floor)
}

// trimFeed keeps the markers of the newest platformWindow calls, ascending.
func (r *Reader) trimFeed(keys []string) []string {
	objs := newestObjects(keys, func(k string) (object, bool) { return parseFeedKey(r.prefix, k) }, platformWindow)
	out := make([]string, 0, len(objs))
	for _, o := range objs {
		out = append(out, feedKey(r.prefix, o))
	}
	slices.Sort(out)
	return out
}

// Since returns the platform feed's calls with a cursor greater than after,
// ascending, plus the cursor to poll with next. Implements Source.
//
// Storage errors are logged and treated as "nothing new" rather than surfaced:
// a failed read should leave the viewer showing what it already has.
func (r *Reader) Since(after uint64) ([]Entry, uint64) {
	entries, _ := r.Snapshot(context.Background())
	last := after
	var fresh []Entry
	for _, e := range entries { // newest first
		if e.Seq <= after {
			break
		}
		if e.Seq > last {
			last = e.Seq
		}
		if len(fresh) < maxPerPoll {
			fresh = append(fresh, e)
		}
	}
	slices.Reverse(fresh)
	return fresh, last
}

// Call returns the call id names, or ErrCallNotFound when the id is not one
// Reader made or the prune has deleted its object. Implements Log.
func (r *Reader) Call(ctx context.Context, id string) (Entry, error) {
	o, line, ok := parseCallID(r.prefix, id)
	if !ok {
		return Entry{}, ErrCallNotFound
	}
	entries, err := r.object(ctx, o, true)
	if err != nil {
		// A deleted object fails the download; listing it tells "gone" from
		// "storage is down".
		lctx, cancel := context.WithTimeout(ctx, listTimeout)
		defer cancel()
		keys, lerr := r.store.ListKeys(lctx, o.key)
		if lerr == nil && !slices.Contains(keys, o.key) {
			return Entry{}, ErrCallNotFound
		}
		return Entry{}, err
	}
	want := callID(r.prefix, o, line)
	for _, e := range entries {
		if e.ID == want {
			return e, nil
		}
	}
	return Entry{}, ErrCallNotFound
}

// snapshot reads the newest objects list returns until they hold limit
// calls. parse turns a listed key into the object to read; folder names the
// listing in logs.
func (r *Reader) snapshot(ctx context.Context, folder string, list func(context.Context) ([]string, error), limit int, parse func(string) (object, bool)) ([]Entry, bool) {
	ctx, cancel := context.WithTimeout(ctx, snapshotTimeout)
	defer cancel()
	lctx, lcancel := context.WithTimeout(ctx, listTimeout)
	keys, err := list(lctx)
	lcancel()
	if err != nil {
		logging.Warn(ctx, err, "list llm debug objects", "llm-debug-list-failed",
			logging.Label("prefix", folder))
		return nil, false
	}

	objs := newestObjects(keys, parse, limit)
	loaded := make([][]Entry, len(objs))
	var g errgroup.Group
	g.SetLimit(loadConcurrency)
	for i, o := range objs {
		g.Go(func() error {
			if ctx.Err() != nil {
				return nil
			}
			entries, err := r.object(ctx, o, false)
			if err != nil && ctx.Err() == nil && !errors.Is(err, errSkipped) {
				// One unreadable object must not blank the whole feed.
				logging.Warn(context.Background(), err, "read llm debug object", "llm-debug-read-failed",
					logging.Label("key", o.key))
			}
			loaded[i] = entries
			return nil
		})
	}
	_ = g.Wait() // the workers return no error; failures are logged above
	complete := ctx.Err() == nil

	var out []Entry
	for _, entries := range loaded {
		out = append(out, entries...)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].Seq > out[j].Seq })
	if len(out) > limit {
		out = out[:limit]
	}
	return out, complete
}

// newestObjects parses keys and returns the newest objects, newest first,
// until they hold at least limit calls.
func newestObjects(keys []string, parse func(string) (object, bool), limit int) []object {
	objs := make([]object, 0, len(keys))
	for _, k := range keys {
		if o, ok := parse(k); ok {
			objs = append(objs, o)
		}
	}
	sort.Slice(objs, func(i, j int) bool {
		if objs[i].ms != objs[j].ms {
			return objs[i].ms > objs[j].ms
		}
		return objs[i].key > objs[j].key
	})
	calls := 0
	for i, o := range objs {
		if calls >= limit {
			return objs[:i]
		}
		calls += o.calls
	}
	return objs
}

// object returns one object's calls, from the cache or storage. A load that
// failed less than failedRetry ago answers errSkipped, unless retry is set.
func (r *Reader) object(ctx context.Context, o object, retry bool) ([]Entry, error) {
	r.mu.Lock()
	if c, ok := r.cache[o.key]; ok {
		r.tick++
		c.used = r.tick
		if c.failedAt.IsZero() {
			r.mu.Unlock()
			return c.entries, nil
		}
		if !retry && r.now().Sub(c.failedAt) < failedRetry {
			r.mu.Unlock()
			return nil, errSkipped
		}
	}
	r.mu.Unlock()

	entries, err := r.load(ctx, o)
	if err != nil {
		// A call link names any key it likes, so only a listed object's
		// failure is remembered; a link tries again every time anyway.
		if ctx.Err() == nil && !retry {
			r.put(o.key, nil, r.now())
		}
		return nil, err
	}
	r.put(o.key, entries, time.Time{})
	return entries, nil
}

// put caches one object's calls, or its failed load, then drops the least
// recently read objects while the cache holds more than maxCachedEntries calls
// or maxCachedObjects objects.
func (r *Reader) put(key string, entries []Entry, failedAt time.Time) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if old, ok := r.cache[key]; ok {
		r.entries -= len(old.entries)
	}
	r.tick++
	r.cache[key] = &cachedObject{entries: entries, used: r.tick, failedAt: failedAt}
	r.entries += len(entries)
	for (r.entries > maxCachedEntries || len(r.cache) > maxCachedObjects) && len(r.cache) > 1 {
		oldest, oldestUsed := "", ^uint64(0)
		for k, c := range r.cache {
			if k != key && c.used < oldestUsed {
				oldest, oldestUsed = k, c.used
			}
		}
		r.entries -= len(r.cache[oldest].entries)
		delete(r.cache, oldest)
	}
}

// forgetMissing drops the cached objects under folder that the listing no
// longer holds: the prune deleted them.
func (r *Reader) forgetMissing(folder string, keys []string) {
	live := make(map[string]bool, len(keys))
	for _, k := range keys {
		live[k] = true
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	for k, c := range r.cache {
		if strings.HasPrefix(k, folder) && !live[k] {
			r.entries -= len(c.entries)
			delete(r.cache, k)
		}
	}
}

// load downloads one object and parses its NDJSON lines.
func (r *Reader) load(ctx context.Context, o object) ([]Entry, error) {
	ctx, cancel := context.WithTimeout(ctx, getTimeout)
	defer cancel()

	rc, err := r.store.Download(ctx, o.key)
	if err != nil {
		return nil, err
	}
	defer rc.Close()

	var out []Entry
	sc := bufio.NewScanner(rc)
	// Entry bodies are capped at 32 KiB each, so a line can exceed bufio's
	// default 64 KiB limit once the bodies and the document context are near the cap.
	sc.Buffer(make([]byte, 0, 64<<10), 1<<20)
	line := 0
	for sc.Scan() {
		text := strings.TrimSpace(sc.Text())
		if text == "" {
			continue
		}
		n := line
		line++
		var e Entry
		if err := json.Unmarshal([]byte(text), &e); err != nil {
			continue // skip a corrupt line rather than lose the object
		}
		// The cursor: content-derived, so every replica agrees.
		e.Seq = uint64(e.Time.UnixMicro())
		e.ID = callID(r.prefix, o, n)
		// The folder decides the org, whatever the line says.
		e.TenantID = o.tenant
		out = append(out, e)
	}
	if err := sc.Err(); err != nil {
		return nil, err
	}
	return out, nil
}
