package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"openloc/internal/segmentprompt"
)

// doc builds n context segments with ids "0".."n-1".
func doc(n int) []ContextSegment {
	segs := make([]ContextSegment, n)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: fmt.Sprintf("src %d", i)}
	}
	return segs
}

func items(ids ...string) []batchItem {
	out := make([]batchItem, len(ids))
	for i, id := range ids {
		out[i] = batchItem{ID: id, Content: json.RawMessage(`{"source":"x"}`)}
	}
	return out
}

// contextIDs reads the ids of a rendered context block, in order.
func contextIDs(t *testing.T, block string) []string {
	t.Helper()
	if block == "" {
		return nil
	}
	var parsed struct {
		DocumentContext []ContextSegment `json:"document_context"`
	}
	if err := json.Unmarshal([]byte(block), &parsed); err != nil {
		t.Fatalf("context block is not JSON: %v\n%s", err, block)
	}
	ids := make([]string, len(parsed.DocumentContext))
	for i, s := range parsed.DocumentContext {
		ids[i] = s.ID
	}
	return ids
}

func TestDocument_NeighborsWindow(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 2}, doc(10))
	for name, tc := range map[string]struct {
		batch []string
		want  string
	}{
		"middle":                         {[]string{"4", "5"}, "[2 3 4 5 6 7]"},
		"file start":                     {[]string{"0", "1"}, "[0 1 2 3]"},
		"file end":                       {[]string{"8", "9"}, "[6 7 8 9]"},
		"batch out of order still spans": {[]string{"6", "3"}, "[1 2 3 4 5 6 7 8]"},
		"unknown ids":                    {[]string{"x"}, "[]"},
	} {
		if got := fmt.Sprint(contextIDs(t, d.blockFor(items(tc.batch...)))); got != tc.want {
			t.Errorf("%s: context ids %s, want %s", name, got, tc.want)
		}
	}
}

// The batch's own segments are already in the batch message: the context marks
// their place with an id and nothing else.
func TestDocument_NeighborsDoNotRepeatTheBatch(t *testing.T) {
	segs := doc(10)
	segs[4].Translation = "t 4"
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 1}, segs)
	block := d.blockFor(items("4"))
	if strings.Contains(block, "src 4") || strings.Contains(block, "t 4") {
		t.Errorf("the batch segment's text is repeated in the context:\n%s", block)
	}
	if !strings.Contains(block, `{"id":"4","in_batch":true}`) {
		t.Errorf("the batch segment's place is not marked:\n%s", block)
	}
	if !strings.Contains(block, `"src 3"`) || !strings.Contains(block, `"src 5"`) {
		t.Errorf("the neighbors are missing:\n%s", block)
	}
}

// A batch whose segments are far apart (MT sends only the segments still
// without a translation) gets a window around each of them, not the whole
// stretch between them.
func TestDocument_NeighborsOfAScatteredBatch(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 1}, doc(200))
	if got := fmt.Sprint(contextIDs(t, d.blockFor(items("10", "150")))); got != "[9 10 11 149 150 151]" {
		t.Errorf("context ids %s, want a window around each batch segment", got)
	}
}

// The window has a character budget; the segments farthest from the batch go
// first.
func TestDocument_NeighborsKeepTheNearestWithinTheBudget(t *testing.T) {
	long := strings.Repeat("x", MaxNeighborContextChars/3+1)
	segs := make([]ContextSegment, 9)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: long}
	}
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 4}, segs)
	if got := fmt.Sprint(contextIDs(t, d.blockFor(items("4")))); got != "[3 4 5]" {
		t.Errorf("context ids %s, want only the nearest neighbor on each side", got)
	}
}

// A batch that already is the whole document has nothing around it to send.
func TestDocument_NeighborsOfWholeDocumentIsEmpty(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 2}, doc(3))
	if block := d.blockFor(items("0", "1", "2")); block != "" {
		t.Errorf("want no context, got %s", block)
	}
}

func TestDocument_FileSendsEverySegmentTheSameEachTime(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(5))
	a, b := d.blockFor(items("0")), d.blockFor(items("4"))
	if fmt.Sprint(contextIDs(t, a)) != "[0 1 2 3 4]" {
		t.Errorf("file context ids %v, want all five", contextIDs(t, a))
	}
	if a != b {
		t.Error("the file block must be byte-identical across batches, or the cache never hits")
	}
	if !d.cacheable() {
		t.Error("a whole-file block is the one worth caching")
	}
}

// bigDoc is n segments whose whole-file block is about twice the budget.
func bigDoc(n int) []ContextSegment {
	text := strings.Repeat("x", 2*MaxFileContextChars/n)
	segs := make([]ContextSegment, n)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: text}
	}
	return segs
}

// A file over the budget is sent in sections: each batch gets the section it
// sits in, the same bytes for every batch of that section, so the cache still
// works; and no block passes the budget.
func TestDocument_LargeFileGoesInSections(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	if d.Sections() < 2 {
		t.Fatalf("sections = %d, want the file split", d.Sections())
	}
	first, firstAgain, last := d.blockFor(items("0")), d.blockFor(items("5")), d.blockFor(items("99"))
	if first != firstAgain {
		t.Error("two batches of one section must get byte-identical blocks, or the cache never hits")
	}
	if first == last {
		t.Error("the first and last segment must not share a section in a file twice the budget")
	}
	for _, b := range []string{first, last} {
		if len(b) > MaxFileContextChars {
			t.Errorf("a section block of %d chars passes the budget", len(b))
		}
	}
	if ids := contextIDs(t, last); ids[len(ids)-1] != "99" {
		t.Errorf("the last section must end the file, ids %v", ids)
	}
	if !d.cacheable() {
		t.Error("a section block repeats for every batch of the section; it is worth caching")
	}
}

// A section repeats a few segments of the one before, so a batch at its start
// still sees what comes just before it.
func TestDocument_SectionsOverlap(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	starts := 0
	for i := 1; i < 100; i++ {
		id := fmt.Sprint(i)
		if d.sectionOf(id) != d.sectionOf(fmt.Sprint(i-1)) {
			starts++
			ids := contextIDs(t, d.blockFor(items(id)))
			if ids[0] == id {
				t.Errorf("section starting at %s has nothing before it: %v", id, ids[:3])
			}
		}
	}
	if starts == 0 {
		t.Fatal("no section boundary found")
	}
}

// A batch never spans two sections: it is cut where the section changes, so
// every segment of it is inside the block its request carries.
func TestDocument_BatchesAreCutAtSectionBoundaries(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	all := make([]string, 100)
	for i := range all {
		all[i] = fmt.Sprint(i)
	}
	cut := d.splitBySection([][]batchItem{items(all...)})
	if len(cut) != d.Sections() {
		t.Fatalf("one 100-segment batch became %d batches, want one per section (%d)", len(cut), d.Sections())
	}
	for _, b := range cut {
		block := d.blockFor(b)
		for _, it := range b {
			if !strings.Contains(block, `"id":"`+it.ID+`"`) {
				t.Errorf("segment %s is not in the block its request carries", it.ID)
			}
		}
	}
}

// Each section warms its own cache entry; one section's warm-up does not hold
// another's batches.
func TestDocument_EachSectionWarmsOnce(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, bigDoc(100))
	a, a2, b := d.warmupFor(items("0")), d.warmupFor(items("1")), d.warmupFor(items("99"))
	if a == nil || a != a2 {
		t.Error("batches of one section must share one warm-up")
	}
	if a == b {
		t.Error("two sections must not share a warm-up")
	}
}

func TestDocument_NoneSendsNothing(t *testing.T) {
	d := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNone}, doc(5))
	if d.active() || d.blockFor(items("1")) != "" {
		t.Error("none must send no context")
	}
}

// The context message goes beside the batch as the request's document, the
// system prompt tells the model what it is, and the integration is told it
// repeats on every request of the run, worth caching.
func TestTranslateBatch_SendsDocumentContext(t *testing.T) {
	fe := answering(t, targetsX)
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(4))
	rows := []TranslateInput{{ID: "1", Text: "src 1"}, {ID: "2", Text: "src 2"}}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document,
	}, rows); err != nil {
		t.Fatal(err)
	}
	reqs := fe.requests()
	if len(reqs) != 1 {
		t.Fatalf("want 1 request, got %d", len(reqs))
	}
	in := reqs[0].in
	if fmt.Sprint(contextIDs(t, in.Document)) != "[0 1 2 3]" {
		t.Errorf("context message ids %v, want the whole file", contextIDs(t, in.Document))
	}
	if !strings.Contains(in.System, `"document_context"`) {
		t.Errorf("system prompt must explain the context message:\n%s", in.System)
	}
	if !in.CacheDocument {
		t.Error("the whole-file context repeats on every request and must be marked for the cache")
	}
}

// Nearby segments change per batch, so their context is not worth a cache
// mark.
func TestTranslateBatch_NeighborContextIsNotCached(t *testing.T) {
	fe := answering(t, targetsX)
	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentNeighbors, NeighborCount: 1}, doc(4))
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document,
	}, []TranslateInput{{ID: "1", Text: "src 1"}}); err != nil {
		t.Fatal(err)
	}
	in := fe.requests()[0].in
	if fmt.Sprint(contextIDs(t, in.Document)) != "[0 1 2]" {
		t.Errorf("context ids %v, want the neighbors of 1", contextIDs(t, in.Document))
	}
	if in.CacheDocument {
		t.Error("a neighbors block changes per batch and must not be marked for the cache")
	}
}

// Without document context, the request is the system prompt and the batch,
// nothing else.
func TestTranslateBatch_NoDocumentNoContextMessage(t *testing.T) {
	fe := answering(t, targetsX)
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "k",
	}, texts("hello")); err != nil {
		t.Fatal(err)
	}
	in := fe.requests()[0].in
	if in.Document != "" || in.CacheDocument || strings.Contains(in.System, "document_context") {
		t.Errorf("no document context configured, but the request carries some: %+v", in)
	}
}

// The system prompt's line about the context message stays true for a
// request that carries none (every segment of a small file is in the batch),
// and stays the same on every request, so the system prompt is still cached.
func TestDocumentInstruction_HoldsWithoutAContextMessage(t *testing.T) {
	for _, claim := range []string{"The first user message is", "the last message"} {
		if strings.Contains(documentInstruction, claim) {
			t.Errorf("documentInstruction claims %q, false for a request that carries no context block", claim)
		}
	}
	if !strings.Contains(documentInstruction, "may start with") {
		t.Errorf("documentInstruction must say the context block is optional: %s", documentInstruction)
	}
}
