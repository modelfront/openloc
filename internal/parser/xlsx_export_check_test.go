package parser

import (
	"testing"

	"github.com/xuri/excelize/v2"
)

func workbook(t *testing.T, rows ...[]string) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for r, row := range rows {
		for c, v := range row {
			cell, _ := excelize.CoordinatesToCellName(c+1, r+1)
			if err := f.SetCellValue("Sheet1", cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func TestXLSXExportProblem(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content []byte
		targets []string
		problem bool
	}{
		{"no language codes: cells in place", workbook(t, []string{"Product", "Description"}, []string{"Mug", "Keeps coffee hot."}), []string{"de", "fr"}, false},
		{"one language code in row 1", workbook(t, []string{"en", "Notes"}, []string{"Hello", "x"}), []string{"de"}, true},
		{"language columns with the target", workbook(t, []string{"en", "de"}, []string{"Hello", ""}), []string{"de"}, false},
		{"language columns without the target", workbook(t, []string{"en", "es"}, []string{"Hello", ""}), []string{"de"}, true},
		{"one of two targets missing", workbook(t, []string{"en", "de"}, []string{"Hello", ""}), []string{"de", "fr"}, true},
	} {
		msg, err := XLSXExportProblem(tc.content, tc.targets)
		if err != nil {
			t.Fatalf("%s: %v", tc.name, err)
		}
		if (msg != "") != tc.problem {
			t.Errorf("%s: problem %q, want problem=%v", tc.name, msg, tc.problem)
		}
	}
}
