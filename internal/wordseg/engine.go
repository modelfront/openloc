package wordseg

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync/atomic"
	"unicode"
	"unicode/utf8"

	"github.com/tetratelabs/wazero"
	"github.com/tetratelabs/wazero/api"

	"openloc/internal/logging"
)

const (
	// poolSize bounds the module instances alive at once. Each holds about
	// 9 MiB (the dictionaries, and the Chinese supplement list it parses on
	// its first call) and a typical segment takes 10–30 µs, so a few serve
	// every concurrent request and worker.
	poolSize = 4
	// memoryLimitPages caps an instance's memory at 16 MiB of 64 KiB pages:
	// the module grows to about 9 MiB on its first call, and one chunk needs
	// well under 1 MiB more.
	memoryLimitPages = 256
	// chunkUnits is the most UTF-16 code units one call segments; longer text
	// is cut (chunkEnd). The browser counts in those units, so both sides cut
	// at the same place. 8,192 holds any sentence and a long paragraph whole.
	chunkUnits = 8192
	// minBuffer is an instance's smallest text-and-boundaries buffer, enough
	// for any chunk: 8,192 units of 3 UTF-8 bytes, and 4 bytes of output for
	// each byte and the end.
	minBuffer = 128 << 10
)

// engine runs wordseg.wasm: one compiled module, a bounded pool of instances.
type engine struct {
	rt    wazero.Runtime
	cm    wazero.CompiledModule
	slots chan struct{}  // one per call in flight; at most poolSize instances exist
	idle  chan *instance // instances waiting for a call
	live  atomic.Int32
}

// instance is one module instance with its scratch buffer. Only the call
// holding it uses it.
type instance struct {
	mod         api.Module
	mem         api.Memory
	alloc, free api.Function
	utf8        api.Function
	buf, bufCap uint32
	stack       []uint64
}

// exportSignatures are the functions the host calls, with their parameter
// and result counts (all i32).
var exportSignatures = map[string][2]int{
	"wordseg_alloc": {1, 1},
	"wordseg_free":  {2, 0},
	"wordseg_utf8":  {3, 1},
}

// newEngine compiles the module and checks its interface; instances are made
// on demand, up to size of them.
func newEngine(ctx context.Context, wasm []byte, size int, limitPages uint32) (*engine, error) {
	rt := wazero.NewRuntimeWithConfig(ctx, wazero.NewRuntimeConfig().WithMemoryLimitPages(limitPages))
	cm, err := rt.CompileModule(ctx, wasm)
	if err != nil {
		return nil, errors.Join(fmt.Errorf("compile wordseg.wasm: %w", err), rt.Close(ctx))
	}
	if err := checkInterface(cm); err != nil {
		return nil, errors.Join(err, rt.Close(ctx))
	}
	return &engine{rt: rt, cm: cm, slots: make(chan struct{}, size), idle: make(chan *instance, size)}, nil
}

func checkInterface(cm wazero.CompiledModule) error {
	if n := len(cm.ImportedFunctions()); n > 0 {
		return fmt.Errorf("wordseg.wasm imports %d functions, want none", n)
	}
	if _, ok := cm.ExportedMemories()["memory"]; !ok {
		return errors.New("wordseg.wasm exports no memory")
	}
	fns := cm.ExportedFunctions()
	for name, sig := range exportSignatures {
		fn, ok := fns[name]
		if !ok {
			return fmt.Errorf("wordseg.wasm does not export %s", name)
		}
		params, results := fn.ParamTypes(), fn.ResultTypes()
		if len(params) != sig[0] || len(results) != sig[1] ||
			slices.ContainsFunc(params, notI32) || slices.ContainsFunc(results, notI32) {
			return fmt.Errorf("wordseg.wasm export %s has an unexpected signature", name)
		}
	}
	return nil
}

func notI32(t api.ValueType) bool { return t != api.ValueTypeI32 }

// start makes an engine and runs the self-test on it.
func start(ctx context.Context, wasm []byte, size int, limitPages uint32) (*engine, error) {
	e, err := newEngine(ctx, wasm, size, limitPages)
	if err != nil {
		return nil, err
	}
	if err := e.selfTest(ctx); err != nil {
		return nil, errors.Join(err, e.close(ctx))
	}
	return e, nil
}

// selfTestSamples are sentences whose word must come out whole.
var selfTestSamples = []struct{ text, word string }{
	{"新しいウィンドウを開く", "ウィンドウ"},
	{"เปิดคอมพิวเตอร์ของคุณ", "คอมพิวเตอร์"},
}

func (e *engine) selfTest(ctx context.Context) error {
	for i, s := range selfTestSamples {
		b, err := e.boundaries(ctx, s.text, nil)
		if err != nil {
			return fmt.Errorf("word segmenter self-test: %w", err)
		}
		start := strings.Index(s.text, s.word)
		end := start + len(s.word)
		inside := slices.ContainsFunc(b, func(x int) bool { return start < x && x < end })
		if !slices.Contains(b, start) || !slices.Contains(b, end) || inside {
			return fmt.Errorf("word segmenter self-test: sample %d cut at %v, want %s whole", i, b, s.word)
		}
	}
	return nil
}

func (e *engine) close(ctx context.Context) error { return e.rt.Close(ctx) }

// instances is how many instances are alive.
func (e *engine) instances() int { return int(e.live.Load()) }

// boundaries appends the word boundaries of text to dst: ascending byte
// offsets, 0 and len(text) included. Text longer than chunkUnits is
// segmented in chunks, each with an instance taken from the pool and given
// back, so a long text never holds one while other calls wait. Waiting for an
// instance ends with ctx.
func (e *engine) boundaries(ctx context.Context, text string, dst []int) ([]int, error) {
	if text == "" {
		return append(dst, 0), nil
	}
	for from := 0; from < len(text); {
		to := chunkEnd(text, from)
		in, err := e.acquire(ctx)
		if err != nil {
			return dst, err
		}
		if dst, err = in.appendBoundaries(ctx, dst, text[from:to], from); err != nil {
			e.discard(ctx, in)
			return dst, err
		}
		e.release(in)
		from = to
	}
	return dst, nil
}

// acquire takes a slot, then an idle instance or a new one. It gives up when
// ctx ends first.
func (e *engine) acquire(ctx context.Context) (*instance, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	select {
	case e.slots <- struct{}{}:
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	select {
	case in := <-e.idle:
		return in, nil
	default:
	}
	in, err := e.instantiate(ctx)
	if err != nil {
		<-e.slots
		return nil, err
	}
	return in, nil
}

// release gives an instance back to the pool after a successful call.
func (e *engine) release(in *instance) {
	e.idle <- in
	<-e.slots
}

// discard closes an instance a call failed on: its memory may be broken.
func (e *engine) discard(ctx context.Context, in *instance) {
	e.live.Add(-1)
	if err := in.mod.Close(ctx); err != nil {
		logging.Warn(ctx, err, "closing a failed word segmenter instance failed", "wordseg-instance-close-failed")
	}
	<-e.slots
}

func (e *engine) instantiate(ctx context.Context) (*instance, error) {
	// An empty name lets the module be instantiated more than once.
	mod, err := e.rt.InstantiateModule(ctx, e.cm, wazero.NewModuleConfig().WithName(""))
	if err != nil {
		return nil, fmt.Errorf("instantiate wordseg.wasm: %w", err)
	}
	e.live.Add(1)
	return &instance{
		mod:   mod,
		mem:   mod.Memory(),
		alloc: mod.ExportedFunction("wordseg_alloc"),
		free:  mod.ExportedFunction("wordseg_free"),
		utf8:  mod.ExportedFunction("wordseg_utf8"),
		stack: make([]uint64, 3),
	}, nil
}

// appendBoundaries segments one chunk and appends its boundaries, shifted by
// offset, to dst. A chunk after the first one skips its 0: the chunk before
// already ended there.
func (in *instance) appendBoundaries(ctx context.Context, dst []int, chunk string, offset int) ([]int, error) {
	n := uint32(len(chunk))
	outOff := (n + 7) &^ 7
	if err := in.ensure(ctx, outOff+(n+1)*4); err != nil {
		return dst, err
	}
	if !in.mem.WriteString(in.buf, chunk) {
		return dst, errors.New("wordseg: write text: out of range")
	}
	in.stack[0], in.stack[1], in.stack[2] = uint64(in.buf), uint64(n), uint64(in.buf+outOff)
	if err := in.utf8.CallWithStack(ctx, in.stack); err != nil {
		return dst, fmt.Errorf("wordseg_utf8: %w", err)
	}
	count := uint32(in.stack[0])
	if count == 0 || count > n+1 {
		return dst, fmt.Errorf("wordseg_utf8: %d boundaries for %d bytes", count, n)
	}
	raw, ok := in.mem.Read(in.buf+outOff, count*4)
	if !ok {
		return dst, errors.New("wordseg: read boundaries: out of range")
	}
	last := -1
	for i := range count {
		b := int(binary.LittleEndian.Uint32(raw[i*4:]))
		if b <= last || b > int(n) || (i == 0 && b != 0) {
			return dst, fmt.Errorf("wordseg_utf8: boundary %d after %d in %d bytes", b, last, n)
		}
		last = b
		if b > 0 || offset == 0 {
			dst = append(dst, offset+b)
		}
	}
	if last != int(n) {
		return dst, fmt.Errorf("wordseg_utf8: last boundary %d, want %d", last, n)
	}
	return dst, nil
}

// ensure makes the scratch buffer at least need bytes long.
func (in *instance) ensure(ctx context.Context, need uint32) error {
	if need <= in.bufCap {
		return nil
	}
	if in.buf != 0 {
		if _, err := in.free.Call(ctx, uint64(in.buf), uint64(in.bufCap)); err != nil {
			return fmt.Errorf("wordseg_free: %w", err)
		}
		in.buf, in.bufCap = 0, 0
	}
	size := max(need, minBuffer)
	res, err := in.alloc.Call(ctx, uint64(size))
	if err != nil {
		return fmt.Errorf("wordseg_alloc: %w", err)
	}
	if res[0] == 0 {
		return fmt.Errorf("wordseg_alloc: no memory for %d bytes", size)
	}
	in.buf, in.bufCap = uint32(res[0]), size
	return nil
}

// chunkEnd returns where the chunk that starts at byte from ends: right after
// the last whitespace or 。 among its next chunkUnits UTF-16 code units, else
// where those units end, before a character that would not fit whole. Text
// that fits stays whole. Whitespace and 。 end every dictionary run, so the
// cut moves no boundary next to a no-space letter. The browser cuts the same
// way; testdata/boundaries.json (chunk, long) pins the cut for both.
func chunkEnd(text string, from int) int {
	if len(text)-from <= chunkUnits { // a UTF-16 unit takes at least one UTF-8 byte
		return len(text)
	}
	cut, i, units := -1, from, 0
	for i < len(text) {
		r, size := utf8.DecodeRuneInString(text[i:])
		w := 1
		if r > 0xFFFF {
			w = 2 // a surrogate pair
		}
		if units+w > chunkUnits {
			break
		}
		units, i = units+w, i+size
		if isChunkCut(r) {
			cut = i
		}
	}
	switch {
	case i >= len(text):
		return len(text)
	case cut >= 0:
		return cut
	default:
		return i
	}
}

// isChunkCut reports what JavaScript's \s matches (Unicode Zs, tab, line
// breaks, vertical tab, form feed, U+FEFF), and 。.
func isChunkCut(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', 0x2028, 0x2029, 0xFEFF, '。':
		return true
	}
	return unicode.Is(unicode.Zs, r)
}
