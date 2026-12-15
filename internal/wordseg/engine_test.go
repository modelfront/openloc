package wordseg

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"runtime"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/tetratelabs/wazero"

	"openloc/internal/errtrack"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/logging"
)

// captureLogs routes the process logger into a buffer, as JSON lines, until
// the test ends. (testutil.CaptureLogs would be an import cycle here.)
func captureLogs(t *testing.T) *bytes.Buffer {
	t.Helper()
	var buf bytes.Buffer
	prev := logging.L()
	logging.Init(logging.Options{ECS: true, Writer: &buf, Level: slog.LevelDebug})
	t.Cleanup(func() { logging.SetLogger(prev) })
	return &buf
}

func errorRecords(t *testing.T, buf *bytes.Buffer) []map[string]any {
	t.Helper()
	var out []map[string]any
	for _, line := range strings.Split(strings.TrimSpace(buf.String()), "\n") {
		if line == "" {
			continue
		}
		var rec map[string]any
		if err := json.Unmarshal([]byte(line), &rec); err != nil {
			t.Fatalf("log line is not JSON: %q", line)
		}
		if rec[logging.KeyLogLevel] == "error" {
			out = append(out, rec)
		}
	}
	return out
}

// swapSegmenter replaces the source of word boundaries until the test ends.
func swapSegmenter(t *testing.T, f func(ctx context.Context, folded string) ([]int, error)) {
	t.Helper()
	prev := segmentFolded
	segmentFolded = f
	t.Cleanup(func() { segmentFolded = prev })
}

// moduleMinPages is the memory the module starts with: an engine limited to
// it has no room to allocate anything.
func moduleMinPages(t *testing.T) uint32 {
	t.Helper()
	ctx := context.Background()
	rt := wazero.NewRuntime(ctx)
	defer rt.Close(ctx)
	cm, err := rt.CompileModule(ctx, wasmModule)
	if err != nil {
		t.Fatal(err)
	}
	mem, ok := cm.ExportedMemories()["memory"]
	if !ok {
		t.Fatal("wordseg.wasm exports no memory")
	}
	return mem.Min()
}

func TestInit_EmbeddedModulePassesItsSelfTest(t *testing.T) {
	if err := Init(); err != nil {
		t.Fatalf("Init: %v", err)
	}
}

// Init's path (compile, check the exports, segment the self-test samples)
// refuses a module that cannot do the job, so the server never starts with one.
func TestStart_RefusesABrokenModule(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		wasm  []byte
		limit uint32
	}{
		"not wasm":         {[]byte("this is not a wasm module"), memoryLimitPages},
		"truncated":        {wasmModule[:len(wasmModule)/2], memoryLimitPages},
		"no exports":       {[]byte("\x00asm\x01\x00\x00\x00"), memoryLimitPages},
		"no memory to use": {wasmModule, moduleMinPages(t)},
	} {
		e, err := start(ctx, c.wasm, 1, c.limit)
		if err == nil {
			t.Errorf("%s: start succeeded, want an error", name)
			if e != nil {
				if cerr := e.close(ctx); cerr != nil {
					t.Error(cerr)
				}
			}
		}
	}
}

// startEngine starts an engine of size instances, closed when the test ends.
func startEngine(t *testing.T, size int) *engine {
	t.Helper()
	ctx := context.Background()
	e, err := start(ctx, wasmModule, size, memoryLimitPages)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := e.close(ctx); err != nil {
			t.Error(err)
		}
	})
	return e
}

func TestPool_ConcurrentCallsShareABoundedPool(t *testing.T) {
	ctx := context.Background()
	const size = 2
	e := startEngine(t, size)
	var err error
	texts := []string{
		"新しいウィンドウを開く",
		"เปิดคอมพิวเตอร์ของคุณ",
		"调用api获取用户数据。",
		strings.Repeat("患者は医師の指示に従って薬を服用する。", 40),
	}
	want := make([][]int, len(texts))
	for i, text := range texts {
		if want[i], err = e.boundaries(ctx, text, nil); err != nil {
			t.Fatal(err)
		}
	}

	var wg sync.WaitGroup
	var failures atomic.Int32
	for g := range 16 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range 40 {
				k := (g + i) % len(texts)
				got, err := e.boundaries(ctx, texts[k], nil)
				if err != nil || !slices.Equal(got, want[k]) {
					if failures.Add(1) == 1 {
						t.Errorf("goroutine %d call %d: text %d gave %v, %v", g, i, k, got, err)
					}
					return
				}
			}
		}()
	}
	wg.Wait()
	if n := e.instances(); n < 1 || n > size {
		t.Errorf("%d instances after 640 concurrent calls, want 1 to %d", n, size)
	}
}

// Several MB without a space or 。 is cut into chunks and never fails.
func TestHugeInputWithoutSpacesIsSegmented(t *testing.T) {
	logs := captureLogs(t)
	const unit = "新しいウィンドウを開く"
	n := (3 << 20) / len(unit)
	text := strings.Repeat(unit, n)
	if got := CountWordOccurrences(t.Context(), text, "ウィンドウ"); got != n {
		t.Errorf("%d whole-word ウィンドウ in %d MB, want %d", got, len(text)>>20, n)
	}
	if recs := errorRecords(t, logs); len(recs) > 0 {
		t.Errorf("the segmenter failed on a huge input: %v", recs[0])
	}
}

// The cut: after the last whitespace or 。 among the next chunkUnits UTF-16
// code units, else where those units end, never inside a surrogate pair. The
// shared fixture (TestFixture_Chunk, TestFixture_Long) pins it for Go and TS
// alike; these cases add byte offsets and a chunk that starts mid-text.
func TestChunkEnd(t *testing.T) {
	han := func(n int) string { return strings.Repeat("漢", n) } // one unit, three bytes
	const n = chunkUnits
	cases := []struct {
		name string
		text string
		from int
		want int
	}{
		{"short text is one chunk", han(10), 0, 30},
		{"exactly chunkUnits is one chunk", han(n), 0, 3 * n},
		{"no cut character", han(n + 500), 0, 3 * n},
		{"after the last 。", han(5000) + "。" + han(500) + "。" + han(5000), 0, 3 * 5502},
		{"after the last space", han(5000) + " " + han(5000), 0, 3*5000 + 1},
		{"after a newline", han(100) + "\n" + han(n), 0, 3*100 + 1},
		{"after a line separator", han(100) + "\u2028" + han(n), 0, 3 * 101},
		{"after an ideographic space", han(100) + "\u3000" + han(n), 0, 3 * 101},
		{"a cut character past the window does not count", han(n) + " " + han(10), 0, 3 * n},
		{"a surrogate pair is never split", han(n-1) + "𠀋" + han(10), 0, 3 * (n - 1)},
		{"a surrogate pair counts two units", "𠀋" + han(n), 0, 4 + 3*(n-2)},
		{"from the middle", han(10) + han(n+10), 30, 30 + 3*n},
		{"the rest is shorter than chunkUnits", han(n + 10), 3 * n, 3 * (n + 10)},
	}
	for _, c := range cases {
		if got := chunkEnd(c.text, c.from); got != c.want {
			t.Errorf("%s: chunkEnd = %d, want %d", c.name, got, c.want)
		}
	}
}

// A segmenter failure at run time is logged without the text, and that call
// falls back to the character rule: a no-space letter counts as a letter.
func TestSegmenterFailure_FallsBackToTheCharacterRuleAndLogs(t *testing.T) {
	ctx := context.Background()
	broken, err := newEngine(ctx, wasmModule, 1, moduleMinPages(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := broken.close(ctx); err != nil {
			t.Error(err)
		}
	})
	swapSegmenter(t, func(ctx context.Context, folded string) ([]int, error) {
		return broken.boundaries(ctx, folded, nil)
	})
	logs := captureLogs(t)

	if got := CountWordOccurrences(t.Context(), "新しい窓を開く", "窓"); got != 0 {
		t.Errorf("窓 between kana: %d occurrences, want 0 under the character rule", got)
	}
	if got := CountWordOccurrences(t.Context(), "「設定」を開いて", "設定"); got != 1 {
		t.Errorf("設定 between brackets: %d occurrences, want 1 under the character rule", got)
	}
	recs := errorRecords(t, logs)
	if len(recs) != 2 {
		t.Fatalf("%d error records, want one per failed text: %s", len(recs), logs.String())
	}
	for _, rec := range recs {
		if rec[logging.KeyEventAction] != "wordseg-segment-failed" {
			t.Errorf("event.action = %v, want wordseg-segment-failed", rec[logging.KeyEventAction])
		}
	}
	for _, text := range []string{"窓", "設定"} {
		if strings.Contains(logs.String(), text) {
			t.Errorf("the log carries segment text %q: %s", text, logs.String())
		}
	}
}

// Pure Latin (and Korean) text never reaches the WASM; text with a no-space
// letter reaches it once, however many terms are looked for in it.
func TestSegmenterRunsOnlyForNoSpaceText(t *testing.T) {
	var calls []string
	real := segmentFolded
	swapSegmenter(t, func(ctx context.Context, folded string) ([]int, error) {
		calls = append(calls, folded)
		return real(ctx, folded)
	})

	for _, text := range []string{"Click the table.", "Das ist schön, İSTANBUL, ½ cup", "윈도우를 여세요"} {
		CountWordOccurrences(t.Context(), text, "table")
		FindWholeWords(t.Context(), text, "schön")
		Tokens(t.Context(), text)
		Prepare(t.Context(), text).Count("cup")
	}
	if len(calls) != 0 {
		t.Fatalf("the segmenter ran for text with no no-space letter: %q", calls)
	}

	p := Prepare(t.Context(), "ここをクリックして新しいウィンドウを開く")
	for _, term := range []string{"ウィンドウ", "新しい", "窓", "クリック"} {
		p.Count(term)
	}
	if len(calls) != 1 {
		t.Errorf("the segmenter ran %d times for one prepared text, want 1", len(calls))
	}
}

// waitFor fails the test when done is not closed within a few seconds.
func waitFor(t *testing.T, done <-chan struct{}, what string) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatalf("%s: still waiting after 5s", what)
	}
}

// A caller whose ctx ends while every instance is busy stops waiting at once,
// and its text falls back to the character rule without a log or a notice.
func TestPool_AnEndedContextStopsWaitingForABusyPool(t *testing.T) {
	e := startEngine(t, 1)
	e.slots <- struct{}{} // every instance busy
	t.Cleanup(func() { <-e.slots })

	cancelled, cancel := context.WithCancel(context.Background())
	cancel()
	timedOut, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	for name, ctx := range map[string]context.Context{"cancelled": cancelled, "deadline": timedOut} {
		done := make(chan struct{})
		var err error
		go func() {
			defer close(done)
			_, err = e.boundaries(ctx, "新しいウィンドウを開く", nil)
		}()
		waitFor(t, done, name+" ctx with every instance busy")
		if !errors.Is(err, ctx.Err()) {
			t.Errorf("%s: err = %v, want %v", name, err, ctx.Err())
		}
	}

	swapSegmenter(t, func(ctx context.Context, folded string) ([]int, error) { return e.boundaries(ctx, folded, nil) })
	logs := captureLogs(t)
	rec := errtracktest.Install(t)
	done := make(chan struct{})
	var n int
	go func() {
		defer close(done)
		n = CountWordOccurrences(cancelled, "「設定」を開いて", "設定")
	}()
	waitFor(t, done, "CountWordOccurrences with a cancelled ctx")
	if n != 1 {
		t.Errorf("設定 between brackets: %d occurrences, want 1 under the character rule", n)
	}
	if recs := errorRecords(t, logs); len(recs) > 0 {
		t.Errorf("an ended ctx logged an error: %v", recs[0])
	}
	if rec.Len() > 0 {
		t.Errorf("an ended ctx sent %d notices", rec.Len())
	}
}

// A long text takes the instance chunk by chunk: a short call that comes
// while it runs is served between two of its chunks, not after its end.
func TestPool_ALongTextTakesTheInstancePerChunk(t *testing.T) {
	e := startEngine(t, 1)
	ctx := context.Background()
	long := strings.Repeat("新しいウィンドウを開く", 100_000) // about 130 chunks
	longDone := make(chan struct{})
	go func() {
		defer close(longDone)
		if _, err := e.boundaries(ctx, long, nil); err != nil {
			t.Error(err)
		}
	}()
	deadline := time.Now().Add(5 * time.Second)
	for len(e.slots) == 0 {
		if time.Now().After(deadline) {
			t.Fatal("the long text never took the instance")
		}
		runtime.Gosched()
	}

	shortDone := make(chan struct{})
	go func() {
		defer close(shortDone)
		if _, err := e.boundaries(ctx, "ウィンドウを開く", nil); err != nil {
			t.Error(err)
		}
	}()
	waitFor(t, shortDone, "a short text behind a long one")
	select {
	case <-longDone:
		t.Error("the short text waited for the whole long text")
	default:
	}
	waitFor(t, longDone, "the long text")
}

// A failing segmenter sends one notice, with the text's length and never the
// text, however many texts fail; the next one comes a minute later.
func TestSegmenterFailure_SendsOneNoticeAMinuteWithoutText(t *testing.T) {
	ctx := context.Background()
	broken, err := newEngine(ctx, wasmModule, 1, moduleMinPages(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if err := broken.close(ctx); err != nil {
			t.Error(err)
		}
	})
	swapSegmenter(t, func(ctx context.Context, folded string) ([]int, error) {
		return broken.boundaries(ctx, folded, nil)
	})
	now := time.Date(2026, 1, 1, 12, 0, 0, 0, time.UTC)
	prev := failureNotices
	failureNotices = &throttle{every: noticeInterval, now: func() time.Time { return now }}
	t.Cleanup(func() { failureNotices = prev })
	rec := errtracktest.Install(t)

	texts := []string{"新しい窓を開く", "窓を閉じる", "窓口に行ってください"}
	logs := captureLogs(t)
	for _, text := range texts[:2] {
		CountWordOccurrences(ctx, text, "窓")
	}
	if recs := errorRecords(t, logs); len(recs) != 2 {
		t.Fatalf("%d error records, want one per failed text", len(recs))
	}
	notice := rec.One(t)
	if notice.ErrorClass != errtrack.ClassDependencyDegraded {
		t.Errorf("ErrorClass = %q, want %q", notice.ErrorClass, errtrack.ClassDependencyDegraded)
	}
	if got, want := notice.Context[logging.KeyCount], len(Fold(texts[0]).Text); got != want {
		t.Errorf("notice context %s = %v, want the text length %d", logging.KeyCount, got, want)
	}
	raw, err := json.Marshal(notice)
	if err != nil {
		t.Fatal(err)
	}
	for _, text := range texts {
		if strings.Contains(string(raw), text) || strings.Contains(string(raw), "窓") {
			t.Errorf("the notice carries segment text: %s", raw)
		}
	}

	now = now.Add(noticeInterval)
	CountWordOccurrences(ctx, texts[2], "窓")
	if rec.Len() != 2 {
		t.Errorf("a failure a minute later: %d notices in all, want 2", rec.Len())
	}
}
