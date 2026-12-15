package extension

import (
	"context"
	"sync"
	"time"

	extism "github.com/extism/go-sdk"
	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/experimental"
)

// A sandbox is one running instance of a module. Exchange functions run on
// small sets of reused sandboxes, one set per organization and integration,
// never shared between organizations: a call can leave data behind in its
// sandbox's memory. Every other function runs in a new sandbox closed at its
// end. Both count toward one limit for the whole process.

const (
	// DefaultSandboxesPerOrg is the size limit of one set.
	DefaultSandboxesPerOrg = 4
	// sandboxIdleTTL drops a sandbox nobody used for this long.
	sandboxIdleTTL = 60 * time.Second
	// sandboxMaxMemory drops a reused sandbox whose memory grew past it: a
	// module's memory never shrinks, and stays near 6 MB in normal work.
	sandboxMaxMemory = 16 << 20
	// sandboxBytes is the memory one sandbox is planned with when the limit
	// comes from the server's memory.
	sandboxBytes = 10 << 20
	// sandboxMemoryShare is the part of the server's memory sandboxes may use.
	sandboxMemoryShare = 0.3
)

// Sandboxes holds the reused sandboxes and counts every live one. One value
// serves the whole process (DefaultSandboxes).
type Sandboxes struct {
	mu      sync.Mutex
	perOrg  int
	max     int
	alive   int
	sets    map[setKey]*sandboxSet
	changed chan struct{}
	// janitor is true while the goroutine dropping idle sandboxes runs.
	janitor bool
	idleTTL time.Duration

	// waiting is how many callers are blocked in wait now.
	waiting  int
	waits    int64
	waitTime time.Duration
}

// setKey names one set: a Runtime's module of one integration for one
// organization.
type setKey struct {
	rt     *Runtime
	tenant int64
	extID  string
}

type sandboxSet struct {
	entry *cacheEntry
	idle  []*sandbox // most recently used last
	busy  int
}

type sandbox struct {
	plugin   *extism.Plugin
	entry    *cacheEntry
	rt       *Runtime
	mem      *memMeter
	lastUsed time.Time
	// output logs the module's stdout and stderr; nil when not captured.
	output []*outputLog
}

// DefaultSandboxes is the process's sandbox limits; ConfigureSandboxes sets
// them at start.
var DefaultSandboxes = NewSandboxes(DefaultSandboxesPerOrg, 0)

// NewSandboxes returns limits of perOrg per set and max in all; max 0 takes
// it from the server's memory (MaxSandboxesFromMemory).
func NewSandboxes(perOrg, max int) *Sandboxes {
	if perOrg <= 0 {
		perOrg = DefaultSandboxesPerOrg
	}
	if max <= 0 {
		max = MaxSandboxesFromMemory()
	}
	return &Sandboxes{perOrg: perOrg, max: max, sets: map[setKey]*sandboxSet{},
		changed: make(chan struct{}), idleTTL: sandboxIdleTTL}
}

// ConfigureSandboxes sets the process's limits (EXTENSION_SANDBOXES_PER_ORG,
// EXTENSION_MAX_SANDBOXES); 0 keeps the default.
func ConfigureSandboxes(perOrg, max int) {
	s := DefaultSandboxes
	n := NewSandboxes(perOrg, max)
	s.mu.Lock()
	s.perOrg, s.max = n.perOrg, n.max
	s.broadcastLocked()
	s.mu.Unlock()
}

// SandboxStats are the numbers the server exports.
type SandboxStats struct {
	Alive, Limit int
	// Waits counts the callers that waited for a sandbox, WaitTime their
	// time in all.
	Waits    int64
	WaitTime time.Duration
}

// Stats returns the current numbers.
func (s *Sandboxes) Stats() SandboxStats {
	s.mu.Lock()
	defer s.mu.Unlock()
	return SandboxStats{Alive: s.alive, Limit: s.max, Waits: s.waits, WaitTime: s.waitTime}
}

func (s *Sandboxes) broadcastLocked() {
	close(s.changed)
	s.changed = make(chan struct{})
}

// wait blocks until something changes or ctx ends; the caller holds s.mu,
// which wait releases and takes back.
func (s *Sandboxes) wait(ctx context.Context) error {
	ch := s.changed
	s.waiting++
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.waiting--
	}()
	select {
	case <-ch:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// evictIdleLocked closes the idle sandbox unused longest in any set to free
// one place; false when none is idle. The caller keeps the place.
func (s *Sandboxes) evictIdleLocked(closing *[]*sandbox) bool {
	var oldest *sandbox
	var from *sandboxSet
	for _, set := range s.sets {
		if len(set.idle) > 0 && (oldest == nil || set.idle[0].lastUsed.Before(oldest.lastUsed)) {
			oldest, from = set.idle[0], set
		}
	}
	if oldest == nil {
		return false
	}
	from.idle = from.idle[1:]
	*closing = append(*closing, oldest)
	return true
}

// reserveLocked takes a place under the limit for a new sandbox, waiting
// when all are taken and none is idle. The caller holds s.mu.
func (s *Sandboxes) reserveLocked(ctx context.Context, closing *[]*sandbox, waited *bool) error {
	for {
		if s.alive < s.max {
			s.alive++
			return nil
		}
		if s.evictIdleLocked(closing) {
			return nil
		}
		*waited = true
		if err := s.wait(ctx); err != nil {
			return err
		}
	}
}

func (s *Sandboxes) noteWait(start time.Time) {
	s.waits++
	s.waitTime += time.Since(start)
}

// acquire returns a sandbox of key's set for entry: an idle one, or a new
// one while the set is below its limit; otherwise it waits.
func (s *Sandboxes) acquire(ctx context.Context, key setKey, entry *cacheEntry) (*sandbox, error) {
	start := time.Now()
	waited := false
	var closing []*sandbox
	defer func() { closeAll(closing) }()

	s.mu.Lock()
	for {
		set := s.sets[key]
		if set == nil {
			set = &sandboxSet{entry: entry}
			s.sets[key] = set
		}
		if set.entry != entry {
			// The integration was updated: its old sandboxes go.
			closing = append(closing, set.idle...)
			s.alive -= len(set.idle)
			set.idle, set.entry = nil, entry
			s.broadcastLocked()
		}
		if n := len(set.idle); n > 0 {
			sb := set.idle[n-1]
			set.idle = set.idle[:n-1]
			set.busy++
			if waited {
				s.noteWait(start)
			}
			s.mu.Unlock()
			return sb, nil
		}
		if set.busy < s.perOrg {
			// Counted before the wait for a place, so the set is not empty
			// and nothing drops it meanwhile.
			set.busy++
			if err := s.reserveLocked(ctx, &closing, &waited); err != nil {
				set.busy--
				s.dropEmptyLocked(key)
				s.broadcastLocked()
				s.mu.Unlock()
				return nil, err
			}
			if waited {
				s.noteWait(start)
			}
			s.mu.Unlock()
			sb, err := key.rt.newSandbox(ctx, entry)
			if err != nil {
				s.mu.Lock()
				set.busy--
				s.alive--
				s.dropEmptyLocked(key)
				s.broadcastLocked()
				s.mu.Unlock()
				return nil, err
			}
			return sb, nil
		}
		waited = true
		if err := s.wait(ctx); err != nil {
			s.mu.Unlock()
			return nil, err
		}
	}
}

// release hands sb back to key's set, or closes it when it failed, grew past
// its memory limit or its integration was updated meanwhile.
func (s *Sandboxes) release(key setKey, sb *sandbox, healthy bool) {
	keep := healthy && sb.mem.size() <= sandboxMaxMemory
	s.mu.Lock()
	set := s.sets[key]
	set.busy--
	if keep && set.entry == sb.entry {
		sb.lastUsed = time.Now()
		set.idle = append(set.idle, sb)
		s.startJanitorLocked()
		sb = nil
	} else {
		s.alive--
		s.dropEmptyLocked(key)
	}
	s.broadcastLocked()
	s.mu.Unlock()
	if sb != nil {
		sb.close()
	}
}

func (s *Sandboxes) dropEmptyLocked(key setKey) {
	if set := s.sets[key]; set != nil && set.busy == 0 && len(set.idle) == 0 {
		delete(s.sets, key)
	}
}

// acquireOne takes a place for a sandbox that serves one call only.
func (s *Sandboxes) acquireOne(ctx context.Context) error {
	start := time.Now()
	waited := false
	var closing []*sandbox
	defer func() { closeAll(closing) }()
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.reserveLocked(ctx, &closing, &waited); err != nil {
		return err
	}
	if waited {
		s.noteWait(start)
	}
	return nil
}

// releaseOne gives back the place of acquireOne.
func (s *Sandboxes) releaseOne() {
	s.mu.Lock()
	s.alive--
	s.broadcastLocked()
	s.mu.Unlock()
}

// startJanitorLocked starts the goroutine that drops idle sandboxes; it ends
// when no set is left.
func (s *Sandboxes) startJanitorLocked() {
	if s.janitor {
		return
	}
	s.janitor = true
	go s.runJanitor()
}

func (s *Sandboxes) runJanitor() {
	tick := time.NewTicker(s.idleTTL / 4)
	defer tick.Stop()
	for range tick.C {
		if !s.dropIdle(time.Now()) {
			return
		}
	}
}

// dropIdle closes the sandboxes idle for longer than idleTTL; it reports
// whether any set is left, and stops the janitor when none is.
func (s *Sandboxes) dropIdle(now time.Time) bool {
	var closing []*sandbox
	s.mu.Lock()
	for key, set := range s.sets {
		kept := set.idle[:0]
		for _, sb := range set.idle {
			if now.Sub(sb.lastUsed) > s.idleTTL {
				closing = append(closing, sb)
				s.alive--
			} else {
				kept = append(kept, sb)
			}
		}
		set.idle = kept
		s.dropEmptyLocked(key)
	}
	if len(closing) > 0 {
		s.broadcastLocked()
	}
	left := len(s.sets) > 0
	if !left {
		s.janitor = false
	}
	s.mu.Unlock()
	closeAll(closing)
	return left
}

func closeAll(sbs []*sandbox) {
	for _, sb := range sbs {
		sb.close()
	}
}

// newSandbox starts an instance of entry's module. It holds a reference on
// entry until it is closed.
func (rt *Runtime) newSandbox(ctx context.Context, entry *cacheEntry) (*sandbox, error) {
	mem := &memMeter{}
	rt.hold(entry)
	ictx := experimental.WithMemoryAllocator(ctx, mem)
	config := wazero.NewModuleConfig()
	var output []*outputLog
	if entry.capture {
		stdout, stderr := newOutputLog(ctx, entry.extID, "stdout"), newOutputLog(ctx, entry.extID, "stderr")
		config = config.WithStdout(stdout).WithStderr(stderr)
		output = []*outputLog{stdout, stderr}
	}
	plugin, err := entry.compiled.Instance(ictx, extism.PluginInstanceConfig{ModuleConfig: config})
	if err != nil {
		rt.release(entry)
		return nil, err
	}
	return &sandbox{plugin: plugin, entry: entry, rt: rt, mem: mem, output: output}, nil
}

func (sb *sandbox) close() {
	_ = sb.plugin.Close(context.Background()) // best effort: frees the instance
	for _, o := range sb.output {
		o.flush()
	}
	sb.rt.release(sb.entry)
}
