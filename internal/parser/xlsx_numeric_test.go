package parser

import (
	"bytes"
	"testing"

	"github.com/xuri/excelize/v2"
)

// A numeric source cell imports as the text Excel shows for it. Excel keeps
// 15 significant digits, so a long whole number is stored zero-filled past
// them, and it imports as those digits, not in scientific notation.
func TestXLSXParse_NumericSourceCells(t *testing.T) {
	f := excelize.NewFile()
	t.Cleanup(func() { _ = f.Close() })
	const sheet = "Sheet1"
	cells := map[string]any{
		"A1": "en", "B1": "fr",
		"A2": int64(1234567890123450000), // 19 digits, zero-filled after 15
		"A3": 42,
		"A4": 2.5,
	}
	for cell, v := range cells {
		if err := f.SetCellValue(sheet, cell, v); err != nil {
			t.Fatalf("SetCellValue %s: %v", cell, err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatalf("write: %v", err)
	}

	segments, err := XLSX{}.Parse(buf.Bytes())
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	want := []string{"1234567890123450000", "42", "2.5"}
	if len(segments) != len(want) {
		t.Fatalf("got %d segments, want %d", len(segments), len(want))
	}
	for i, w := range want {
		if segments[i].Text != w {
			t.Errorf("segment %d = %q, want %q", i, segments[i].Text, w)
		}
	}
}
