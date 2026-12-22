package reviewdoc

import (
	"bytes"
	"context"
	"errors"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"openloc/internal/parser"
)

func mustWriteXLSX(t *testing.T, tbl Table) []byte {
	t.Helper()
	out, err := WriteXLSX(tbl)
	if err != nil {
		t.Fatalf("WriteXLSX: %v", err)
	}
	return out
}

func mustReadXLSX(t *testing.T, content []byte) *Document {
	t.Helper()
	doc, err := ReadXLSX(context.Background(), content)
	if err != nil {
		t.Fatalf("ReadXLSX: %v", err)
	}
	return doc
}

// editXLSX opens content, lets edit change it the way a reviewer's Excel
// would, and saves it.
func editXLSX(t *testing.T, content []byte, edit func(f *excelize.File)) []byte {
	t.Helper()
	f, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	edit(f)
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

// A workbook nobody edited reads back as exactly the stored targets, and the
// comments it shows in the existing comments column never come back as the
// reviewer's.
func TestXLSXRoundTrip_UneditedFileChangesNothing(t *testing.T) {
	tbl, segs := sampleTable()
	doc := mustReadXLSX(t, mustWriteXLSX(t, tbl))

	if !doc.HasMeta || doc.Meta.JobID != 11 || doc.Meta.FileID != 22 || doc.Meta.TargetLanguage != "de" {
		t.Errorf("meta not read back: %+v (has %v)", doc.Meta, doc.HasMeta)
	}
	if doc.LastModifiedBy != "OpenLoc" {
		t.Errorf("lastModifiedBy = %q", doc.LastModifiedBy)
	}
	if doc.HeaderTargetLanguage != "de" {
		t.Errorf("heading language = %q, want de", doc.HeaderTargetLanguage)
	}
	if len(doc.Rows) != 3 || doc.Rows[2].Key != "para:3/a&b" || doc.Rows[1].Number != "1.1" {
		t.Fatalf("rows wrong: %+v", doc.Rows)
	}

	res := Match(doc, segs)
	if len(res.Rejected) != 0 {
		t.Fatalf("rejected %+v", res.Rejected)
	}
	want := []Update{
		{Key: "u1", Target: "Hallo Welt"},
		{Key: "u2", Target: segs[1].Target, TargetRich: segs[1].TargetRich},
		{Key: "para:3/a&b", Target: "Tom & Jerry <tag>"},
	}
	if !reflect.DeepEqual(res.Updates, want) {
		t.Errorf("updates\n got %+v\nwant %+v", res.Updates, want)
	}
	if len(res.Notes) != 0 {
		t.Errorf("notes = %+v, want none: existing comments are never read", res.Notes)
	}
}

// The workbook a reviewer opens: the Review sheet first, columns in the
// Word table's order, the key hidden, Target and Comment as text cells, tags
// in red, the existing comment shown, and the instructions on their own sheet.
func TestXLSXWrite_FileShape(t *testing.T) {
	tbl, _ := sampleTable()
	f, err := excelize.OpenReader(bytes.NewReader(mustWriteXLSX(t, tbl)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got := f.GetSheetList(); !reflect.DeepEqual(got, []string{sheetReview, sheetHowTo}) {
		t.Fatalf("sheets = %v", got)
	}
	if f.GetActiveSheetIndex() != 0 {
		t.Error("the Review sheet is not the active one")
	}
	rows, err := f.GetRows(sheetReview)
	must(t, err)
	if !reflect.DeepEqual(rows[0], xlsxHeaders[:]) {
		t.Errorf("header = %v", rows[0])
	}
	if got := rows[3]; got[colStatus] != "Locked (not imported)" || got[colEarlier] != "Bob: Brand name, keep it." || got[colKey] != "para:3/a&b" {
		t.Errorf("locked row = %q", got)
	}
	if rows[1][colMatch] != "MT, edited" || rows[2][colMatch] != "101%" {
		t.Errorf("match cells = %q, %q", rows[1][colMatch], rows[2][colMatch])
	}
	if visible, err := f.GetColVisible(sheetReview, "H"); err != nil || visible {
		t.Errorf("Key column visible = %v (%v)", visible, err)
	}
	for _, cell := range []string{"C2", "D2"} {
		id, err := f.GetCellStyle(sheetReview, cell)
		must(t, err)
		st, err := f.GetStyle(id)
		must(t, err)
		if st.NumFmt != 49 {
			t.Errorf("%s number format = %d, want 49 (text)", cell, st.NumFmt)
		}
	}
	runs, err := f.GetCellRichText(sheetReview, "C3")
	must(t, err)
	red := 0
	for _, r := range runs {
		if r.Font != nil && strings.EqualFold(r.Font.Color, tagColor) {
			red++
			if r.Text != "<1>" && r.Text != "</1>" && r.Text != "{2}" {
				t.Errorf("red run %q is not a tag label", r.Text)
			}
		}
	}
	if red != 3 {
		t.Errorf("%d red tag runs in C3, want 3: %+v", red, runs)
	}
	howTo, err := f.GetRows(sheetHowTo)
	must(t, err)
	if len(howTo) < 4 || howTo[0][0] != "Review: guide.docx" || !strings.HasPrefix(howTo[1][0], "en → de, exported 2026-11-13") {
		t.Errorf("instructions sheet = %q", howTo)
	}
}

// Excel offers to repair a sheet whose <col> entries are out of order, so the
// Review sheet lists its columns from A to H, one entry each, and each keeps
// its width, the text style on Target and Comment, and the hidden Key.
func TestXLSXWrite_ColsAscending(t *testing.T) {
	tbl, _ := sampleTable()
	content := mustWriteXLSX(t, tbl)
	sheet := part(t, content, "xl/worksheets/sheet1.xml")
	var got []int
	for _, m := range regexp.MustCompile(`<col min="(\d+)" max="(\d+)"`).FindAllStringSubmatch(sheet, -1) {
		lo, err := strconv.Atoi(m[1])
		must(t, err)
		hi, err := strconv.Atoi(m[2])
		must(t, err)
		if lo != hi {
			t.Errorf("col entry %d–%d spans columns, want one entry per column", lo, hi)
		}
		got = append(got, lo)
	}
	if want := []int{1, 2, 3, 4, 5, 6, 7, 8}; !reflect.DeepEqual(got, want) {
		t.Errorf("<col> order = %v, want %v", got, want)
	}

	f, err := excelize.OpenReader(bytes.NewReader(content))
	must(t, err)
	defer f.Close()
	for i, want := range xlsxWidths {
		name, err := excelize.ColumnNumberToName(i + 1)
		must(t, err)
		if w, err := f.GetColWidth(sheetReview, name); err != nil || w != want {
			t.Errorf("column %s width = %v (%v), want %v", name, w, err, want)
		}
		id, err := f.GetColStyle(sheetReview, name)
		must(t, err)
		st, err := f.GetStyle(id)
		must(t, err)
		if isText := st.NumFmt == 49; isText != (i == colTarget || i == colComment) {
			t.Errorf("column %s text style = %v", name, isText)
		}
		if visible, err := f.GetColVisible(sheetReview, name); err != nil || visible == (i == colKey) {
			t.Errorf("column %s visible = %v (%v)", name, visible, err)
		}
	}
}

// The reviewer's target edit, the Comment column and an Excel note come
// back; the note keeps its author.
func TestXLSXRead_ReviewerEdits(t *testing.T) {
	tbl, segs := sampleTable()
	edited := editXLSX(t, mustWriteXLSX(t, tbl), func(f *excelize.File) {
		must(t, f.SetCellStr(sheetReview, "C2", "Hallo, Welt"))
		must(t, f.SetCellStr(sheetReview, "D2", "comma please"))
		must(t, f.AddComment(sheetReview, excelize.Comment{Cell: "C3", Author: "Rita", Text: "Rita:\nGood"}))
		must(t, f.SetDocProps(&excelize.DocProperties{LastModifiedBy: "Rita"}))
	})
	doc := mustReadXLSX(t, edited)
	if doc.LastModifiedBy != "Rita" {
		t.Errorf("lastModifiedBy = %q", doc.LastModifiedBy)
	}
	res := Match(doc, segs)
	if len(res.Rejected) != 0 {
		t.Fatalf("rejected %+v", res.Rejected)
	}
	if res.Updates[0] != (Update{Key: "u1", Target: "Hallo, Welt"}) {
		t.Errorf("update = %+v", res.Updates[0])
	}
	want := []Note{{Key: "u1", Text: "comma please"}, {Key: "u2", Author: "Rita", Text: "Good"}}
	if !reflect.DeepEqual(res.Notes, want) {
		t.Errorf("notes\n got %+v\nwant %+v", res.Notes, want)
	}
}

// Sorting only some columns moves a source and target away from their key:
// those rows are rejected, never applied to the wrong segment. A whole-row
// sort keeps each row together and changes nothing.
func TestXLSXMatch_PartialSortRejectsRows(t *testing.T) {
	tbl, segs := sampleTable()
	content := mustWriteXLSX(t, tbl)
	swap := func(f *excelize.File, cols ...string) {
		for _, c := range cols {
			a, err := f.GetCellValue(sheetReview, c+"2")
			must(t, err)
			b, err := f.GetCellValue(sheetReview, c+"3")
			must(t, err)
			must(t, f.SetCellStr(sheetReview, c+"2", b))
			must(t, f.SetCellStr(sheetReview, c+"3", a))
		}
	}

	partial := Match(mustReadXLSX(t, editXLSX(t, content, func(f *excelize.File) { swap(f, "B", "C") })), segs)
	want := []Reject{{Key: "u1", Number: "1", Reason: RejectSourceChanged}, {Key: "u2", Number: "1.1", Reason: RejectSourceChanged}}
	if !reflect.DeepEqual(partial.Rejected, want) {
		t.Errorf("partial sort rejected %+v, want %+v", partial.Rejected, want)
	}
	if len(partial.Updates) != 1 {
		t.Errorf("updates = %+v, want only the untouched row", partial.Updates)
	}

	whole := Match(mustReadXLSX(t, editXLSX(t, content, func(f *excelize.File) { swap(f, "A", "B", "C", "D", "E", "F", "G", "H") })), segs)
	if len(whole.Rejected) != 0 || len(whole.Updates) != 3 {
		t.Errorf("whole-row sort: rejected %+v, updates %d", whole.Rejected, len(whole.Updates))
	}
}

// Columns are found by their header: an inserted column moves nothing, and
// without the Key column rows match by number and source.
func TestXLSXRead_ColumnsByHeader(t *testing.T) {
	tbl, segs := sampleTable()
	edited := editXLSX(t, mustWriteXLSX(t, tbl), func(f *excelize.File) {
		must(t, f.RemoveCol(sheetReview, "H"))
		must(t, f.InsertCols(sheetReview, "C", 1))
		must(t, f.SetCellStr(sheetReview, "C1", "Notes to self"))
		must(t, f.SetCellStr(sheetReview, "D2", "Hallo Welt!"))
	})
	doc := mustReadXLSX(t, edited)
	if doc.Rows[0].Key != "" || doc.Rows[0].Target != "Hallo Welt!" {
		t.Fatalf("row 1 = %+v", doc.Rows[0])
	}
	res := Match(doc, segs)
	if len(res.Rejected) != 0 || res.Updates[0] != (Update{Key: "u1", Target: "Hallo Welt!"}) {
		t.Errorf("rejected %+v, updates %+v", res.Rejected, res.Updates)
	}
}

// The existing comments column says it is read-only, and Excel refuses what
// a reviewer types there with a message that points to the Comment column.
// The rule covers that column only, so Target and Comment stay editable.
func TestXLSXWrite_ExistingCommentsReadOnly(t *testing.T) {
	tbl, _ := sampleTable()
	f, err := excelize.OpenReader(bytes.NewReader(mustWriteXLSX(t, tbl)))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()

	if got, err := f.GetCellValue(sheetReview, "G1"); err != nil || got != "Existing comments (read-only)" {
		t.Errorf("G1 = %q (%v)", got, err)
	}
	dvs, err := f.GetDataValidations(sheetReview)
	must(t, err)
	if len(dvs) != 1 {
		t.Fatalf("data validations = %d, want 1", len(dvs))
	}
	dv := dvs[0]
	if dv.Sqref != "G2:G1048576" || dv.Type != "textLength" || dv.Operator != "lessThanOrEqual" || dv.Formula1 != "0" || !dv.AllowBlank {
		t.Errorf("rule = sqref %q type %q operator %q formula %q blank %v", dv.Sqref, dv.Type, dv.Operator, dv.Formula1, dv.AllowBlank)
	}
	if !dv.ShowErrorMessage || dv.ErrorStyle == nil || *dv.ErrorStyle != "stop" || dv.Error == nil || !strings.Contains(*dv.Error, "Comment column (D)") {
		t.Errorf("error message not a stop pointing to Comment (D): %+v", dv)
	}
	howTo, err := f.GetRows(sheetHowTo)
	must(t, err)
	var line string
	for _, r := range howTo {
		if len(r) > 0 && strings.HasPrefix(r[0], "• Existing comments (read-only)") {
			line = r[0]
		}
	}
	if !strings.Contains(line, "not imported") {
		t.Errorf("instructions have no line on the read-only column: %q", howTo)
	}
}

// Text in the existing comments column is never read, under its current
// header or the older "Comments so far" one.
func TestXLSXRead_ExistingCommentsNeverRead(t *testing.T) {
	for _, header := range []string{"Existing comments (read-only)", "Comments so far"} {
		t.Run(header, func(t *testing.T) {
			tbl, segs := sampleTable()
			edited := editXLSX(t, mustWriteXLSX(t, tbl), func(f *excelize.File) {
				must(t, f.SetCellStr(sheetReview, "G1", header))
				must(t, f.SetCellStr(sheetReview, "G2", "Please check the brand name."))
			})
			res := Match(mustReadXLSX(t, edited), segs)
			if len(res.Rejected) != 0 || len(res.Notes) != 0 || len(res.Updates) != 3 {
				t.Errorf("rejected %+v, notes %+v, updates %d", res.Rejected, res.Notes, len(res.Updates))
			}
		})
	}
}

// Without its properties (Google Sheets drops them), the heading on the How
// to review sheet still names the language.
func TestXLSXRead_WithoutCustomProperties(t *testing.T) {
	tbl, _ := sampleTable()
	content := rewrite(t, mustWriteXLSX(t, tbl), map[string]func(string) *string{
		"docProps/custom.xml": func(string) *string { return nil },
	})
	doc := mustReadXLSX(t, content)
	if doc.HasMeta || doc.HeaderTargetLanguage != "de" {
		t.Errorf("has meta %v, heading language %q", doc.HasMeta, doc.HeaderTargetLanguage)
	}
}

// A workbook without a Source and Target header, or no workbook at all, is
// refused.
func TestXLSXRead_RefusesWhatIsNotAReviewFile(t *testing.T) {
	plain := excelize.NewFile()
	must(t, plain.SetCellStr("Sheet1", "A1", "Hello"))
	must(t, plain.SetCellStr("Sheet1", "B1", "Hallo"))
	buf, err := plain.WriteToBuffer()
	must(t, err)
	must(t, plain.Close())

	if _, err := ReadXLSX(context.Background(), buf.Bytes()); !errors.Is(err, ErrNotReviewFile) {
		t.Errorf("translated workbook: err = %v, want ErrNotReviewFile", err)
	}
	if _, err := ReadXLSX(context.Background(), []byte("not a zip")); !errors.Is(err, parser.ErrXLSXMalformed) {
		t.Errorf("garbage: err = %v, want ErrXLSXMalformed", err)
	}
}

// A segment longer than an Excel cell refuses the export; the existing
// comments are only shown, so they are cut instead.
func TestXLSXWrite_CellLimit(t *testing.T) {
	tbl, _ := sampleTable()
	long := strings.Repeat("a", excelize.TotalCellChars-1) + "😀" // one over, in UTF-16 units
	tbl.Rows[1].TargetRich = long
	var tooLong *CellTooLongError
	if _, err := WriteXLSX(tbl); !errors.As(err, &tooLong) || tooLong.Number != "1.1" {
		t.Errorf("err = %v, want CellTooLongError for 1.1", err)
	}

	tbl, _ = sampleTable()
	tbl.Rows[0].Comments = []Comment{{Author: "A", Text: long}}
	content := mustWriteXLSX(t, tbl)
	if doc := mustReadXLSX(t, content); len(doc.Rows) != 3 {
		t.Fatalf("rows = %d", len(doc.Rows))
	}
	f, err := excelize.OpenReader(bytes.NewReader(content))
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	got, err := f.GetCellValue(sheetReview, "G2")
	if err != nil {
		t.Fatal(err)
	}
	if utf16Len(got) != excelize.TotalCellChars || !strings.HasSuffix(got, "…") {
		t.Errorf("existing comments cell is %d units, ends %q", utf16Len(got), got[max(0, len(got)-4):])
	}
}

func TestCutUTF16(t *testing.T) {
	for _, c := range []struct {
		in   string
		max  int
		want string
	}{
		{"abc", 5, "abc"},
		{"abc", 2, "ab"},
		{"a😀b", 2, "a"}, // the emoji takes two units and is never split
		{"a😀b", 3, "a😀"},
	} {
		if got := cutUTF16(c.in, c.max); got != c.want {
			t.Errorf("cutUTF16(%q, %d) = %q, want %q", c.in, c.max, got, c.want)
		}
	}
}
