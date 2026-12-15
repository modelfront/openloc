package ai

import (
	"fmt"

	"openloc/internal/ptr"
	"openloc/pkg/extsdk"
)

// Tunable parameters: a model's settings, as its integration describes them,
// and an MT engine's options (internal/mtengine). Stored as a JSON object
// keyed by ParamDef.Key and checked here on save.

// ParamType is the input kind a ParamDef expects (drives both the editor control
// and validation).
type ParamType string

const (
	ParamNumber  ParamType = "number"  // float, min ≤ v ≤ max
	ParamInteger ParamType = "integer" // whole number, min ≤ v ≤ max
	ParamBoolean ParamType = "boolean"
	ParamEnum    ParamType = "enum" // one of Options[].Value
	// Free text, for identifiers only a provider can validate — a DeepL glossary
	// id, say. No LLM parameter uses it; MT engine options do (internal/mtengine).
	ParamString ParamType = "string"
)

// ParamOption is a selectable value for an enum parameter.
type ParamOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}

// ParamDef describes one tunable parameter: how to render + validate it.
type ParamDef struct {
	Key     string        `json:"key"`
	Label   string        `json:"label"`
	Type    ParamType     `json:"type"`
	Min     *float64      `json:"min,omitempty"`
	Max     *float64      `json:"max,omitempty"`
	Step    *float64      `json:"step,omitempty"`
	Options []ParamOption `json:"options,omitempty"`
	// Default is the value an unset parameter falls back to, when it is
	// ours (the batch limits); nil when the provider decides.
	Default     *float64 `json:"default,omitempty"`
	Description string   `json:"description"`
}

// f points at a float64: the bounds in the parameter tables.
var f = ptr.To[float64]

// ParamsFrom is an integration's parameter list in the core's types.
func ParamsFrom(in []extsdk.ParamDef) []ParamDef {
	out := make([]ParamDef, 0, len(in))
	for _, d := range in {
		opts := make([]ParamOption, 0, len(d.Options))
		for _, o := range d.Options {
			opts = append(opts, ParamOption{Value: o.Value, Label: o.Label})
		}
		if len(opts) == 0 {
			opts = nil
		}
		out = append(out, ParamDef{
			Key: d.Key, Label: d.Label, Type: ParamType(d.Type), Min: d.Min, Max: d.Max, Step: d.Step,
			Options: opts, Default: d.Default, Description: d.Description,
		})
	}
	return out
}

// ValidateParams type- and range-checks a settings object against the
// parameters its subject accepts, rejecting unknown keys. `subject` names what
// does the rejecting, in the user's vocabulary ("Opus 5 model", "DeepL
// engine"). Returns a client-safe message; "" means valid.
//
// Shared with the MT engine options catalog (internal/mtengine), which is the
// same problem — a per-provider set of tunables stored as JSON and validated on
// save — with a different catalog behind it.
func ValidateParams(params []ParamDef, cfg map[string]any, subject string) string {
	if len(cfg) == 0 {
		return ""
	}
	defs := make(map[string]ParamDef, len(params))
	for _, d := range params {
		defs[d.Key] = d
	}
	for key, raw := range cfg {
		d, ok := defs[key]
		if !ok {
			return fmt.Sprintf("%q is not a setting the %s accepts", key, subject)
		}
		if msg := validateParam(d, raw); msg != "" {
			return msg
		}
	}
	return ""
}

// validateParam type- and range-checks one value against its definition.
func validateParam(d ParamDef, raw any) string {
	switch d.Type {
	case ParamBoolean:
		if _, ok := raw.(bool); !ok {
			return fmt.Sprintf("%s must be true or false", d.Label)
		}
	case ParamEnum:
		s, ok := raw.(string)
		if !ok || !enumHas(d.Options, s) {
			return fmt.Sprintf("%s has an invalid value", d.Label)
		}
	case ParamString:
		// Only the shape is ours to check — the value is an identifier the
		// provider issued, and it is the provider that knows whether it exists.
		if _, ok := raw.(string); !ok {
			return fmt.Sprintf("%s must be text", d.Label)
		}
	case ParamNumber, ParamInteger:
		// JSON numbers decode to float64.
		n, ok := raw.(float64)
		if !ok {
			return fmt.Sprintf("%s must be a number", d.Label)
		}
		if d.Type == ParamInteger && n != float64(int64(n)) {
			return fmt.Sprintf("%s must be a whole number", d.Label)
		}
		if d.Min != nil && n < *d.Min {
			return fmt.Sprintf("%s must be ≥ %v", d.Label, *d.Min)
		}
		if d.Max != nil && n > *d.Max {
			return fmt.Sprintf("%s must be ≤ %v", d.Label, *d.Max)
		}
	}
	return ""
}

func numSetting(cfg map[string]any, key string) (float64, bool) {
	v, ok := cfg[key].(float64)
	return v, ok
}

func enumHas(opts []ParamOption, v string) bool {
	for _, o := range opts {
		if o.Value == v {
			return true
		}
	}
	return false
}
