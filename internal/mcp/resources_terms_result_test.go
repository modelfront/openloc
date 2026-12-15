package mcp

import (
	"encoding/json"
	"testing"

	"openloc/internal/terminology"
)

// The model reads the tool result as JSON. An import that wrote rows and then
// had to stop must say so there, or the model reports plain success and may
// send the same file again.
func TestTermImportResult_CarriesTheWarningOfAnImportThatStopped(t *testing.T) {
	warning := "The file could not be read after row 250. The rows before it were imported."
	raw, err := json.Marshal(termImportResult(7, "xlsx", terminology.ImportResult{
		Imported: 250, Terms: 500, Skipped: 2, Warning: warning,
	}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{
		"term_base_id": float64(7), "format": "xlsx",
		"imported": float64(250), "terms": float64(500), "skipped": float64(2),
		"warning": warning,
	}
	if len(got) != len(want) {
		t.Fatalf("result = %s, want the fields %v", raw, want)
	}
	for key, value := range want {
		if got[key] != value {
			t.Errorf("%s = %v, want %v (result %s)", key, got[key], value, raw)
		}
	}
}

func TestTermImportResult_HasNoWarningForAFullImport(t *testing.T) {
	raw, err := json.Marshal(termImportResult(7, "csv", terminology.ImportResult{Imported: 3}))
	if err != nil {
		t.Fatal(err)
	}
	var got map[string]any
	if err := json.Unmarshal(raw, &got); err != nil {
		t.Fatal(err)
	}
	if _, has := got["warning"]; has {
		t.Fatalf("result = %s, want no warning field", raw)
	}
}
