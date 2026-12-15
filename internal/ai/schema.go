package ai

import (
	"fmt"
	"strconv"
)

// Schema-enforced output. The batched contract is described to the model in
// prose (batchFormats) AND, where the model supports it, handed to the
// provider as a JSON schema it must satisfy. The core sends the schema on
// every request; the integration puts it in the vendor's envelope, or drops
// it for a model that takes none.
//
// Where the schema goes, the prose that describes the same shape does not:
// batchFormats drops its output half, because repeating a constraint the
// provider already enforces is a few hundred tokens on every single request.
// Whether a model takes a schema comes from its integration's model list.
//
// The schema is shape only — names, types, nullability — plus the two rules
// the platform owns: a score's 0-100 range and a comment's language. What each
// field MEANS is instruction text, and instruction text belongs to the tenant:
// it ships in the stock templates and can be reworded there. Carrying meanings
// here too would give the model two voices, and no way to tell which one won.

// ResultsSchema is the JSON schema for one batched reply, matching the fields
// batchFormats asks for in prose. Written to satisfy BOTH vendors' subsets:
// every object carries `additionalProperties: false` and lists every property
// in `required` (OpenAI strict mode rejects anything else), and a nullable
// field is an `anyOf` rather than a `["string","null"]` type array — the union
// form is the one both vendors document.
//
// The results are an object with one required key per segment, "1" to "n"
// zero-padded to one width ("01".."12"), not a list: neither vendor takes minItems, and with a list Claude Opus 5.5
// and Sonnet 5.5 answer one segment of a batch about one time in three. Each
// result still carries its segment's id, which is what matches it back.
//
// The keys are positions, not segment ids, because both vendors cache the
// schema with the prompt prefix: every batch of the same size sends the same
// bytes, so the whole-file context is read from the cache instead of written
// again. The padding matters: a JSON encoder sorts map keys as text, and the
// model writes the keys in the order the schema lists them, so unpadded keys
// read 1, 10, 11, 2, … and send the model from the first segment to the tenth.
// The item is defined once under $defs because Anthropic counts every
// nullable field of an inlined copy against a small limit, which ten copies
// exceed.
func ResultsSchema(mode string, n int) map[string]any {
	keys := make([]string, n)
	keyed := make(map[string]any, n)
	width := len(strconv.Itoa(n))
	for i := range keys {
		keys[i] = fmt.Sprintf("%0*d", width, i+1)
		keyed[keys[i]] = map[string]any{"$ref": "#/$defs/item"}
	}
	return map[string]any{
		"$defs":                map[string]any{"item": resultItemSchema(mode)},
		"type":                 "object",
		"additionalProperties": false,
		"required":             []string{"results"},
		"properties": map[string]any{
			"results": map[string]any{
				"type":                 "object",
				"additionalProperties": false,
				"required":             keys,
				"properties":           keyed,
			},
		},
	}
}

// PreviewResultsSchema is ResultsSchema for a sample two-segment batch.
func PreviewResultsSchema(mode string) map[string]any {
	return ResultsSchema(mode, 2)
}

// resultItemSchema is one segment's result.
func resultItemSchema(mode string) map[string]any {
	props := map[string]any{
		"id": strProp(),
	}
	order := []string{"id"}

	add := func(key string, schema map[string]any) {
		props[key] = schema
		order = append(order, key)
	}

	switch mode {
	case ModeMT:
		// Translation only: an MT prompt declares no comment output.
		add("target", strProp())
	case ModeQE:
		add("approved", boolProp())
		add("score", scoreProp())
		add("comment", commentProp())
	case ModeAPE:
		// No verdict and no score: an APE prompt stores out_status = false, so
		// it never decides whether a segment ships. A score is a judgement, and
		// a human makes that one on every segment this mode touches.
		add("postedit", nullable(strProp()))
		add("comment", commentProp())
	case ModeComment:
		// Advice only: nothing that could change the segment's text or status.
		add("comment", commentProp())
	default: // QE+APE judges and post-edits.
		add("postedit", nullable(strProp()))
		add("approved", boolProp())
		add("score", scoreProp())
		add("postedit_approved", nullable(boolProp()))
		add("postedit_score", nullable(scoreProp()))
		add("comment", commentProp())
	}

	return map[string]any{
		"type":                 "object",
		"additionalProperties": false,
		"required":             order,
		"properties":           props,
	}
}

func strProp() map[string]any  { return map[string]any{"type": "string"} }
func boolProp() map[string]any { return map[string]any{"type": "boolean"} }

// scoreProp is the one property that carries a description. A score's RANGE is
// the platform's, not the prompt's: clampScore bounds every score to 0-100
// whatever a prompt asks for, so a model told otherwise would have its answer
// silently rewritten.
//
// A description rather than minimum/maximum: OpenAI's strict mode rejects
// numeric bounds, and a schema it rejects is a 400 on every segment.
func scoreProp() map[string]any {
	return map[string]any{"type": "number", "description": "0-100, where 100 is perfect."}
}

// commentProp is the comment field: its language is the platform's, not the
// prompt's, so every reviewer reads one language whatever the language pair.
func commentProp() map[string]any {
	return nullable(map[string]any{"type": "string", "description": "Always in English."})
}

// nullable wraps a property so it may also be null. The union form is the one
// both vendors document; a ["string","null"] type array is OpenAI-only. A
// description stays on the OUTSIDE, where both vendors read it — inside the
// union it describes one branch rather than the field.
func nullable(prop map[string]any) map[string]any {
	inner := map[string]any{}
	for k, v := range prop {
		if k != "description" {
			inner[k] = v
		}
	}
	out := map[string]any{
		"anyOf": []any{inner, map[string]any{"type": "null"}},
	}
	if desc, ok := prop["description"]; ok {
		out["description"] = desc
	}
	return out
}
