package preview

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"openloc/internal/parser"
)

// previewWorkbook has two visible sheets and a hidden one. Sheet1 has a merged
// header, a bold filled cell and a row wider than the column cap.
func previewWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.SetCellValue("Sheet1", "A1", "Merged header"))
	must(f.MergeCell("Sheet1", "A1", "B1"))
	must(f.SetCellValue("Sheet1", "A2", "Bold <cell>"))
	bold, err := f.NewStyle(&excelize.Style{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{"FFEE00"}}})
	must(err)
	must(f.SetCellStyle("Sheet1", "A2", "A2", bold))
	wide, err := excelize.CoordinatesToCellName(maxSheetCols+5, 3)
	must(err)
	must(f.SetCellValue("Sheet1", wide, "Far right"))
	_, err = f.NewSheet("Sheet2")
	must(err)
	must(f.SetCellValue("Sheet2", "B2", "Second sheet"))
	_, err = f.NewSheet("Hidden")
	must(err)
	must(f.SetCellValue("Hidden", "A1", "Not shown"))
	must(f.SetSheetVisible("Hidden", false))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}

func TestRenderXLSX_SheetsStylesMergesAndCaps(t *testing.T) {
	wb := previewWorkbook(t)
	cells := map[parser.XLSXCell][]int64{{Sheet: "Sheet1", Cell: "A2"}: {7}}

	doc, err := RenderXLSX(context.Background(), wb, "", cells)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(doc.Sheets, ",") != "Sheet1,Sheet2" {
		t.Errorf("sheets = %v, want the visible ones only", doc.Sheets)
	}
	if doc.Sheet != "Sheet1" {
		t.Errorf("sheet = %q, want the first visible sheet holding a segment", doc.Sheet)
	}
	if !doc.Truncated {
		t.Error("a row wider than the column cap should mark the sheet truncated")
	}
	for _, want := range []string{
		`colspan="2"`, // the merged header
		`data-seg="7"`,
		"font-weight:bold",
		"background:#FFEE00",
		"Bold &lt;cell&gt;", // cell text is escaped
	} {
		if !strings.Contains(doc.HTML, want) {
			t.Errorf("rendered sheet lacks %s", want)
		}
	}
	if strings.Contains(doc.HTML, "Far right") {
		t.Error("a column past the cap was rendered")
	}

	// With no sheet asked for, the first visible sheet holding a segment.
	onSecond, err := RenderXLSX(context.Background(), wb, "", map[parser.XLSXCell][]int64{{Sheet: "Sheet2", Cell: "B2"}: {9}})
	if err != nil {
		t.Fatal(err)
	}
	if onSecond.Sheet != "Sheet2" {
		t.Errorf("sheet = %q, want Sheet2, the only one holding a segment", onSecond.Sheet)
	}

	// ?sheet= picks a visible sheet; a hidden or unknown one falls back.
	second, err := RenderXLSX(context.Background(), wb, "Sheet2", cells)
	if err != nil {
		t.Fatal(err)
	}
	if second.Sheet != "Sheet2" || !strings.Contains(second.HTML, "Second sheet") || second.Truncated {
		t.Errorf("Sheet2 = %+v", second)
	}
	hidden, err := RenderXLSX(context.Background(), wb, "Hidden", cells)
	if err != nil {
		t.Fatal(err)
	}
	if hidden.Sheet != "Sheet1" || strings.Contains(hidden.HTML, "Not shown") {
		t.Errorf("a hidden sheet was rendered: %q", hidden.Sheet)
	}
}

func TestRenderXLSX_RowCap(t *testing.T) {
	f := excelize.NewFile()
	for r := 1; r <= maxSheetRows+3; r++ {
		cell, _ := excelize.CoordinatesToCellName(1, r)
		if err := f.SetCellValue("Sheet1", cell, "row"); err != nil {
			t.Fatal(err)
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	f.Close()
	doc, err := RenderXLSX(context.Background(), buf.Bytes(), "", nil)
	if err != nil {
		t.Fatal(err)
	}
	if !doc.Truncated || strings.Count(doc.HTML, "<tr ") != maxSheetRows {
		t.Errorf("truncated = %v, rows = %d, want %d", doc.Truncated, strings.Count(doc.HTML, "<tr "), maxSheetRows)
	}
}
