package pipeline

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt"
)

// overlapStub answers MT calls and records how many were in flight at once.
// No call answers before need calls are in flight at the same time, so a test
// knows exactly which calls were sent before any answered; if they never are
// within overlapWait, the call fails, so a dispatcher that stops sending in
// parallel fails the test fast. With aloneAfter set, a call instead answers
// once that long passes without the others: a test of an engine that sends one
// call at a time needs it. linger keeps every call open that long after the
// release, so calls a dispatcher sends in one go are all seen in flight
// together.
type overlapStub struct {
	need        int
	aloneAfter  time.Duration
	linger      time.Duration
	mu          sync.Mutex
	calls       int
	inFlight    int
	maxInFlight int
	overlap     chan struct{}
	once        sync.Once
}

// overlapWait is far above any scheduling delay; reaching it means the calls
// were never sent together.
const overlapWait = 10 * time.Second

func newOverlapStub(need int) *overlapStub {
	return &overlapStub{need: need, overlap: make(chan struct{})}
}

func (s *overlapStub) translate(_ context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	s.mu.Lock()
	s.calls++
	s.inFlight++
	s.maxInFlight = max(s.maxInFlight, s.inFlight)
	if s.inFlight >= s.need {
		s.once.Do(func() { close(s.overlap) })
	}
	s.mu.Unlock()
	if s.aloneAfter == 0 {
		select {
		case <-s.overlap:
		case <-time.After(overlapWait):
			s.mu.Lock()
			n := s.maxInFlight
			s.inFlight--
			s.mu.Unlock()
			return nil, fmt.Errorf("only %d of %d calls were ever in flight together", n, s.need)
		}
	} else {
		select {
		case <-s.overlap:
		case <-time.After(s.aloneAfter):
		}
	}
	time.Sleep(s.linger)
	s.mu.Lock()
	s.inFlight--
	s.mu.Unlock()
	out := make([]mt.TranslateResult, len(req.Texts))
	for i, t := range req.Texts {
		out[i] = mt.TranslateResult{Text: "de: " + t}
	}
	return out, nil
}

// classicStub is a non-AI engine on the same stub.
type classicStub struct{ s *overlapStub }

func (c classicStub) Name() string { return "classic" }
func (c classicStub) Translate(ctx context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	return c.s.translate(ctx, req)
}

func untranslatedRows(n int) []db.ListUntranslatedByFileRow {
	rows := make([]db.ListUntranslatedByFileRow, n)
	for i := range rows {
		rows[i] = db.ListUntranslatedByFileRow{
			ID: int64(100 + i), SegmentID: int64(i + 1), TargetLanguage: "de",
			SourceText: fmt.Sprintf("Sentence %d", i),
		}
	}
	return rows
}

// An AI engine's chunks are independent provider requests, so a large file
// sends several at once instead of waiting for each in turn. Every segment is
// still saved, and progress only climbs.
func TestTranslateFile_AIEngineChunksRunInParallel(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = untranslatedRows(3*mtChunkSize + 5)

	stub := newOverlapStub(2)
	engine := mt.LLMEngine{EngineName: "ai:test", Fn: stub.translate}
	var mu sync.Mutex
	var progress []int
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	if _, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", func(phase string, done, _ int) {
		if phase == "mt" {
			mu.Lock()
			progress = append(progress, done)
			mu.Unlock()
		}
	}, FullPipeline); err != nil {
		t.Fatal(err)
	}

	if stub.maxInFlight < 2 {
		t.Errorf("at most %d AI chunk in flight, want several at once", stub.maxInFlight)
	}
	if stub.maxInFlight > mtLLMMaxInFlight {
		t.Errorf("%d AI chunks in flight, want at most %d", stub.maxInFlight, mtLLMMaxInFlight)
	}
	if n := len(mq.updateMTCalls); n != 3*mtChunkSize+5 {
		t.Errorf("%d segments saved, want all %d", n, 3*mtChunkSize+5)
	}
	for i := 1; i < len(progress); i++ {
		if progress[i] <= progress[i-1] {
			t.Errorf("progress went %v, want it to climb", progress)
			break
		}
	}
	if len(progress) == 0 || progress[len(progress)-1] != 3*mtChunkSize+5 {
		t.Errorf("progress ended at %v, want %d", progress, 3*mtChunkSize+5)
	}
}

// The number of AI chunks in flight is capped: with more chunks than the
// limit and every call held until the limit is reached, exactly the limit run
// at once.
func TestTranslateFile_AIEngineChunksAreCapped(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	n := (2*mtLLMMaxInFlight + 1) * mtChunkSize
	mq.untranslated[1] = untranslatedRows(n)

	stub := newOverlapStub(mtLLMMaxInFlight)
	stub.linger = 100 * time.Millisecond
	engine := mt.LLMEngine{EngineName: "ai:test", Fn: stub.translate}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	if _, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline); err != nil {
		t.Fatal(err)
	}
	if stub.maxInFlight != mtLLMMaxInFlight {
		t.Errorf("%d AI chunks in flight at most, want exactly the limit %d", stub.maxInFlight, mtLLMMaxInFlight)
	}
	if got := len(mq.updateMTCalls); got != n {
		t.Errorf("%d segments saved, want all %d", got, n)
	}
}

// A cancel during a parallel run sends no new chunk and ends with the
// cancellation. The cancel lands when the first chunk reports progress, while
// the other chunks of the first wave are already out.
func TestTranslateFile_AIEngineCancelSendsNoNewChunk(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = untranslatedRows((2*mtLLMMaxInFlight + 1) * mtChunkSize)

	stub := newOverlapStub(mtLLMMaxInFlight)
	engine := mt.LLMEngine{EngineName: "ai:test", Fn: stub.translate}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	_, err := svc.TranslateFile(ctx, int64(1), 1, "en", "de", func(phase string, _, _ int) {
		if phase == "mt" {
			cancel()
		}
	}, FullPipeline)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want the cancellation", err)
	}
	if stub.calls != mtLLMMaxInFlight {
		t.Errorf("%d chunks sent, want only the first %d, none after the cancel", stub.calls, mtLLMMaxInFlight)
	}
}

// A panic while sending a chunk ends the run with an error instead of taking
// the whole process down: the chunk runs in its own goroutine, out of reach of
// the job handler's recovery.
func TestTranslateFile_ChunkPanicFailsTheRun(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = untranslatedRows(2 * mtChunkSize)

	engine := mt.LLMEngine{EngineName: "ai:test", Fn: func(context.Context, mt.TranslateRequest) ([]mt.TranslateResult, error) {
		panic("renderer broke")
	}}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	_, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline)
	if err == nil || !strings.Contains(err.Error(), "renderer broke") {
		t.Fatalf("err = %v, want the panic reported as the run's error", err)
	}
}

// A chunk that fails stops the run with an error, but the chunks already in
// flight beside it were paid for and are still saved.
func TestTranslateFile_AIChunkFailureKeepsTheOthers(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	// 4 chunks, all in flight before any answers: the limit is at least 4,
	// and the stub holds every call until the fourth is sent. A failure stops
	// chunks not yet sent, so with fewer held the last chunk may never go out.
	if mtLLMMaxInFlight < 4 {
		t.Fatalf("the limit is %d; this test needs 4 chunks in flight at once", mtLLMMaxInFlight)
	}
	mq.untranslated[1] = untranslatedRows(3*mtChunkSize + 5)

	stub := newOverlapStub(4)
	engine := mt.LLMEngine{EngineName: "ai:test", Fn: func(ctx context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
		out, err := stub.translate(ctx, req)
		if req.Texts[0] == "Sentence 30" {
			return nil, errors.New("provider down")
		}
		return out, err
	}}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	_, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline)
	if err == nil || !strings.Contains(err.Error(), "provider down") {
		t.Fatalf("err = %v, want the second chunk's failure", err)
	}
	if n := len(mq.updateMTCalls); n != 2*mtChunkSize+5 {
		t.Errorf("%d segments saved, want the %d of the three chunks that answered", n, 2*mtChunkSize+5)
	}
}

// A classic engine keeps one chunk at a time: it may work through a batch
// one segment at a time, and hosted engines have their own rate limits.
func TestTranslateFile_ClassicEngineChunksRunOneAtATime(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	mq.untranslated[1] = untranslatedRows(3*mtChunkSize + 5)

	stub := newOverlapStub(2)
	stub.aloneAfter = 300 * time.Millisecond
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(classicStub{s: stub}))
	if _, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, FullPipeline); err != nil {
		t.Fatal(err)
	}
	if stub.maxInFlight != 1 {
		t.Errorf("%d classic chunks in flight, want 1", stub.maxInFlight)
	}
	if n := len(mq.updateMTCalls); n != 3*mtChunkSize+5 {
		t.Errorf("%d segments saved, want all %d", n, 3*mtChunkSize+5)
	}
}
