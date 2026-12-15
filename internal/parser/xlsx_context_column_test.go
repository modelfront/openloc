package parser

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// contextsByKey is each segment's context, keyed by its cell.
func contextsByKey(segs []Segment) map[string]string {
	out := make(map[string]string, len(segs))
	for _, s := range segs {
		out[s.Key] = s.Context
	}
	return out
}

// The context column's cell in a segment's row is that segment's context; a
// row with an empty context cell has none.
func TestXLSXContextColumn_IsEachRowsContext(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Products", HeaderRow: true, Columns: []string{"B"}, ContextColumn: "C"}}}
	segs, err := XLSX{Layout: l}.Parse(layoutWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := segmentKeys(segs), "Products!B2=Blue chair|Products!B3=Red table"; got != want {
		t.Errorf("segments %q, want %q", got, want)
	}
	if got := contextsByKey(segs); got["Products!B2"] != "Bestseller" || got["Products!B3"] != "" {
		t.Errorf("contexts %v, want Bestseller for B2 and none for B3", got)
	}
}

// With no columns chosen the whole sheet is read, but never the context
// column: its text is context, not text to translate.
func TestXLSXContextColumn_IsNeverTranslated(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Products", HeaderRow: true, ContextColumn: "c"}}}
	l.Normalize()
	segs, err := XLSX{Layout: l}.Parse(layoutWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if got, want := segmentKeys(segs), "Products!A2=P-1|Products!B2=Blue chair|Products!A3=P-2|Products!B3=Red table|Products!A4=P-3"; got != want {
		t.Errorf("segments %q, want %q", got, want)
	}
	if got := contextsByKey(segs); got["Products!A2"] != "Bestseller" || got["Products!B2"] != "Bestseller" {
		t.Errorf("contexts %v, want Bestseller for both cells of row 2", got)
	}
}

// The export writes the translations and leaves the context column as it was.
func TestXLSXContextColumn_ExportKeepsIt(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Products", HeaderRow: true, Columns: []string{"B"}, ContextColumn: "C"}}}
	out, err := XLSX{Layout: l}.ReconstructForLang(context.Background(), layoutWorkbook(t),
		map[string]string{"Products!B2": "Chaise bleue"}, ExportLangs{Target: "fr"})
	if err != nil {
		t.Fatalf("ReconstructForLang: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"B2": "Chaise bleue", "C2": "Bestseller"} {
		if got, _ := f.GetCellValue("Products", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
}

func TestXLSXContextColumn_Validate(t *testing.T) {
	content := layoutWorkbook(t)
	for name, tc := range map[string]struct {
		sheet XLSXSheetLayout
		want  string
	}{
		"not a column":         {XLSXSheetLayout{Name: "Products", ContextColumn: "C1"}, "is not a column"},
		"also translated":      {XLSXSheetLayout{Name: "Products", Columns: []string{"B", "C"}, ContextColumn: "C"}, "both translated and context"},
		"also a target column": {XLSXSheetLayout{Name: "Products", Columns: []string{"B"}, ContextColumn: "C", TargetColumns: []XLSXTargetColumn{{Language: "fr", Column: "C"}}}, "both a target and context"},
	} {
		t.Run(name, func(t *testing.T) {
			err := XLSXLayout{Sheets: []XLSXSheetLayout{tc.sheet}}.Validate(content)
			var layoutErr *XLSXLayoutError
			if !errors.As(err, &layoutErr) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate = %v, want a layout error containing %q", err, tc.want)
			}
		})
	}
	ok := XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Products", Columns: []string{"B"}, ContextColumn: "C"}}}
	if err := ok.Validate(content); err != nil {
		t.Errorf("Validate of a valid context column = %v", err)
	}
}
