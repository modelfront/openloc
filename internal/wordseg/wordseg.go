// Package wordseg decides where words begin and end, for whole-word term
// matching and the glossary lookup, in every script.
//
// Chinese, Japanese, Thai, Lao, Khmer and Burmese are written without spaces
// between words. Next to a letter of those scripts, ICU4X's dictionary word
// segmenter decides: wordseg.wasm, a WebAssembly module with no imports, run
// here by wazero and in the editor by the browser, so both draw the same
// lines. Everywhere else a letter, digit or mark next to a match makes it part
// of a longer word. testdata/boundaries.json pins the rules for both sides.
package wordseg

import (
	"context"
	_ "embed"
	"errors"
	"sync"
	"time"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

//go:embed wordseg.wasm
var wasmModule []byte

var (
	loadOnce sync.Once
	loaded   *engine
	loadErr  error
)

// defaultEngine compiles the embedded module and runs its self-test, once.
func defaultEngine() (*engine, error) {
	loadOnce.Do(func() {
		loaded, loadErr = start(context.Background(), wasmModule, poolSize, memoryLimitPages)
	})
	return loaded, loadErr
}

// Init loads the segmenter and checks that it splits sample sentences
// correctly. The app server (`server` with no command) calls it at startup
// and refuses to start when it fails; its other commands, the docs-only
// server among them, never segment text. Without it, the first text that
// needs the segmenter loads it.
func Init() error {
	_, err := defaultEngine()
	return err
}

// loadError marks a failure to load the module, which is logged once rather
// than for every text.
type loadError struct{ err error }

func (e *loadError) Error() string { return e.err.Error() }
func (e *loadError) Unwrap() error { return e.err }

// segmentFolded is the source of word boundaries; tests replace it.
var segmentFolded = func(ctx context.Context, folded string) ([]int, error) {
	e, err := defaultEngine()
	if err != nil {
		return nil, &loadError{err}
	}
	return e.boundaries(ctx, folded, nil)
}

var loadFailureLogged sync.Once

// boundaries returns the segmenter's word boundaries of folded text
// (Fold(s).Text) as ascending byte offsets, 0 and the end included. ok is
// false when the segmenter failed, and when ctx ended before it ran: the
// character rule then decides for this text. A failure is logged and
// reported; an ended ctx is neither.
func boundaries(ctx context.Context, folded string) ([]int, bool) {
	b, err := segmentFolded(ctx, folded)
	if err == nil {
		return b, true
	}
	if ctx.Err() != nil {
		return nil, false
	}
	var le *loadError
	if errors.As(err, &le) {
		loadFailureLogged.Do(func() {
			logging.Error(ctx, le.err, "word segmenter failed to load: word boundaries next to Chinese, Japanese and Thai letters use the character rule",
				"wordseg-load-failed")
		})
		return nil, false
	}
	// The count is the text's length in bytes; the text itself is customer
	// content and stays out of the log and the notice.
	logging.Error(ctx, err, "word segmenter failed on one text: its word boundaries use the character rule",
		"wordseg-segment-failed", logging.Count(len(folded)))
	if failureNotices.allow() {
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class:     errtrack.ClassDependencyDegraded,
			Message:   "word segmenter failed: word boundaries next to Chinese, Japanese and Thai letters use the character rule",
			Subsystem: "wordseg",
			Event:     "segment-failed",
			Extra:     map[string]any{logging.KeyCount: len(folded)},
		})
	}
	return nil, false
}

// noticeInterval is the shortest time between two notices of a failing
// segmenter. A broken instance fails on every text that needs it; the log
// keeps each failure, and one notice a minute says that it goes on.
const noticeInterval = time.Minute

var failureNotices = &throttle{every: noticeInterval, now: time.Now}

// throttle allows one event per interval in the whole process.
type throttle struct {
	every time.Duration
	now   func() time.Time

	mu   sync.Mutex
	last time.Time // zero until the first event
}

func (t *throttle) allow() bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	now := t.now()
	if !t.last.IsZero() && now.Sub(t.last) < t.every {
		return false
	}
	t.last = now
	return true
}
