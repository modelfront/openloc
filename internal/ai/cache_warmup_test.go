package ai

import (
	"context"
	"fmt"
	"runtime"
	"sync"
	"testing"
	"time"

	"openloc/internal/extension"
	"openloc/internal/segmentprompt"
	"openloc/pkg/extsdk"
)

// errBadRequest is a vendor refusing a request.
var errBadRequest = &extension.CallError{Kind: extsdk.ErrorProvider, VendorStatus: 400, Msg: "bad"}

// concurrencyStub answers the batch contract and records how many requests
// were in flight when each one arrived. A request is held until a second one
// is in flight, or until holdAlone passes: requests sent together are then
// certain to overlap, whatever the scheduler does, and a request sent alone
// still gets its reply.
type concurrencyStub struct {
	mu       sync.Mutex
	inFlight int
	// arrivals[i] is the in-flight count request i saw on arrival, itself
	// excluded: 0 means it went alone.
	arrivals    []int
	overlap     chan struct{}
	overlapOnce sync.Once
}

// holdAlone is how long a request waits for company. Requests sent together
// reach the stub within milliseconds, far inside it.
const holdAlone = 300 * time.Millisecond

func (s *concurrencyStub) engines(t *testing.T) *fakeEngines {
	t.Helper()
	s.overlap = make(chan struct{})
	return answering(t, func(segs []reqSegment, in extsdk.CompleteRequest) string {
		s.mu.Lock()
		s.arrivals = append(s.arrivals, s.inFlight)
		s.inFlight++
		if s.inFlight == 2 {
			s.overlapOnce.Do(func() { close(s.overlap) })
		}
		s.mu.Unlock()
		select {
		case <-s.overlap:
		case <-time.After(holdAlone):
		}
		s.mu.Lock()
		s.inFlight--
		s.mu.Unlock()
		return targetsX(segs, in)
	})
}

// rowsFor is one short row per context segment, with the segment's id.
func rowsFor(segs []ContextSegment) []TranslateInput {
	rows := make([]TranslateInput, len(segs))
	for i, s := range segs {
		rows[i] = TranslateInput{ID: s.ID, Text: "short"}
	}
	return rows
}

func translateRows(n int) []TranslateInput {
	rows := make([]TranslateInput, n)
	for i := range rows {
		rows[i] = TranslateInput{ID: fmt.Sprint(i), Text: fmt.Sprintf("src %d", i)}
	}
	return rows
}

// In whole-file mode the first request of a run goes alone: the provider
// writes the cached prefix once, and every later request reads it instead of
// writing it again. The rest still run in parallel.
func TestTranslateBatch_WholeFileWarmsTheCacheWithOneRequest(t *testing.T) {
	stub := &concurrencyStub{}
	fe := stub.engines(t)

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(30))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, translateRows(30)); err != nil {
		t.Fatal(err)
	}
	if len(stub.arrivals) != 3 {
		t.Fatalf("want 3 requests for 30 segments, got %d", len(stub.arrivals))
	}
	if stub.arrivals[0] != 0 || stub.arrivals[1] != 0 {
		t.Errorf("the first request must finish before any other starts; in flight on arrival: %v", stub.arrivals)
	}
	if stub.arrivals[2] == 0 {
		t.Errorf("after the first request the rest run in parallel; in flight on arrival: %v", stub.arrivals)
	}
}

// The warm-up is per run, not per call: a second call on the same document
// (the pipeline's next chunk, or a parallel chunk of an AI step) does not
// send its first request alone again.
func TestTranslateBatch_WholeFileWarmsOncePerRun(t *testing.T) {
	stub := &concurrencyStub{}
	fe := stub.engines(t)

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(20))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	tr := newTestClient(fe)
	if _, err := tr.TranslateBatch(context.Background(), cfg, translateRows(10)); err != nil {
		t.Fatal(err)
	}
	stub.arrivals = nil
	if _, err := tr.TranslateBatch(context.Background(), cfg, translateRows(20)); err != nil {
		t.Fatal(err)
	}
	if len(stub.arrivals) != 2 || stub.arrivals[1] == 0 {
		t.Errorf("an already warm run sends its batches in parallel; in flight on arrival: %v", stub.arrivals)
	}
}

// Two calls of one run that start together, like an AI step's parallel
// chunks: the second call's request waits until the first call's warm-up
// request is over, so the cache is written once.
func TestTranslateBatch_ParallelCallsWaitForTheWarmUp(t *testing.T) {
	stub := &concurrencyStub{}
	fe := stub.engines(t)

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(20))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	tr := newTestClient(fe)
	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			_, errs[i] = tr.TranslateBatch(context.Background(), cfg, translateRows(10))
		}(i)
	}
	wg.Wait()
	for _, err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if len(stub.arrivals) != 2 || stub.arrivals[0] != 0 || stub.arrivals[1] != 0 {
		t.Errorf("the second call must wait for the warm-up request; in flight on arrival: %v", stub.arrivals)
	}
}

// Nearby segments change per batch and are never cached, so nothing waits.
func TestTranslateBatch_NeighborsDoNotWait(t *testing.T) {
	stub := &concurrencyStub{}
	fe := stub.engines(t)

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 2}, doc(30))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, translateRows(30)); err != nil {
		t.Fatal(err)
	}
	if len(stub.arrivals) != 3 || stub.arrivals[1] == 0 {
		t.Errorf("neighbors mode runs its batches in parallel from the start; in flight on arrival: %v", stub.arrivals)
	}
}

// sectionStub records, for every request, the batch ids, the ids of its
// context block, and the order requests started and finished in. Each request
// is held briefly so requests that may overlap do.
//
// With sectionOf and sections set, every request is also held until each
// section's first request has arrived, so no request ends before all sections
// have started, however slowly goroutines are scheduled. A section that never
// arrives because it waits for another section's request releases the hold
// after holdLimit, and the order check then fails.
type sectionStub struct {
	mu   sync.Mutex
	seq  int
	reqs []sectionReq

	sectionOf func(id string) int
	sections  int
	arrived   map[int]bool
	allIn     chan struct{}
}

const holdLimit = 5 * time.Second

type sectionReq struct {
	batch, context []string
	start, end     int
}

func (s *sectionStub) engines(t *testing.T) *fakeEngines {
	t.Helper()
	return &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		s.mu.Lock()
		s.seq++
		start := s.seq
		s.mu.Unlock()
		segs := segsOf(t, in)
		s.mu.Lock()
		i := len(s.reqs)
		s.reqs = append(s.reqs, sectionReq{context: contextIDs(t, in.Document), start: start})
		for _, seg := range segs {
			s.reqs[i].batch = append(s.reqs[i].batch, seg.ID)
		}
		if s.sectionOf != nil {
			if sec := s.sectionOf(segs[0].ID); !s.arrived[sec] {
				s.arrived[sec] = true
				if len(s.arrived) == s.sections {
					close(s.allIn)
				}
			}
		}
		s.mu.Unlock()
		if s.sectionOf != nil {
			select {
			case <-s.allIn:
			case <-time.After(holdLimit):
			}
		}
		time.Sleep(50 * time.Millisecond)
		s.mu.Lock()
		s.seq++
		s.reqs[i].end = s.seq
		s.mu.Unlock()
		return textReply(targetsX(segs, in)), nil
	}}
}

// A file sent in sections: every request carries the section its segments sit
// in, each section's first request of a batch size goes alone, and one
// section's warm-up does not hold back another section. 60 segments make three
// sections of two same-size batches each: every section has one warm-up and a
// batch that waits for it.
func TestTranslateBatch_SectionsWarmEachOnItsOwn(t *testing.T) {
	segs := bigDoc(60)
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, segs)
	if document.Sections() < 2 {
		t.Fatalf("sections = %d, want a split file", document.Sections())
	}
	bySize := checkSectionWarmUps(t, document, rowsFor(segs))
	for k, reqs := range bySize {
		if len(reqs) < 2 {
			t.Fatalf("section %d: no %d-segment request waits for the warm-up, so the file tests nothing here", k.section, k.size)
		}
	}
}

// A file that needs more warm-ups than concurrency slots: a section's first
// request still starts before any warm-up ends, as each section's first
// request takes a slot before the others.
//
// The rows give sections 0 and 1 five warm-ups between them (sizes 10 and 3,
// then 7, 10 and 4), as many as llmConcurrency, and section 2 one batch, the
// last but one: section 2 must not wait for the others. On one thread the Go
// scheduler starts the last goroutine first and then the rest in order, so
// those five reach the concurrency slots first.
func TestTranslateBatch_ASectionStartsBeforeOtherSectionsFillTheSlots(t *testing.T) {
	defer runtime.GOMAXPROCS(runtime.GOMAXPROCS(1))
	segs := bigDoc(100)
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, segs)
	if document.Sections() != 3 {
		t.Fatalf("sections = %d, want 3", document.Sections())
	}
	bySec := map[int][]ContextSegment{}
	for _, seg := range segs {
		s := document.sectionOf(seg.ID)
		bySec[s] = append(bySec[s], seg)
	}
	var picked []ContextSegment
	for _, part := range [][]ContextSegment{bySec[0][:13], bySec[1][:17], bySec[2][:6], bySec[1][17:21]} {
		picked = append(picked, part...)
	}
	bySize := checkSectionWarmUps(t, document, rowsFor(picked))
	if len(bySize) <= llmConcurrency {
		t.Fatalf("%d warm-ups fit %d concurrency slots: the file tests nothing here", len(bySize), llmConcurrency)
	}
}

type warmKey struct{ section, size int }

// checkSectionWarmUps translates rows through a sectionStub and checks that
// every request's batch sits in its context block, that a same-size request
// of a section starts only after that size's first one ended, and that every
// section starts before any warm-up ends. It returns the requests by section
// and size.
func checkSectionWarmUps(t *testing.T, document Document, rows []TranslateInput) map[warmKey][]sectionReq {
	t.Helper()
	stub := &sectionStub{sectionOf: document.sectionOf, sections: document.Sections(), arrived: map[int]bool{}, allIn: make(chan struct{})}
	fe := stub.engines(t)
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, rows); err != nil {
		t.Fatal(err)
	}

	bySection := map[int][]sectionReq{}
	bySize := map[warmKey][]sectionReq{}
	for _, r := range stub.reqs {
		in := map[string]bool{}
		for _, id := range r.context {
			in[id] = true
		}
		for _, id := range r.batch {
			if !in[id] {
				t.Fatalf("segment %s is not in the context block its request carries", id)
			}
		}
		s := document.sectionOf(r.batch[0])
		bySection[s] = append(bySection[s], r)
		k := warmKey{s, len(r.batch)}
		bySize[k] = append(bySize[k], r)
	}
	firstEnds := []int{}
	for k, reqs := range bySize {
		first := reqs[0]
		for _, r := range reqs {
			if r.start < first.start {
				first = r
			}
		}
		for _, r := range reqs {
			if r.start != first.start && r.start < first.end {
				t.Errorf("section %d: a %d-segment request started before the first one finished", k.section, k.size)
			}
		}
		firstEnds = append(firstEnds, first.end)
	}
	// Every section's warm-up starts before any warm-up ends: they run side by side.
	earliestEnd := firstEnds[0]
	for _, e := range firstEnds {
		earliestEnd = min(earliestEnd, e)
	}
	for s, reqs := range bySection {
		first := reqs[0].start
		for _, r := range reqs {
			first = min(first, r.start)
		}
		if first > earliestEnd {
			t.Errorf("section %d waited for another section's warm-up", s)
		}
	}
	return bySize
}

// A failed warm-up fails the call, and nothing else is sent: neither the
// batches that waited for it nor the warm-up of any other request.
func TestTranslateBatch_FailedWarmUpSendsNothingMore(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	fe := &fakeEngines{reply: func(context.Context, string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		mu.Lock()
		requests++
		mu.Unlock()
		time.Sleep(50 * time.Millisecond)
		return extsdk.CompleteResponse{}, errBadRequest
	}}

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(30))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, translateRows(30)); err == nil {
		t.Fatal("a failed warm-up must fail the call")
	}
	mu.Lock()
	defer mu.Unlock()
	if requests != 1 {
		t.Errorf("the provider got %d requests, want only the failed warm-up", requests)
	}
}

// In a file sent in sections, a failure in one section stops the others too:
// their warm-ups (one per section and batch size) may already be in flight,
// but the batches waiting behind them are never sent.
func TestTranslateBatch_FailureInOneSectionStopsTheOthers(t *testing.T) {
	// 60 segments split into sections that are whole numbers of 10-segment
	// batches: one batch size per section, so every warm-up gets one of the
	// llmConcurrency slots at once and section 0's failure lands while the
	// others' warm-ups are still open.
	segs := bigDoc(60)
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, segs)
	if n := document.Sections(); n < 2 || n > llmConcurrency {
		t.Fatalf("sections = %d, want a split file with one warm-up slot per section", n)
	}
	perSection := map[int]int{}
	for _, s := range segs {
		perSection[document.sectionOf(s.ID)]++
	}
	for sec, n := range perSection {
		if n%DefaultBatchSegments != 0 {
			t.Fatalf("section %d has %d segments, want whole %d-segment batches (one warm-up per section)", sec, n, DefaultBatchSegments)
		}
	}
	type warmKey struct{ section, size int }
	var mu sync.Mutex
	sent := map[warmKey]int{}
	// The other sections' warm-ups answer only after section 0 has failed,
	// plus a 1 s margin for the client to read that failure and stop: the
	// client gives no outside signal when it has.
	failed := make(chan struct{})
	var failOnce sync.Once
	fe := &fakeEngines{reply: func(_ context.Context, _ string, in extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		batch := segsOf(t, in)
		mu.Lock()
		sent[warmKey{document.sectionOf(batch[0].ID), len(batch)}]++
		mu.Unlock()
		if document.sectionOf(batch[0].ID) == 0 {
			failOnce.Do(func() { close(failed) })
			return extsdk.CompleteResponse{}, errBadRequest
		}
		select {
		case <-failed:
		case <-time.After(5 * time.Second):
			t.Error("section 0 never failed")
		}
		time.Sleep(time.Second)
		return textReply(targetsX(batch, in)), nil
	}}

	rows := rowsFor(segs)
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, rows); err == nil {
		t.Fatal("a failed section must fail the call")
	}
	mu.Lock()
	defer mu.Unlock()
	for k, n := range sent {
		if n != 1 {
			t.Errorf("section %d got %d requests of %d segments, want only that size's warm-up", k.section, n, k.size)
		}
	}
}

// A call waiting on another call's warm-up gives up when it is cancelled,
// instead of waiting for a request it does not own.
func TestTranslateBatch_CancelledWhileWaitingForAWarmUp(t *testing.T) {
	arrived := make(chan struct{}, 4)
	// The owner's requests answer once the cancelled call has returned.
	release := make(chan struct{})
	fe := answering(t, func(segs []reqSegment, in extsdk.CompleteRequest) string {
		arrived <- struct{}{}
		select {
		case <-release:
		case <-time.After(5 * time.Second):
		}
		return targetsX(segs, in)
	})

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(20))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	tr := newTestClient(fe)
	owner := make(chan error, 1)
	go func() {
		_, err := tr.TranslateBatch(context.Background(), cfg, translateRows(10))
		owner <- err
	}()
	<-arrived // the owner's warm-up is now in flight

	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err := tr.TranslateBatch(ctx, cfg, translateRows(10))
	waited := time.Since(start)
	close(release)
	if err == nil {
		t.Fatal("a cancelled call must fail")
	}
	if waited > 500*time.Millisecond {
		t.Errorf("the cancelled call waited %v for the other call's warm-up", waited)
	}
	if err := <-owner; err != nil {
		t.Fatalf("the warm-up owner: %v", err)
	}
}

// The first error of a call stops every request that has not started yet,
// not only after a warm-up: here no batch warms anything, every request
// fails, and the batches still waiting for a slot are never sent.
func TestTranslateBatch_FirstErrorStopsTheRest(t *testing.T) {
	var mu sync.Mutex
	requests := 0
	fe := &fakeEngines{reply: func(context.Context, string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		mu.Lock()
		requests++
		mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		return extsdk.CompleteResponse{}, errBadRequest
	}}

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 1}, doc(100))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, translateRows(100)); err == nil {
		t.Fatal("a failed batch must fail the call")
	}
	// 10 batches, at most llmConcurrency in flight when the first error lands.
	mu.Lock()
	defer mu.Unlock()
	if requests > llmConcurrency {
		t.Errorf("the provider got %d requests after the first error, want at most %d", requests, llmConcurrency)
	}
}
