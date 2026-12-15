package parser

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"
)

// limitWorkbook is one sheet, Strings: text in B, context in C and a limit
// cell in D that is a number, a number shown with decimals, text, a fraction,
// zero, a negative, a number with a thousands separator, or empty.
func limitWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.SetSheetName("Sheet1", "Strings"))
	for cell, v := range map[string]any{
		"A1": "Key", "B1": "English", "C1": "Where", "D1": "Max",
		"A2": "ok", "B2": "Save", "C2": "Button", "D2": 10,
		"A3": "decimals", "B3": "Cancel", "D3": 30,
		"A4": "text", "B4": "Close", "D4": "short",
		"A5": "fraction", "B5": "Open", "D5": 12.5,
		"A6": "zero", "B6": "Delete", "D6": 0,
		"A7": "negative", "B7": "Rename", "D7": -5,
		"A8": "typed", "B8": "Share", "D8": " 20 ",
		"A9": "thousands", "B9": "Export", "D9": "1,000",
		"A10": "empty", "B10": "Import",
	} {
		must(f.SetCellValue("Strings", cell, v))
	}
	twoDecimals, err := f.NewStyle(&excelize.Style{NumFmt: 2})
	must(err)
	must(f.SetCellStyle("Strings", "D3", "D3", twoDecimals))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}

func limitsByKey(segs []Segment) map[string]int {
	out := make(map[string]int, len(segs))
	for _, s := range segs {
		out[s.Key] = s.MaxLength
	}
	return out
}

// The limit column's cell is the MaxLength of its row's segments when it holds
// a whole number above 0, as a number or as typed text, with or without
// decimals in its format. Any other cell means no limit, and never an error.
func TestXLSXLimitColumn_IsEachRowsMaxLength(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Strings", HeaderRow: true, Columns: []string{"B"}, ContextColumn: "C", LimitColumn: "D"}}}
	segs, err := XLSX{Layout: l}.Parse(limitWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := map[string]int{
		"Strings!B2": 10, "Strings!B3": 30, "Strings!B4": 0, "Strings!B5": 0, "Strings!B6": 0,
		"Strings!B7": 0, "Strings!B8": 20, "Strings!B9": 0, "Strings!B10": 0,
	}
	got := limitsByKey(segs)
	if len(got) != len(want) {
		t.Fatalf("segments %v, want the %d cells of column B", got, len(want))
	}
	for key, limit := range want {
		if got[key] != limit {
			t.Errorf("%s: MaxLength %d, want %d", key, got[key], limit)
		}
	}
	if c := contextsByKey(segs)["Strings!B2"]; c != "Button" {
		t.Errorf("context of B2 %q, want Button: the limit column must not replace the context column", c)
	}
}

// With no columns chosen the whole sheet is read, but never the limit column,
// and every cell of a row gets the row's limit.
func TestXLSXLimitColumn_IsNeverTranslated(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Strings", HeaderRow: true, LimitColumn: "d"}}}
	l.Normalize()
	segs, err := XLSX{Layout: l}.Parse(limitWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	got := limitsByKey(segs)
	for key := range got {
		if strings.HasPrefix(key, "Strings!D") {
			t.Errorf("%s is a segment: the limit column is not text to translate", key)
		}
	}
	if got["Strings!A2"] != 10 || got["Strings!B2"] != 10 || got["Strings!C2"] != 10 {
		t.Errorf("limits %v, want 10 on every cell of row 2", got)
	}
	if _, ok := got["Strings!A4"]; !ok {
		t.Errorf("segments %v: row 4, whose limit cell is text, must still be read", got)
	}
}

// A workbook read without a limit column gives no segment a limit.
func TestXLSXLimitColumn_NoneWithoutIt(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Strings", HeaderRow: true, Columns: []string{"B"}}}}
	segs, err := XLSX{Layout: l}.Parse(limitWorkbook(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	for key, limit := range limitsByKey(segs) {
		if limit != 0 {
			t.Errorf("%s: MaxLength %d without a limit column", key, limit)
		}
	}
}

func TestLimitValue(t *testing.T) {
	for cell, want := range map[string]int{
		"30": 30, "30.0": 30, "30.00": 30, "1": 1, "007": 7, "2147483647": 2147483647,
		"": 0, "0": 0, "0.0": 0, "-5": 0, "+5": 0, "12.5": 0, "30.": 0, ".0": 0, "1,000": 0, "30,0": 0,
		"1e3": 0, "thirty": 0, "30 chars": 0, "2147483648": 0, "99999999999": 0, "３０": 0,
	} {
		if got := limitValue(cell); got != want {
			t.Errorf("limitValue(%q) = %d, want %d", cell, got, want)
		}
	}
}

// The export writes the translations and leaves the limit column as it was.
func TestXLSXLimitColumn_ExportKeepsIt(t *testing.T) {
	l := &XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Strings", HeaderRow: true, Columns: []string{"B"}, LimitColumn: "D"}}}
	out, err := XLSX{Layout: l}.ReconstructForLang(context.Background(), limitWorkbook(t),
		map[string]string{"Strings!B2": "Enregistrer"}, ExportLangs{Target: "fr"})
	if err != nil {
		t.Fatalf("ReconstructForLang: %v", err)
	}
	f, err := excelize.OpenReader(bytes.NewReader(out))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	for cell, want := range map[string]string{"B2": "Enregistrer", "D2": "10", "D4": "short"} {
		if got, _ := f.GetCellValue("Strings", cell); got != want {
			t.Errorf("%s = %q, want %q", cell, got, want)
		}
	}
}

func TestXLSXLimitColumn_Validate(t *testing.T) {
	content := limitWorkbook(t)
	for name, tc := range map[string]struct {
		sheet XLSXSheetLayout
		want  string
	}{
		"not a column":         {XLSXSheetLayout{Name: "Strings", LimitColumn: "D1"}, "is not a column"},
		"also translated":      {XLSXSheetLayout{Name: "Strings", Columns: []string{"B", "D"}, LimitColumn: "D"}, "both translated and the character limit"},
		"also a target column": {XLSXSheetLayout{Name: "Strings", Columns: []string{"B"}, LimitColumn: "D", TargetColumns: []XLSXTargetColumn{{Language: "fr", Column: "D"}}}, "both a target and the character limit"},
		"also the context":     {XLSXSheetLayout{Name: "Strings", Columns: []string{"B"}, ContextColumn: "C", LimitColumn: "C"}, "both context and the character limit"},
	} {
		t.Run(name, func(t *testing.T) {
			err := XLSXLayout{Sheets: []XLSXSheetLayout{tc.sheet}}.Validate(content)
			var layoutErr *XLSXLayoutError
			if !errors.As(err, &layoutErr) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("Validate = %v, want a layout error containing %q", err, tc.want)
			}
		})
	}
	ok := XLSXLayout{Sheets: []XLSXSheetLayout{{Name: "Strings", Columns: []string{"B"}, ContextColumn: "C", LimitColumn: "D"}}}
	if err := ok.Validate(content); err != nil {
		t.Errorf("Validate of a valid limit column = %v", err)
	}
}
