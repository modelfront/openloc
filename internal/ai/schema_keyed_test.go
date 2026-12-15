package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

// A list of results can't be made to hold one item per segment: neither vendor
// takes minItems. One required key per segment, "1" to "n", is what stops a
// model from answering one segment of ten.
func TestStructuredOutput_RequiresOneResultPerSegment(t *testing.T) {
	fe := answering(t, targetsX)
	segs := []TranslateInput{{ID: "61", Text: "a"}, {ID: "62", Text: "b"}, {ID: "63", Text: "c"}}
	if _, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-opus-5", APIKey: "sk-ant",
	}, segs); err != nil {
		t.Fatal(err)
	}
	results, _ := schemaOf(t, fe.requests()[0].in)["properties"].(map[string]any)["results"].(map[string]any)
	if results["type"] != "object" {
		t.Fatalf("results must be an object with one key per segment, got type %v", results["type"])
	}
	required, _ := results["required"].([]any)
	if !reflect.DeepEqual(required, []any{"1", "2", "3"}) {
		t.Errorf("results.required = %v, want one key per segment [1 2 3]", required)
	}
	if results["additionalProperties"] != false {
		t.Error("results must reject keys past the batch size")
	}
}

// The vendors treat the reply schema as part of the cached prompt prefix, so
// a schema that changed with the batch's ids would make every request write
// the whole-file context to the cache and none read it. Two batches of the
// same size, with different segments, send the same schema.
func TestStructuredOutput_SameSizeBatchesSendTheSameSchema(t *testing.T) {
	batch := func(ids ...string) []TranslateInput {
		in := make([]TranslateInput, len(ids))
		for i, id := range ids {
			in[i] = TranslateInput{ID: id, Text: "segment " + id}
		}
		return in
	}
	fe := answering(t, targetsX)
	tr := newTestClient(fe)
	for _, ids := range [][]string{{"11", "12", "13"}, {"61", "62", "63"}} {
		if _, err := tr.TranslateBatch(context.Background(), TranslateConfig{
			Provider: ProviderClaude, Model: "claude-opus-5", APIKey: "sk-ant",
		}, batch(ids...)); err != nil {
			t.Fatal(err)
		}
	}
	reqs := fe.requests()
	if len(reqs) != 2 {
		t.Fatalf("want 2 requests, got %d", len(reqs))
	}
	if string(reqs[0].in.Schema) != string(reqs[1].in.Schema) {
		t.Errorf("batches of 3 sent different schemas:\n%s\n%s", reqs[0].in.Schema, reqs[1].in.Schema)
	}
}

// Anthropic rejects a schema with more than a few nullable fields ("too many
// parameters with union types"). The item is defined once and referenced per
// key, so a batch of 30 costs no more union fields than a batch of 1.
func TestResultsSchema_DefinesTheItemOnce(t *testing.T) {
	raw, err := json.Marshal(ResultsSchema(ModeQEAPE, 30))
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), `"anyOf"`); n != 4 {
		t.Errorf("anyOf appears %d times for 30 segments, want the item's 4 nullable fields once", n)
	}
	results := ResultsSchema(ModeQEAPE, 30)["properties"].(map[string]any)["results"].(map[string]any)
	for i := 1; i <= 30; i++ {
		key := fmt.Sprintf("%02d", i)
		if ref, _ := results["properties"].(map[string]any)[key].(map[string]any)["$ref"].(string); ref != "#/$defs/item" {
			t.Fatalf("key %s must reference the shared item, got %v", key, results["properties"].(map[string]any)[key])
		}
	}
}

// The keyed reply is turned back into per-segment results, each matched by
// its own id, not by the position it sits under.
func TestParseBatchResults_KeyedReply(t *testing.T) {
	found, envelope := parseBatchResults(`{"results":{"1":{"id":"7","target":"sieben"},"2":{"id":"9","target":"neun"}}}`)
	if !envelope {
		t.Fatal("a keyed reply is the results envelope")
	}
	if len(found) != 2 {
		t.Fatalf("want results for 7 and 9, got %v", found)
	}
	var seven struct{ ID, Target string }
	if err := json.Unmarshal(found["7"], &seven); err != nil {
		t.Fatal(err)
	}
	if seven.ID != "7" || seven.Target != "sieben" {
		t.Errorf("result for 7 = %+v, want id 7 and its target", seven)
	}
}

// A null results field is no envelope: the parser goes on to the bare list.
func TestParseBatchResults_NullResultsFallsBackToTheList(t *testing.T) {
	found, _ := parseBatchResults(`{"results":null,"items":[{"id":"3","target":"drei"}]}`)
	if _, ok := found["3"]; !ok {
		t.Errorf("the list beside a null results field must be read, got %v", found)
	}
}

// End to end: a provider that answers in the keyed shape fills every segment
// with one request, and nothing is retried.
func TestTranslateBatch_KeyedReplyFillsTheBatch(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		keyed := map[string]any{}
		for i, s := range segs {
			keyed[fmt.Sprint(i+1)] = map[string]string{"id": s.ID, "target": "t-" + s.ID}
		}
		reply, _ := json.Marshal(map[string]any{"results": keyed})
		return string(reply)
	})

	out, err := newTestClient(fe).TranslateBatch(context.Background(), TranslateConfig{
		Provider: ProviderClaude, Model: "claude-opus-5", APIKey: "sk-ant",
	}, texts("a", "b", "c"))
	if err != nil {
		t.Fatal(err)
	}
	for i, r := range out {
		if want := fmt.Sprintf("t-%d", i); r.Text != want {
			t.Errorf("segment %d = %q, want its keyed answer %q", i, r.Text, want)
		}
	}
	if n := len(fe.requests()); n != 1 {
		t.Errorf("want 1 request, got %d — a keyed reply must not be retried segment by segment", n)
	}
}
