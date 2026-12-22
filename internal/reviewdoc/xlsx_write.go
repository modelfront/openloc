package reviewdoc

import (
	"fmt"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/xuri/excelize/v2"

	"openloc/internal/inlinetag"
)

// Sheet names of the Excel review file.
const (
	sheetReview = "Review"
	sheetHowTo  = "How to review"
)

// The Review sheet's columns, in order, with their header labels. The reader
// finds each column by its label, so an inserted column moves nothing.
const (
	colNumber = iota
	colSource
	colTarget
	colComment
	colMatch
	colStatus
	colEarlier
	colKey
	xlsxColumns
)

// earlierHeader labels the column of the comments a segment already has. The
// import never reads it, and the name says so: a reviewer who writes there
// loses the text.
const earlierHeader = "Existing comments (read-only)"

var (
	xlsxHeaders = [xlsxColumns]string{"#", "Source", "Target", "Comment", "Match", "Status", earlierHeader, "Key"}
	xlsxWidths  = [xlsxColumns]float64{7, 50, 50, 30, 10, 20, 40, 12}
)

// xlsxInstructions is the How to review sheet, below the title and heading.
var xlsxInstructions = []string{
	"How to review:",
	"• Edit only the Target column, on the Review sheet.",
	"• Write remarks in the Comment column, or add Excel comments or notes.",
	hintTags,
	"• Do not change the Source and # columns. Do not add rows. You may delete rows you do not review.",
	"• You may sort and filter. To sort, click one cell of the table, not a column, so each row stays together.",
	hintLocked,
	hintMatch,
	"• " + earlierHeader + " shows the comments a segment already has. It is not imported, and Excel refuses typing there: write new remarks in the Comment column.",
	"• Save the file as .xlsx and send it back.",
}

// CellTooLongError: a row's source or target holds more than an Excel cell
// can (excelize.TotalCellChars UTF-16 units). Writing it would cut the text,
// and the cut target would come back as the reviewer's edit.
type CellTooLongError struct{ Number string }

func (e *CellTooLongError) Error() string {
	return fmt.Sprintf("segment %s is longer than an Excel cell holds (%d characters)", e.Number, excelize.TotalCellChars)
}

// xlsxStyles are the cell styles of the Review sheet.
type xlsxStyles struct {
	header, number, source, target, lockedTarget, comment, muted int
}

func newXLSXStyles(f *excelize.File) (xlsxStyles, error) {
	const textFormat = 49 // "@": Excel keeps what is typed as text
	top := func(wrap bool) *excelize.Alignment { return &excelize.Alignment{Vertical: "top", WrapText: wrap} }
	grey := excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{greyFill}}
	defs := []*excelize.Style{
		{Font: &excelize.Font{Bold: true}, Fill: excelize.Fill{Type: "pattern", Pattern: 1, Color: []string{headFill}}, Alignment: top(true)},
		{Fill: grey, Alignment: top(false), NumFmt: textFormat},
		{Fill: grey, Alignment: top(true), NumFmt: textFormat},
		{Alignment: top(true), NumFmt: textFormat},
		{Fill: grey, Alignment: top(true), NumFmt: textFormat},
		{Alignment: top(true), NumFmt: textFormat},
		{Font: &excelize.Font{Color: mutedText}, Fill: grey, Alignment: top(true), NumFmt: textFormat},
	}
	ids := make([]int, len(defs))
	for i, d := range defs {
		id, err := f.NewStyle(d)
		if err != nil {
			return xlsxStyles{}, fmt.Errorf("add style: %w", err)
		}
		ids[i] = id
	}
	return xlsxStyles{ids[0], ids[1], ids[2], ids[3], ids[4], ids[5], ids[6]}, nil
}

// WriteXLSX builds the Excel review file for t. The Review sheet is written
// with excelize's stream writer, row by row.
func WriteXLSX(t Table) (out []byte, err error) {
	if t.Meta.ExportedAt.IsZero() {
		t.Meta.ExportedAt = time.Now()
	}
	f := excelize.NewFile()
	defer func() {
		if cerr := f.Close(); cerr != nil && err == nil {
			err = fmt.Errorf("close review workbook: %w", cerr)
		}
	}()
	if err := f.SetSheetName(f.GetSheetName(0), sheetReview); err != nil {
		return nil, fmt.Errorf("name review sheet: %w", err)
	}
	st, err := newXLSXStyles(f)
	if err != nil {
		return nil, err
	}
	if err := writeReviewSheet(f, st, t.Rows); err != nil {
		return nil, err
	}
	if err := writeHowToSheet(f, t.Meta); err != nil {
		return nil, err
	}
	if err := writeXLSXProps(f, t.Meta); err != nil {
		return nil, err
	}
	f.SetActiveSheet(0)
	buf, err := f.WriteToBuffer()
	if err != nil {
		return nil, fmt.Errorf("write review workbook: %w", err)
	}
	return buf.Bytes(), nil
}

func writeReviewSheet(f *excelize.File, st xlsxStyles, rows []Row) error {
	// The stream writer writes the worksheet it opens on, so a rule added
	// before it ends up in the sheet.
	if err := addEarlierReadOnly(f); err != nil {
		return err
	}
	sw, err := f.NewStreamWriter(sheetReview)
	if err != nil {
		return fmt.Errorf("open review sheet: %w", err)
	}
	// The stream writer puts the column it set last first in <cols>, and Excel
	// offers to repair a sheet whose columns are out of order: set each column
	// fully, from the last to the first.
	for i := xlsxColumns - 1; i >= 0; i-- {
		if err := sw.SetColWidth(i+1, i+1, xlsxWidths[i]); err != nil {
			return fmt.Errorf("set column width: %w", err)
		}
		// A cell the reviewer fills in Target or Comment is text too.
		if i == colTarget || i == colComment {
			if err := sw.SetColStyle(i+1, i+1, st.comment); err != nil {
				return fmt.Errorf("set column style: %w", err)
			}
		}
		if i == colKey {
			if err := sw.SetColVisible(i+1, i+1, false); err != nil {
				return fmt.Errorf("hide key column: %w", err)
			}
		}
	}
	if err := sw.SetPanes(&excelize.Panes{Freeze: true, YSplit: 1, TopLeftCell: "A2", ActivePane: "bottomLeft"}); err != nil {
		return fmt.Errorf("freeze header: %w", err)
	}
	header := make([]any, xlsxColumns)
	for i, h := range xlsxHeaders {
		header[i] = excelize.Cell{StyleID: st.header, Value: h}
	}
	if err := sw.SetRow("A1", header); err != nil {
		return fmt.Errorf("write header: %w", err)
	}
	for i, r := range rows {
		cells, err := xlsxRow(st, r)
		if err != nil {
			return err
		}
		if err := sw.SetRow(fmt.Sprintf("A%d", i+2), cells); err != nil {
			return fmt.Errorf("write row %s: %w", r.Number, err)
		}
	}
	if err := sw.Flush(); err != nil {
		return fmt.Errorf("finish review sheet: %w", err)
	}
	return nil
}

// xlsxRow is one segment's cells, in column order.
func xlsxRow(st xlsxStyles, r Row) ([]any, error) {
	tbl := inlinetag.NewTable()
	source := inlinetag.EncodeWith(tbl, r.SourceRich)
	target := inlinetag.EncodeWith(tbl, r.TargetRich)
	if utf16Len(source) > excelize.TotalCellChars || utf16Len(target) > excelize.TotalCellChars {
		return nil, &CellTooLongError{Number: r.Number}
	}
	targetStyle := st.target
	if r.Locked {
		targetStyle = st.lockedTarget
	}
	cells := make([]any, xlsxColumns)
	cells[colNumber] = excelize.Cell{StyleID: st.number, Value: r.Number}
	cells[colSource] = excelize.Cell{StyleID: st.source, Value: chipCell(source, tbl)}
	cells[colTarget] = excelize.Cell{StyleID: targetStyle, Value: chipCell(target, tbl)}
	cells[colComment] = excelize.Cell{StyleID: st.comment}
	cells[colMatch] = excelize.Cell{StyleID: st.muted, Value: r.Match}
	cells[colStatus] = excelize.Cell{StyleID: st.muted, Value: statusLabel(r)}
	cells[colEarlier] = excelize.Cell{StyleID: st.muted, Value: earlierComments(r.Comments)}
	cells[colKey] = excelize.Cell{Value: r.Key}
	return cells, nil
}

// chipCell is chip text as a cell value: the plain string, or rich text with
// each tag label in the tag colour.
func chipCell(chips string, tbl *inlinetag.Table) any {
	parts := inlinetag.Split(chips, tbl)
	labels := false
	for _, p := range parts {
		labels = labels || p.Label
	}
	if !labels {
		return chips
	}
	runs := make([]excelize.RichTextRun, 0, len(parts))
	for _, p := range parts {
		run := excelize.RichTextRun{Text: p.Text}
		if p.Label {
			run.Font = &excelize.Font{Color: tagColor, Bold: true}
		}
		runs = append(runs, run)
	}
	return runs
}

// addEarlierReadOnly makes Excel refuse what a reviewer types in the existing
// comments column: a data validation that allows only an empty cell. The
// cells written with the sheet keep their text, because Excel checks only
// what is typed, and sorting and filtering still work, which sheet protection
// would stop. A paste goes past the rule; the import ignores the column anyway.
func addEarlierReadOnly(f *excelize.File) error {
	col, err := excelize.ColumnNumberToName(colEarlier + 1)
	if err != nil {
		return fmt.Errorf("name existing comments column: %w", err)
	}
	comment, err := excelize.ColumnNumberToName(colComment + 1)
	if err != nil {
		return fmt.Errorf("name comment column: %w", err)
	}
	dv := excelize.NewDataValidation(true)
	dv.Sqref = fmt.Sprintf("%s2:%s%d", col, col, excelize.TotalRows)
	dv.Type, dv.Operator, dv.Formula1 = "textLength", "lessThanOrEqual", "0"
	dv.SetError(excelize.DataValidationErrorStyleStop, "Read-only column",
		fmt.Sprintf("Existing comments are not imported. Write your comment in the %s column (%s).", xlsxHeaders[colComment], comment))
	if err := f.AddDataValidation(sheetReview, dv); err != nil {
		return fmt.Errorf("make existing comments read-only: %w", err)
	}
	return nil
}

// earlierComments is the existing comments cell: one line per comment, "Name:
// text", cut to what a cell holds. The import never reads it.
func earlierComments(comments []Comment) string {
	lines := make([]string, 0, len(comments))
	for _, c := range comments {
		author := c.Author
		if author == "" {
			author = "OpenLoc"
		}
		lines = append(lines, author+": "+strings.ReplaceAll(c.Text, "\n", " "))
	}
	s := strings.Join(lines, "\n")
	if utf16Len(s) <= excelize.TotalCellChars {
		return s
	}
	return cutUTF16(s, excelize.TotalCellChars-1) + "…"
}

func writeHowToSheet(f *excelize.File, m Meta) error {
	if _, err := f.NewSheet(sheetHowTo); err != nil {
		return fmt.Errorf("add instructions sheet: %w", err)
	}
	lines := append([]string{"Review: " + m.FileName, headingLine(m), ""}, xlsxInstructions...)
	for i, line := range lines {
		if err := f.SetCellStr(sheetHowTo, fmt.Sprintf("A%d", i+1), line); err != nil {
			return fmt.Errorf("write instructions: %w", err)
		}
	}
	if err := f.SetColWidth(sheetHowTo, "A", "A", 140); err != nil {
		return fmt.Errorf("set instructions width: %w", err)
	}
	return nil
}

func writeXLSXProps(f *excelize.File, m Meta) error {
	ts := m.ExportedAt.UTC().Format(time.RFC3339)
	if err := f.SetDocProps(&excelize.DocProperties{
		Title: "Review: " + m.FileName, Creator: "OpenLoc", LastModifiedBy: "OpenLoc", Created: ts, Modified: ts,
	}); err != nil {
		return fmt.Errorf("set document properties: %w", err)
	}
	for _, p := range metaProps(m) {
		if err := f.SetCustomProps(excelize.CustomProperty{Name: p.name, Value: p.val}); err != nil {
			return fmt.Errorf("set property %s: %w", p.name, err)
		}
	}
	return nil
}

// utf16Len is the length of s in UTF-16 units, the way Excel counts a cell.
func utf16Len(s string) int {
	n := 0
	for _, r := range s {
		n += utf16.RuneLen(r)
	}
	return n
}

// cutUTF16 is the longest start of s that is at most max UTF-16 units,
// never splitting a character.
func cutUTF16(s string, max int) string {
	n := 0
	for i, r := range s {
		if n += utf16.RuneLen(r); n > max {
			return s[:i]
		}
	}
	return s
}
