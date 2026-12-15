package appstore_test

import (
	"crypto/ed25519"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// knockHost is the host the Store signs a knock for: baseURL's.
const knockHost = "localhost:5173"

// fakeQueue keeps a task's unique lock, or its id, as asynq does while the
// task waits or runs: a second task of the same type and payload, or the
// same id, is refused until done frees it. It refuses a task that is not a
// sync run once with a unique lock, or with an id kept a minute. With err
// set it refuses every task.
type fakeQueue struct {
	mu     sync.Mutex
	queued []string
	held   map[string]bool
	err    error
}

func (f *fakeQueue) EnqueueTask(task *asynq.Task, opts ...asynq.Option) error {
	retries, unique, id, keep := -1, time.Duration(0), "", time.Duration(0)
	for _, o := range opts {
		switch o.Type() {
		case asynq.MaxRetryOpt:
			retries = o.Value().(int)
		case asynq.UniqueOpt:
			unique = o.Value().(time.Duration)
		case asynq.TaskIDOpt:
			id = o.Value().(string)
		case asynq.RetentionOpt:
			keep = o.Value().(time.Duration)
		}
	}
	if task.Type() != appstore.TaskSync || retries != 0 || (unique <= 0) == (id == "" || keep != time.Minute) {
		return fmt.Errorf("task %s: %d retries, unique %s, id %q kept %s; want a sync with no retry and a unique lock or an id kept a minute",
			task.Type(), retries, unique, id, keep)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.err != nil {
		return f.err
	}
	slot := string(task.Payload())
	if id != "" {
		slot = id
	}
	if f.held[slot] {
		if id != "" {
			return fmt.Errorf("enqueue %s task: %w", task.Type(), asynq.ErrTaskIDConflict)
		}
		return fmt.Errorf("enqueue %s task: %w", task.Type(), asynq.ErrDuplicateTask)
	}
	if f.held == nil {
		f.held = map[string]bool{}
	}
	f.held[slot] = true
	f.queued = append(f.queued, slot)
	return nil
}

// done ends the task queued in slot, as asynq does when it succeeds.
func (f *fakeQueue) done(slot string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.held, slot)
}

func (f *fakeQueue) count() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.queued)
}

// storeKey is the Store's test signing key, trusted under storeKeyID.
var storeKey = ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))

const storeKeyID = "store-test"

// A knock queues a sync only when the Store signed it for this server's own
// host within the allowed skew. Every refused knock gets the same 403 and no
// body; a signed one gets 202 and no body, connected or not.
func TestIntegrationAppStore_StoreSyncRequestSigned(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		StoreKeys: map[string]ed25519.PublicKey{storeKeyID: storeKey.Public().(ed25519.PublicKey)}}, nil)
	queue := &fakeQueue{}
	svc.SetTaskQueue(queue, pool)
	// Each knock comes from its own address, below the route's rate limit.
	knocks := 0
	knock := func(sign func(http.Header), requestHost string, want int) {
		t.Helper()
		knocks++
		req := httptest.NewRequest(http.MethodPost, storeapi.PathSyncRequest, nil)
		req.Host = requestHost
		req.RemoteAddr = fmt.Sprintf("192.0.2.%d:1234", knocks)
		if sign != nil {
			sign(req.Header)
		}
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != want || rec.Body.Len() != 0 {
			t.Fatalf("knock: %d %q, want %d and no body", rec.Code, rec.Body, want)
		}
	}
	signed := func(host string, at time.Time, keyID string, key ed25519.PrivateKey) func(http.Header) {
		return func(h http.Header) { extsign.SignSyncRequest(h, host, at, keyID, key) }
	}
	now := time.Now()

	knock(signed(knockHost, now, storeKeyID, storeKey), knockHost, http.StatusAccepted)
	knock(nil, knockHost, http.StatusForbidden)
	knock(signed("evil.example", now, storeKeyID, storeKey), knockHost, http.StatusForbidden)
	if queue.count() != 0 {
		t.Fatalf("a server that is not connected queued %v", queue.queued)
	}

	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	other := ed25519.NewKeyFromSeed(append(make([]byte, ed25519.SeedSize-1), 1))
	notices := errtracktest.Install(t)
	// A knock that names the Store's key and fails tells the team: the
	// Store's own knocks are refused until someone fixes the key, host or clock.
	for _, c := range []struct {
		name   string
		sign   func(http.Header)
		notice bool
	}{
		{"unsigned", nil, false},
		{"an unknown key id", signed(knockHost, now, "other", storeKey), false},
		{"another key", signed(knockHost, now, storeKeyID, other), true},
		{"another host", signed("evil.example", now, storeKeyID, storeKey), true},
		{"six minutes old", signed(knockHost, now.Add(-6*time.Minute), storeKeyID, storeKey), true},
		{"six minutes from the future", signed(knockHost, now.Add(6*time.Minute), storeKeyID, storeKey), true},
		{"a time that is not a number", func(h http.Header) {
			extsign.SignSyncRequest(h, knockHost, now, storeKeyID, storeKey)
			h.Set(extsign.SyncTimeHeader, h.Get(extsign.SyncTimeHeader)+".0")
		}, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			notices.Reset()
			knock(c.sign, knockHost, http.StatusForbidden)
			if queue.count() != 0 {
				t.Fatalf("a knock %s queued %v", c.name, queue.queued)
			}
			if got := notices.Len() == 1; got != c.notice {
				t.Fatalf("a knock %s sent %d notices, want a notice: %v", c.name, notices.Len(), c.notice)
			}
		})
	}
	// The host signed for is this server's own, not the request's Host.
	knock(signed("evil.example", now, storeKeyID, storeKey), "evil.example", http.StatusForbidden)
	if queue.count() != 0 {
		t.Fatalf("a knock signed for the request's Host queued %v", queue.queued)
	}

	knock(signed(knockHost, now.Add(-4*time.Minute), storeKeyID, storeKey), "proxy.internal", http.StatusAccepted)
	if queue.count() != 1 {
		t.Fatalf("a signed knock on a connected server queued %v, want one sync", queue.queued)
	}

	// A signed knock that cannot be queued gets 503, so the Store tries again.
	queue.err = errors.New("redis down")
	knock(signed(knockHost, now, storeKeyID, storeKey), knockHost, http.StatusServiceUnavailable)
}

// One sync runs and one waits: a knock while one waits adds nothing, a
// knock while one runs books exactly one more.
func TestIntegrationAppStore_StoreSyncRequestOneWaiting(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	queue := &fakeQueue{}
	svc.SetTaskQueue(queue, pool)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	ctx := testutil.Ctx()
	requestSync := func(n int) {
		t.Helper()
		for range n {
			if err := svc.RequestSync(ctx); err != nil {
				t.Fatal(err)
			}
		}
	}

	requestSync(5)
	if len(queue.queued) != 2 || queue.queued[0] == queue.queued[1] {
		t.Fatalf("five knocks queued %v, want one sync and one waiting", queue.queued)
	}
	queue.done(queue.queued[0])
	requestSync(3)
	if len(queue.queued) != 3 || queue.queued[2] != queue.queued[0] {
		t.Fatalf("knocks after the first sync ended queued %v, want one more", queue.queued)
	}
}

// A sync waits while another holds the lock, on any pod: it starts only
// once the other one ends.
func TestIntegrationAppStore_StoreSyncRunsAlone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	svc.SetTaskQueue(&fakeQueue{}, pool)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	ctx := testutil.Ctx()
	reports := func() int {
		store.mu.Lock()
		defer store.mu.Unlock()
		return len(store.reports)
	}

	running, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	// Closing the connection ends the lock; a failed test closes it too, or
	// the database cleanup waits for it.
	var once sync.Once
	end := func() {
		once.Do(func() {
			if err := running.Conn().Close(ctx); err != nil {
				t.Error(err)
			}
			running.Release()
		})
	}
	defer end()
	if err := db.New(running).LockAppStoreSync(ctx); err != nil {
		t.Fatal(err)
	}
	before := reports()
	finished := make(chan error, 1)
	go func() { finished <- svc.HandleSyncTask(ctx, asynq.NewTask(appstore.TaskSync, nil)) }()
	// The sync is known to wait once Postgres shows its lock not granted.
	for deadline := time.Now().Add(10 * time.Second); ; {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_locks l JOIN pg_database d ON d.oid = l.database
			WHERE l.locktype = 'advisory' AND NOT l.granted AND d.datname = current_database()`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting == 1 {
			break
		}
		select {
		case err := <-finished:
			t.Fatalf("a sync ran while another held the lock: %v", err)
		default:
		}
		if time.Now().After(deadline) {
			t.Fatal("the sync never waited for the lock")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if n := reports(); n != before {
		t.Fatalf("a sync reported while another held the lock: %d reports, want %d", n, before)
	}

	end()
	select {
	case err := <-finished:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the sync did not run once the other ended")
	}
	if n := reports(); n != before+1 {
		t.Fatalf("after the other ended: %d reports, want %d", n, before+1)
	}
}

// A sign-up that finds no papers asks for a sync at most once a minute for
// the whole server, however often anyone opens the sign-up page.
func TestIntegrationAppStore_PapersSyncOncePerMinute(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})
	queue := &fakeQueue{}
	svc.SetTaskQueue(queue, pool)
	ctx := testutil.Ctx()
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}

	signUp := func(at time.Time) {
		t.Helper()
		if _, err := svc.SignupPapersAt(ctx, at); err == nil {
			t.Fatal("a shared server with no papers gave papers")
		}
	}
	minute := time.Now().Truncate(time.Minute).Add(time.Minute)
	for _, at := range []time.Time{minute, minute.Add(time.Second), minute.Add(59 * time.Second)} {
		signUp(at)
	}
	if queue.count() != 1 {
		t.Fatalf("three sign-ups in one minute queued %v, want one sync", queue.queued)
	}
	signUp(minute.Add(time.Minute))
	if queue.count() != 2 {
		t.Fatalf("a sign-up the next minute queued %v, want one more sync", queue.queued)
	}
}
