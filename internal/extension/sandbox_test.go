package extension

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"openloc/pkg/extsdk"
)

// entryFor compiles p's module in rt and holds it for the test.
func entryFor(t *testing.T, rt *Runtime, p Package) *cacheEntry {
	t.Helper()
	e, err := rt.acquire(context.Background(), Call{Manifest: p.Manifest, SHA256: p.SHA256, Wasm: p.load})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { rt.release(e) })
	return e
}

// waitForWaiters returns once n callers are blocked waiting in s.
func waitForWaiters(t *testing.T, s *Sandboxes, n int) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		s.mu.Lock()
		w := s.waiting
		s.mu.Unlock()
		if w == n {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("%d callers waiting, want %d", w, n)
		}
		time.Sleep(time.Millisecond)
	}
}

func shortCtx(t *testing.T) context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), 200*time.Millisecond)
	t.Cleanup(cancel)
	return ctx
}

// A set grows one sandbox at a time up to its limit; then callers wait.
func TestSandboxes_SetGrowsToItsLimitThenWaits(t *testing.T) {
	rt := NewRuntime(nil, nil).WithSandboxes(NewSandboxes(2, 10))
	e := entryFor(t, rt, mtPackage(t))
	key := setKey{rt: rt, tenant: 1, extID: "mockmt"}
	s := rt.sandboxes

	a, err := s.acquire(context.Background(), key, e)
	if err != nil {
		t.Fatal(err)
	}
	s.release(key, a, true)
	again, err := s.acquire(context.Background(), key, e)
	if err != nil {
		t.Fatal(err)
	}
	if again != a || s.Stats().Alive != 1 {
		t.Fatalf("an idle sandbox was not reused (alive %d)", s.Stats().Alive)
	}
	b, err := s.acquire(context.Background(), key, e)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := s.acquire(shortCtx(t), key, e); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("third acquire = %v, want it to wait at the limit of 2", err)
	}
	got := make(chan *sandbox)
	go func() {
		sb, _ := s.acquire(context.Background(), key, e)
		got <- sb
	}()
	waitForWaiters(t, s, 1)
	s.release(key, b, true)
	if sb := <-got; sb != b {
		t.Fatal("the waiting caller did not get the released sandbox")
	}
	if st := s.Stats(); st.Alive != 2 || st.Waits == 0 {
		t.Fatalf("stats = %+v, want 2 alive and a recorded wait", st)
	}
	s.release(key, again, true)
}

// At the server-wide limit the idle sandbox unused longest goes, whatever its
// organization; when none is idle, callers wait. A call's own sandbox counts.
func TestSandboxes_ServerWideLimit(t *testing.T) {
	rt := NewRuntime(nil, nil).WithSandboxes(NewSandboxes(4, 2))
	p := mtPackage(t)
	e := entryFor(t, rt, p)
	s := rt.sandboxes
	keyA := setKey{rt: rt, tenant: 1, extID: "mockmt"}
	keyB := setKey{rt: rt, tenant: 2, extID: "mockmt"}

	a, err := s.acquire(context.Background(), keyA, e)
	if err != nil {
		t.Fatal(err)
	}
	s.release(keyA, a, true) // idle in organization 1
	b1, err := s.acquire(context.Background(), keyB, e)
	if err != nil {
		t.Fatal(err)
	}
	b2, err := s.acquire(context.Background(), keyB, e)
	if err != nil {
		t.Fatal(err)
	}
	if st := s.Stats(); st.Alive != 2 {
		t.Fatalf("alive = %d, want 2: the idle sandbox of organization 1 makes room", st.Alive)
	}
	if _, err := s.acquire(shortCtx(t), keyA, e); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("acquire at the limit with none idle = %v, want a wait", err)
	}
	s.mu.Lock()
	left := s.sets[keyA]
	s.mu.Unlock()
	if left != nil {
		t.Fatalf("set of organization 1 after a caller gave up = %+v, want it gone with no place counted", left)
	}
	err = rt.Invoke(shortCtx(t), Call{Manifest: p.Manifest, Wasm: p.load, SHA256: p.SHA256, Function: extsdk.FuncCheckKey,
		Input: extsdk.CheckKeyRequest{}}, nil)
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("a call at the limit = %v, want a wait", err)
	}
	s.release(keyB, b1, true)
	s.release(keyB, b2, false) // a failed sandbox is closed
	if st := s.Stats(); st.Alive != 1 {
		t.Fatalf("alive = %d, want 1", st.Alive)
	}
}

// A caller waiting for a place under the server-wide limit keeps its set:
// the janitor does not drop it meanwhile, and the sandbox it gets goes back
// into that set.
func TestSandboxes_WaiterKeepsItsSet(t *testing.T) {
	rt := NewRuntime(nil, nil).WithSandboxes(NewSandboxes(4, 1))
	e := entryFor(t, rt, mtPackage(t))
	s := rt.sandboxes
	keyA := setKey{rt: rt, tenant: 1, extID: "mockmt"}
	keyB := setKey{rt: rt, tenant: 2, extID: "mockmt"}

	a, err := s.acquire(context.Background(), keyA, e)
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan *sandbox)
	go func() {
		sb, err := s.acquire(context.Background(), keyB, e)
		if err != nil {
			t.Error(err)
		}
		got <- sb
	}()
	waitForWaiters(t, s, 1)
	s.dropIdle(time.Now())
	s.release(keyA, a, false)
	b := <-got
	s.release(keyB, b, true)
	s.mu.Lock()
	set := s.sets[keyB]
	s.mu.Unlock()
	if set == nil || len(set.idle) != 1 || set.idle[0] != b || set.busy != 0 {
		t.Fatalf("set of organization 2 = %+v, want the released sandbox idle in it", set)
	}
	if st := s.Stats(); st.Alive != 1 {
		t.Fatalf("alive = %d, want 1", st.Alive)
	}
}

// 30% of the memory limit at 10 MB a sandbox, never below one set.
func TestMaxSandboxesFor(t *testing.T) {
	for limit, want := range map[uint64]int{2 << 30: 61, 1 << 30: 30, 64 << 20: DefaultSandboxesPerOrg} {
		if got := maxSandboxesFor(limit); got != want {
			t.Errorf("maxSandboxesFor(%d MiB) = %d, want %d", limit>>20, got, want)
		}
	}
}

// The first cgroup file with a number is the limit; "max" means none.
func TestMemoryLimit(t *testing.T) {
	dir := t.TempDir()
	limited, unlimited := filepath.Join(dir, "limited"), filepath.Join(dir, "unlimited")
	if err := os.WriteFile(limited, []byte("536870912\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(unlimited, []byte("max\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := memoryLimit([]string{filepath.Join(dir, "missing"), unlimited, limited}); got != 512<<20 {
		t.Fatalf("limit = %d, want 512 MiB from the first file with a number", got)
	}
	if got, machine := memoryLimit([]string{unlimited}), memoryLimit(nil); got != machine {
		t.Fatalf("limit with no cgroup limit = %d, want the machine's %d", got, machine)
	}
}

// The meter counts the memory a sandbox holds, its capacity, not the part
// the module uses.
func TestMemMeter_CountsCapacity(t *testing.T) {
	var m memMeter
	mem := m.Allocate(1<<20, 64<<20)
	mem.Reallocate(1<<20 + 1)
	if got := m.size(); got != 2<<20 {
		t.Fatalf("meter = %d, want 2 MiB: growing past the capacity doubles it", got)
	}
	mem.Free()
	if got := m.size(); got != 0 {
		t.Fatalf("meter after free = %d, want 0", got)
	}
}
