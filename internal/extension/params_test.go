package extension_test

import (
	"encoding/json"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

func TestCheckParams(t *testing.T) {
	zero, ten := 0.0, 10.0
	defs := []extsdk.ParamDef{
		{Key: "formality", Type: extsdk.ParamEnum, Options: []extsdk.ParamOption{{Value: "more"}, {Value: "less"}}},
		{Key: "preserve", Type: extsdk.ParamBoolean},
		{Key: "glossary", Type: extsdk.ParamString},
		{Key: "temperature", Type: extsdk.ParamNumber, Min: &zero, Max: &ten},
		{Key: "count", Type: extsdk.ParamInteger, Min: &zero},
	}
	// As a saved engine row decodes: JSON numbers are float64.
	var ok map[string]any
	if err := json.Unmarshal([]byte(`{"formality":"more","preserve":false,"glossary":"g1","temperature":0.5,"count":3,"model":null}`), &ok); err != nil {
		t.Fatal(err)
	}
	if err := extension.CheckParams(defs, ok); err != nil {
		t.Fatalf("valid options: %v", err)
	}
	if err := extension.CheckParams(nil, nil); err != nil {
		t.Fatalf("no options: %v", err)
	}

	for _, c := range []struct {
		values map[string]any
		want   string
	}{
		{map[string]any{"unknown": "x"}, `"unknown" is not defined`},
		{map[string]any{"formality": "formal"}, `"formality" must be one of its options`},
		{map[string]any{"formality": 1.0}, `"formality" must be one of its options`},
		{map[string]any{"preserve": "true"}, `"preserve" must be true or false`},
		{map[string]any{"glossary": 3.0}, `"glossary" must be text`},
		{map[string]any{"temperature": "0.5"}, `"temperature" must be a number`},
		{map[string]any{"temperature": 10.5}, `"temperature" is out of range`},
		{map[string]any{"count": -1.0}, `"count" is out of range`},
		{map[string]any{"count": 2.5}, `"count" must be a whole number`},
	} {
		err := extension.CheckParams(defs, c.values)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("CheckParams(%v) = %v, want %q", c.values, err, c.want)
		}
	}
}
