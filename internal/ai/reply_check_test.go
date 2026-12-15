package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"openloc/internal/segmentprompt"
	"openloc/pkg/extsdk"
)

// The model writes a keyed object in the order the schema lists its keys, so
// the keys must list the segments in batch order. Sorted as text, "1".."12"
// would read 1, 10, 11, 12, 2, …: the model jumps from the first segment to
// the tenth and loses its place.
func TestResultsSchema_KeysFollowBatchOrderOnTheWire(t *testing.T) {
	raw, err := json.Marshal(ResultsSchema(ModeMT, 12))
	if err != nil {
		t.Fatal(err)
	}
	var top struct {
		Properties struct {
			Results struct {
				Properties json.RawMessage `json:"properties"`
				Required   []string        `json:"required"`
			} `json:"results"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(raw, &top); err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(strings.NewReader(string(top.Properties.Results.Properties)))
	if _, err := dec.Token(); err != nil { // {
		t.Fatal(err)
	}
	var wire []string
	for dec.More() {
		k, err := dec.Token()
		if err != nil {
			t.Fatal(err)
		}
		wire = append(wire, k.(string))
		var skip json.RawMessage
		if err := dec.Decode(&skip); err != nil {
			t.Fatal(err)
		}
	}
	if fmt.Sprint(wire) != fmt.Sprint(top.Properties.Results.Required) {
		t.Errorf("keys on the wire %v must be in the order of required %v", wire, top.Properties.Results.Required)
	}
	for i := 1; i < len(wire); i++ {
		if wire[i] <= wire[i-1] {
			t.Fatalf("keys must sort as text in batch order, got %v", wire)
		}
	}
}

// replyStub answers each request through reply, which gets the request's
// segment ids and returns the result objects; it records every batch it saw.
type replyStub struct {
	mu      sync.Mutex
	batches [][]string
	reply   func(call int, ids []string) []string
}

func (s *replyStub) engines(t *testing.T) *fakeEngines {
	t.Helper()
	return answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		ids := make([]string, len(segs))
		for i, seg := range segs {
			ids[i] = seg.ID
		}
		s.mu.Lock()
		call := len(s.batches)
		s.batches = append(s.batches, ids)
		s.mu.Unlock()
		return resultsReply(s.reply(call, ids)...)
	})
}

func target(id, text string) string { return `{"id":"` + id + `","target":"` + text + `"}` }

const longSource = "Remove the brew group at the end of each day and rinse it under warm water."

// A reply that names one id twice has lost its place: what it wrote under the
// other ids may belong to the segment before. Nothing of it is kept; every
// segment of the batch is asked for again on its own.
func TestTranslateBatch_ReplyWithADuplicateIDIsRetriedWhole(t *testing.T) {
	stub := &replyStub{reply: func(call int, ids []string) []string {
		if call == 0 {
			return []string{target("a", "für a"), target("c", "für b"), target("c", "für c")}
		}
		return []string{target(ids[0], "T-"+ids[0])}
	}}
	fe := stub.engines(t)

	rows := []TranslateInput{{ID: "a", Text: "src a"}, {ID: "b", Text: "src b"}, {ID: "c", Text: "src c"}}
	cfg := TranslateConfig{Provider: ProviderOpenAI, Model: "gpt-4o", APIKey: "k"}
	out, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	got := []string{out[0].Text, out[1].Text, out[2].Text}
	if fmt.Sprint(got) != "[T-a T-b T-c]" {
		t.Errorf("every segment of a confused reply must come from its own retry, got %v (requests %v)", got, stub.batches)
	}
}

// A translation far too short for its source ("x" for a sentence, "Schritt 1.3
// ..." for a whole step) is a placeholder, not a translation: it is asked for
// again, and when the retry is no better the row stays untranslated.
func TestTranslateBatch_PlaceholderTranslationIsNotSaved(t *testing.T) {
	stub := &replyStub{reply: func(call int, ids []string) []string {
		out := make([]string, len(ids))
		for i, id := range ids {
			switch {
			case id == "long-fixed" && call > 0:
				out[i] = target(id, "Nehmen Sie die Brüheinheit am Ende jedes Tages heraus und spülen Sie sie aus.")
			case id == "short":
				out[i] = target(id, "Ja")
			default:
				out[i] = target(id, "x")
			}
		}
		return out
	}}
	fe := stub.engines(t)

	rows := []TranslateInput{{ID: "long-fixed", Text: longSource}, {ID: "long-bad", Text: longSource}, {ID: "short", Text: "Yes"}}
	cfg := TranslateConfig{Provider: ProviderOpenAI, Model: "gpt-4o", APIKey: "k"}
	out, err := newTestClient(fe).TranslateBatch(context.Background(), cfg, rows)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(out[0].Text, "Nehmen") {
		t.Errorf("a placeholder must be retried, got %q", out[0].Text)
	}
	if out[1].Text != "" {
		t.Errorf("a placeholder the retry repeats must leave the row untranslated, got %q", out[1].Text)
	}
	if out[2].Text != "Ja" {
		t.Errorf("a short source may have a short translation, got %q", out[2].Text)
	}
}

// The same holds for a post-edit, which replaces the translation: a
// placeholder post-edit the retry repeats rejects the segment to a person.
func TestPredictBatch_PlaceholderPosteditIsNotSaved(t *testing.T) {
	stub := &replyStub{reply: func(call int, ids []string) []string {
		out := make([]string, len(ids))
		for i, id := range ids {
			out[i] = `{"id":"` + id + `","postedit":"x","approved":false,"score":40,"postedit_approved":true,"postedit_score":95,"comment":null}`
		}
		return out
	}}
	fe := stub.engines(t)

	cfg := PredictConfig{Provider: ProviderOpenAI, Model: "gpt-4o", APIKey: "k", Mode: ModeQEAPE}
	out, err := newTestClient(fe).PredictBatch(context.Background(), cfg, []PredictInput{{ID: "1", Source: longSource, Translation: "Entfernen Sie die Brühgruppe."}})
	if err != nil {
		t.Fatal(err)
	}
	if !out[0].Invalid || out[0].Postedit != nil {
		t.Errorf("a placeholder post-edit must not replace the translation, got %+v", out[0])
	}
	if len(stub.batches) != 2 {
		t.Errorf("the placeholder must be asked for once more, got %d requests", len(stub.batches))
	}
}

// A one-segment retry may come back as a bare object, without the results
// wrapper. A placeholder there is refused too, and the segment goes to a person.
func TestPredictBatch_BarePlaceholderRetryIsNotSaved(t *testing.T) {
	calls := 0
	fe := answering(t, func([]reqSegment, extsdk.CompleteRequest) string {
		calls++
		if calls == 1 {
			return resultsReply(`{"id":"1","postedit":"x","approved":false,"score":40,"postedit_approved":true,"postedit_score":95,"comment":null}`)
		}
		return `{"postedit":"x","approved":false,"score":40,"postedit_approved":true,"postedit_score":95,"comment":null}`
	})

	cfg := PredictConfig{Provider: ProviderOpenAI, Model: "gpt-4o", APIKey: "k", Mode: ModeQEAPE}
	out, err := newTestClient(fe).PredictBatch(context.Background(), cfg, []PredictInput{{ID: "1", Source: longSource, Translation: "Entfernen Sie die Brühgruppe."}})
	if err != nil {
		t.Fatal(err)
	}
	if !out[0].Invalid || out[0].Postedit != nil {
		t.Errorf("a bare placeholder post-edit must not replace the translation, got %+v", out[0])
	}
}

// A file cut into two sections is sent as two, not as two and a one-segment
// remainder with almost no context.
func TestPlanSections_NoTinyLastSection(t *testing.T) {
	segs := make([]ContextSegment, 5)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: strings.Repeat("a", 50_000)}
	}
	sections, idx := planSections(segs)
	if len(sections) != 2 {
		t.Fatalf("250k characters need 2 sections, got %d (segment sections %v)", len(sections), idx)
	}
}

// The cached prefix includes the reply schema, which differs with the batch
// size. A warm section still sends the first request of a new batch size alone,
// so that size's prefix is written once, not by every parallel request.
func TestTranslateBatch_WholeFileWarmsEachBatchSize(t *testing.T) {
	stub := &concurrencyStub{}
	fe := stub.engines(t)

	document := PlanDocument(segmentprompt.Context{Mode: segmentprompt.DocumentFile}, doc(20))
	cfg := TranslateConfig{Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Document: document}
	tr := newTestClient(fe)
	if _, err := tr.TranslateBatch(context.Background(), cfg, translateRows(1)); err != nil {
		t.Fatal(err)
	}
	stub.arrivals = nil
	if _, err := tr.TranslateBatch(context.Background(), cfg, translateRows(20)); err != nil {
		t.Fatal(err)
	}
	if len(stub.arrivals) != 2 || stub.arrivals[0] != 0 || stub.arrivals[1] != 0 {
		t.Errorf("the first 10-segment request must go alone; in flight on arrival: %v", stub.arrivals)
	}
}

// A post-edit the pipeline will not use (any QE verdict; a QE+APE verdict that
// approves the translation, or whose post-edit is not approved) is not
// checked: a stray "-" there must not throw the verdict away.
func TestPredictBatch_UnusedShortPosteditKeepsTheVerdict(t *testing.T) {
	cases := []struct {
		mode, verdict string
		approved      bool
	}{
		{ModeQE, `"approved":true,"score":95,"postedit_approved":null`, true},
		{ModeQEAPE, `"approved":true,"score":95,"postedit_approved":null`, true},
		{ModeQEAPE, `"approved":false,"score":40,"postedit_approved":false`, false},
		{ModeQEAPE, `"approved":false,"score":40,"postedit_approved":null`, false},
	}
	for _, c := range cases {
		stub := &replyStub{reply: func(call int, ids []string) []string {
			return []string{`{"id":"1","postedit":"-",` + c.verdict + `,"postedit_score":null,"comment":"Wrong term."}`}
		}}
		fe := stub.engines(t)
		cfg := PredictConfig{Provider: ProviderOpenAI, Model: "gpt-4o", APIKey: "k", Mode: c.mode}
		out, err := newTestClient(fe).PredictBatch(context.Background(), cfg, []PredictInput{{ID: "1", Source: longSource, Translation: "Entfernen Sie die Brühgruppe."}})
		if err != nil {
			t.Fatal(err)
		}
		if out[0].Invalid || out[0].Approved != c.approved || out[0].Comment == nil || len(stub.batches) != 1 {
			t.Errorf("mode %s, %s: the verdict with an unused short post-edit must stand, got %+v after %d requests", c.mode, c.verdict, out[0], len(stub.batches))
		}
	}
}

// Merging the remainder into the last section never makes it outgrow the
// limit: with long segments the cuts stop well short of target, and the rest
// is cut again rather than sent as one oversized section.
func TestPlanSections_LastSectionStaysWithinTheLimit(t *testing.T) {
	segs := make([]ContextSegment, 11)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: strings.Repeat("a", 50_000)}
	}
	_, idx := planSections(segs)
	own := map[int]int{}
	for i, s := range idx {
		own[s] += len(segs[i].Source)
	}
	for s, n := range own {
		if n > MaxFileContextChars {
			t.Errorf("section %d holds %d characters of its own, over %d (segment sections %v)", s, n, MaxFileContextChars, idx)
		}
	}
}

// When the cuts so far leave a little more than one section can hold, the
// rest is split evenly, not cut at the first target with a segment or two
// left over as a section of its own.
func TestPlanSections_RestIsSplitEvenly(t *testing.T) {
	segs := make([]ContextSegment, 35)
	for i := range segs {
		segs[i] = ContextSegment{ID: fmt.Sprint(i), Source: strings.Repeat("a", 10_000)}
	}
	_, idx := planSections(segs)
	count := map[int]int{}
	for _, s := range idx {
		count[s]++
	}
	largest := 0
	for _, n := range count {
		largest = max(largest, n)
	}
	for s, n := range count {
		if n*3 < largest {
			t.Errorf("section %d holds %d segments, under a third of the largest (%d) (segment sections %v)", s, n, largest, idx)
		}
	}
}
