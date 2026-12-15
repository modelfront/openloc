package ai

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"sync"
	"testing"

	"openloc/pkg/extsdk"
)

// OpenAI strict mode rejects a schema whose objects allow extra properties or
// leave a property out of `required`. Anthropic rejects `additionalProperties`
// set to anything but false. Walk the whole tree rather than spot-checking the
// root, because a nested object is exactly where this gets forgotten.
func TestResultsSchema_SatisfiesStrictMode(t *testing.T) {
	for _, mode := range []string{ModeMT, ModeQE, ModeAPE, ModeQEAPE} {
		t.Run(mode, func(t *testing.T) {
			schema := ResultsSchema(mode, 2)
			// It must survive the round trip that the request body makes.
			raw, err := json.Marshal(schema)
			if err != nil {
				t.Fatalf("schema does not marshal: %v", err)
			}
			var back map[string]any
			if err := json.Unmarshal(raw, &back); err != nil {
				t.Fatalf("schema does not round-trip: %v", err)
			}
			assertStrictObjects(t, back, "$")
			item, ok := back["$defs"].(map[string]any)["item"].(map[string]any)
			if !ok {
				t.Fatal("the result item must be defined under $defs")
			}
			assertStrictObjects(t, item, "$defs.item")
		})
	}
}

func assertStrictObjects(t *testing.T, node map[string]any, path string) {
	t.Helper()
	props, hasProps := node["properties"].(map[string]any)
	if node["type"] == "object" {
		if node["additionalProperties"] != false {
			t.Errorf("%s: object must set additionalProperties:false", path)
		}
		req, _ := node["required"].([]any)
		if len(req) != len(props) {
			t.Errorf("%s: every property must be required (required=%d, properties=%d)", path, len(req), len(props))
		}
		named := map[string]bool{}
		for _, r := range req {
			named[r.(string)] = true
		}
		for key := range props {
			if !named[key] {
				t.Errorf("%s: property %q missing from required", path, key)
			}
		}
	}
	if hasProps {
		for key, v := range props {
			if child, ok := v.(map[string]any); ok {
				assertStrictObjects(t, child, path+"."+key)
			}
		}
	}
	if items, ok := node["items"].(map[string]any); ok {
		assertStrictObjects(t, items, path+"[]")
	}
	for _, alt := range anyOfOf(node) {
		assertStrictObjects(t, alt, path+"|anyOf")
	}
}

func anyOfOf(node map[string]any) []map[string]any {
	raw, ok := node["anyOf"].([]any)
	if !ok {
		return nil
	}
	out := make([]map[string]any, 0, len(raw))
	for _, a := range raw {
		if m, ok := a.(map[string]any); ok {
			out = append(out, m)
		}
	}
	return out
}

// The schema has to ask for the same fields the prose contract does, or the
// model is told two different things and the stricter one wins silently.
func TestResultsSchema_FieldsMatchMode(t *testing.T) {
	fields := func(mode string) map[string]any {
		return resultItemSchema(mode)["properties"].(map[string]any)
	}
	has := func(mode, key string) bool { _, ok := fields(mode)[key]; return ok }

	// Every mode echoes the id — that is how a result is matched back to its
	// segment — and requires one result per segment of the batch.
	for _, mode := range []string{ModeMT, ModeQE, ModeAPE, ModeQEAPE} {
		if !has(mode, "id") {
			t.Errorf("%s: missing id", mode)
		}
		results := ResultsSchema(mode, 2)["properties"].(map[string]any)["results"].(map[string]any)
		if req, _ := results["required"].([]string); len(req) != 2 || req[0] != "1" || req[1] != "2" {
			t.Errorf("%s: a batch of 2 must require results 1 and 2, got %v", mode, results["required"])
		}
	}
	if !has(ModeMT, "target") || has(ModeMT, "approved") {
		t.Error("MT must ask for a target and not a verdict")
	}
	if has(ModeQE, "postedit") {
		t.Error("QE must not offer a postedit — a QE engine discards one")
	}
	// Both post-editing modes offer a postedit; only QE+APE judges. See
	// ape_contract_test.go for the split in full.
	for _, mode := range []string{ModeAPE, ModeQEAPE} {
		if !has(mode, "postedit") {
			t.Errorf("%s: missing postedit", mode)
		}
	}
	// A score is a judgement, so it belongs to the judging modes only.
	for _, key := range []string{"postedit_approved", "postedit_score", "approved", "score"} {
		if !has(ModeQEAPE, key) {
			t.Errorf("QE+APE: missing %s", key)
		}
		if has(ModeAPE, key) {
			t.Errorf("APE declares no status output, so it must not be asked for %s", key)
		}
	}
}

// A nullable field must actually admit null, or a model with nothing to flag
// has no legal way to say so and is forced to invent a comment.
// A score's range is the platform's, not the prompt's: clampScore bounds every
// score to 0-100 whatever a prompt asks for, so the schema has to say so or a
// model can be told one scale and have its answer rewritten to another. Score
// and comment (its language, comment_language_test.go) are the only fields
// carrying a description — the rest is shape, and meaning lives in the prompt
// text.
func TestResultsSchema_ScoreCarriesItsRange(t *testing.T) {
	for _, mode := range []string{ModeQE, ModeQEAPE} {
		items := resultItemSchema(mode)
		props := items["properties"].(map[string]any)
		for key, prop := range props {
			desc, _ := prop.(map[string]any)["description"].(string)
			isScore := strings.Contains(key, "score")
			if isScore && !strings.Contains(desc, "0-100") {
				t.Errorf("mode=%s: %s must state its 0-100 range, got %q", mode, key, desc)
			}
			if !isScore && key != "comment" && desc != "" {
				t.Errorf("mode=%s: %s carries a description (%q) — meaning belongs in the prompt text", mode, key, desc)
			}
		}
	}
	// postedit_score is nullable, so its description must survive the union
	// wrapper rather than describing only the number branch.
	qeape := resultItemSchema(ModeQEAPE)
	ps := qeape["properties"].(map[string]any)["postedit_score"].(map[string]any)
	if desc, _ := ps["description"].(string); !strings.Contains(desc, "0-100") {
		t.Errorf("postedit_score lost its range when it was made nullable: %+v", ps)
	}
}

func TestResultsSchema_NullableFieldsAdmitNull(t *testing.T) {
	items := resultItemSchema(ModeQEAPE)
	props := items["properties"].(map[string]any)
	for _, key := range []string{"comment", "postedit", "postedit_approved", "postedit_score"} {
		prop := props[key].(map[string]any)
		var sawNull bool
		for _, alt := range anyOfOf(prop) {
			if alt["type"] == "null" {
				sawNull = true
			}
		}
		if !sawNull {
			t.Errorf("%s must admit null", key)
		}
	}
	// Non-nullable fields must NOT admit null — an "approved" the model can
	// leave null is a verdict we cannot route.
	if len(anyOfOf(props["approved"].(map[string]any))) != 0 {
		t.Error("approved must be a plain boolean")
	}
}

// schemaOf reads the reply schema a request carries.
func schemaOf(t *testing.T, in extsdk.CompleteRequest) map[string]any {
	t.Helper()
	var schema map[string]any
	if err := json.Unmarshal(in.Schema, &schema); err != nil {
		t.Fatalf("request schema %q: %v", in.Schema, err)
	}
	return schema
}

// The schema travels on every request, sized to the batch, and the model list
// decides whether the prompt still spells the shape out. Exactly one of the
// two describes the shape to a model that takes the schema; a model that
// takes none is told in prose, and the integration drops the schema.
func TestStructuredOutput_ReachesTheRequest(t *testing.T) {
	want, err := json.Marshal(ResultsSchema(ModeMT, 2))
	if err != nil {
		t.Fatal(err)
	}
	for _, structured := range []bool{true, false} {
		fe := answering(t, targetsX)
		if _, err := NewEngineClient(fe, schemaInfo(structured)).TranslateBatch(context.Background(), TranslateConfig{
			Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk",
		}, texts("hello", "world")); err != nil {
			t.Fatal(err)
		}
		in := fe.requests()[0].in
		if string(in.Schema) != string(want) {
			t.Errorf("structured=%v: schema = %s, want the MT schema for 2 segments", structured, in.Schema)
		}
		if spells := strings.Contains(in.System, `{"results"`); spells == structured {
			t.Errorf("structured=%v: the prompt spells out the shape = %v; want it only for a model without a schema", structured, spells)
		}
	}
}

func TestStructuredOutput_QEAPESendsThePosteditSchema(t *testing.T) {
	fe := answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		return resultsReply(`{"id":"` + segs[0].ID + `","approved":true,"score":90,"postedit":null,"postedit_approved":null,"postedit_score":null,"comment":null}`)
	})
	if _, err := newTestClient(fe).PredictBatch(context.Background(), PredictConfig{
		Provider: ProviderOpenAI, Model: testOpenAIModel, APIKey: "sk", Mode: ModeQEAPE,
	}, []PredictInput{{ID: "1", Source: "a", Translation: "b"}}); err != nil {
		t.Fatal(err)
	}
	schema := schemaOf(t, fe.requests()[0].in)
	props := schema["$defs"].(map[string]any)["item"].(map[string]any)["properties"].(map[string]any)
	if _, ok := props["postedit"]; !ok {
		t.Errorf("an APE request must allow a postedit: %#v", props)
	}
	if _, ok := props["target"]; ok {
		t.Error("an APE request must not ask for MT's target field")
	}
}

// modelAsk is one question the client put to its model list.
type modelAsk struct {
	tenantID                   int64
	provider, model, baseModel string
}

type recordingModels struct {
	mu   sync.Mutex
	asks []modelAsk
}

func (r *recordingModels) SchemaEnforced(_ context.Context, tenantID int64, provider, model, baseModel string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.asks = append(r.asks, modelAsk{tenantID, provider, model, baseModel})
	return true
}

// Whether the run's model takes the schema is asked of the run's own
// organization, vendor, model and base model, on both paths.
func TestBatches_AskTheModelListAboutTheRunsModel(t *testing.T) {
	models := &recordingModels{}
	tr := NewEngineClient(answering(t, targetsX), models)
	if _, err := tr.TranslateBatch(context.Background(), TranslateConfig{
		TenantID: 7, Provider: ProviderAzure, Model: "prod-translator", BaseModel: "gpt-5", APIKey: "k",
	}, texts("hi")); err != nil {
		t.Fatal(err)
	}
	review := NewEngineClient(answering(t, func(segs []reqSegment, _ extsdk.CompleteRequest) string {
		return resultsReply(`{"id":"` + segs[0].ID + `","approved":true,"score":90,"comment":null}`)
	}), models)
	if _, err := review.PredictBatch(context.Background(), PredictConfig{
		TenantID: 8, Provider: ProviderClaude, Model: "claude-sonnet-5", APIKey: "k", Mode: ModeQE,
	}, []PredictInput{{ID: "1", Source: "a", Translation: "b"}}); err != nil {
		t.Fatal(err)
	}
	want := []modelAsk{{7, ProviderAzure, "prod-translator", "gpt-5"}, {8, ProviderClaude, "claude-sonnet-5", ""}}
	if !reflect.DeepEqual(models.asks, want) {
		t.Errorf("asked %+v, want %+v", models.asks, want)
	}
}
