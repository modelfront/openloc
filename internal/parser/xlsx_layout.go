package parser

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"
)

// XLSXLayout is the uploader's answer for a workbook without language codes
// in row 1: the sheets to translate and, per sheet, the columns that hold the
// text, or none for every text cell of the sheet. Sheets left out are not
// read. Segments are keyed "<sheet>!<cell>", as in the cell mode, and the
// export writes each translation back into its own cell.
type XLSXLayout struct {
	Sheets []XLSXSheetLayout `json:"sheets"`
}

// XLSXSheetLayout is one sheet of an XLSXLayout.
type XLSXSheetLayout struct {
	Name string `json:"name"`
	// HeaderRow: row 1 names the columns and is not translated.
	HeaderRow bool `json:"header_row,omitempty"`
	// Columns are the letters ("B") of the columns to translate; none for
	// every text cell of the sheet.
	Columns []string `json:"columns,omitempty"`
	// TargetColumns, when set, make the sheet multilingual: Columns holds the
	// one source column and the export writes each language into its own
	// column (see xlsx_targets.go).
	TargetColumns []XLSXTargetColumn `json:"target_columns,omitempty"`
	// ContextColumn is the letter of a column whose cell describes the text
	// of its row: it becomes the context of the row's segments and is never
	// translated. Empty: no context column.
	ContextColumn string `json:"context_column,omitempty"`
	// LimitColumn is the letter of a column whose cell holds the most
	// characters the translation of its row may have: a whole number above 0
	// becomes the MaxLength of the row's segments, any other value means no
	// limit. It is never translated. Empty: no limit column.
	LimitColumn string `json:"limit_column,omitempty"`
}

// XLSXLayoutError is a layout the uploader can fix. Msg is shown as is and
// never quotes cell content.
type XLSXLayoutError struct{ Msg string }

func (e *XLSXLayoutError) Error() string { return e.Msg }

// XLSXNoTextError is a workbook, or the part of it the layout chose, with no
// text to translate. Msg is shown to the uploader as is.
type XLSXNoTextError struct{ Msg string }

func (e *XLSXNoTextError) Error() string { return e.Msg }

func layoutErrorf(format string, args ...any) error {
	return &XLSXLayoutError{Msg: fmt.Sprintf(format, args...)}
}

// ParseXLSXLayout decodes a layout and normalizes its columns. It does not
// check it against a workbook: see Validate.
func ParseXLSXLayout(raw []byte) (*XLSXLayout, error) {
	var l XLSXLayout
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, layoutErrorf("The Excel column layout is not valid JSON.")
	}
	l.Normalize()
	return &l, nil
}

// Normalize upper-cases the columns, drops repeats and normalizes the target
// columns.
func (l *XLSXLayout) Normalize() {
	for i := range l.Sheets {
		s := &l.Sheets[i]
		seen := map[string]bool{}
		cols := s.Columns[:0]
		for _, c := range s.Columns {
			c = strings.ToUpper(strings.TrimSpace(c))
			if !seen[c] {
				seen[c] = true
				cols = append(cols, c)
			}
		}
		s.Columns = cols
		s.ContextColumn = strings.ToUpper(strings.TrimSpace(s.ContextColumn))
		s.LimitColumn = strings.ToUpper(strings.TrimSpace(s.LimitColumn))
		if len(s.TargetColumns) > 0 {
			s.TargetColumns = NormalizeXLSXTargets(s.TargetColumns)
		}
	}
}

// Validate checks the layout against the workbook: at least one sheet, every
// sheet exists, is visible and is listed once, every column is a real one,
// and its target, context and limit columns pass their own checks. It runs
// checkXLSX, which reads the sheet list, and never opens the workbook.
func (l XLSXLayout) Validate(content []byte) (err error) {
	defer recoverXLSX(context.Background(), "xlsx layout", &err)
	if len(l.Sheets) == 0 {
		return layoutErrorf("Choose at least one sheet to translate.")
	}
	pkg, err := checkXLSX(content)
	if err != nil {
		return fmt.Errorf("xlsx layout: %w", err)
	}
	hidden := make(map[string]bool, len(pkg.sheets))
	for _, s := range pkg.sheets {
		hidden[s.name] = s.hidden
	}
	seen := map[string]bool{}
	for _, s := range l.Sheets {
		isHidden, exists := hidden[s.Name]
		if !exists {
			return layoutErrorf("The workbook has no sheet named %q.", s.Name)
		}
		if isHidden {
			return layoutErrorf("Sheet %q is hidden. Show it in Excel to translate it.", s.Name)
		}
		if seen[s.Name] {
			return layoutErrorf("Sheet %q is listed twice.", s.Name)
		}
		seen[s.Name] = true
		for _, c := range s.Columns {
			if !validColumn(c) {
				return layoutErrorf("Sheet %q: %q is not a column.", s.Name, c)
			}
		}
		if err := ValidateXLSXTargets(s.Columns, s.TargetColumns); err != nil {
			return layoutErrorf("Sheet %q: %s", s.Name, err.Error())
		}
		if err := ValidateXLSXContextColumn(s.ContextColumn, s.Columns, s.TargetColumns); err != nil {
			return layoutErrorf("Sheet %q: %s", s.Name, err.Error())
		}
		if err := ValidateXLSXLimitColumn(s.LimitColumn, s.ContextColumn, s.Columns, s.TargetColumns); err != nil {
			return layoutErrorf("Sheet %q: %s", s.Name, err.Error())
		}
	}
	return nil
}

func validColumn(col string) bool {
	n, err := excelize.ColumnNameToNumber(col)
	return err == nil && n >= 1 && n <= maxXLSXCols
}

// parseXLSXLayout returns a segment per text cell of the layout's sheets, in
// layout order and then row by row, left to right: the chosen columns' cells,
// or every cell of a sheet without any, below row 1 when it is a header.
func parseXLSXLayout(f *excelize.File, content []byte, l XLSXLayout, plainText bool) ([]Segment, error) {
	if reads, err := layoutReadsLanguageColumn(f, l); err != nil {
		return nil, err
	} else if reads {
		return nil, layoutErrorf("This workbook has language codes in row 1, so it is read by them. Upload it without a column layout.")
	}
	stringCells, err := xlsxStringCells(content)
	if err != nil {
		return nil, err
	}
	comments := newXLSXComments(f, content)
	var segments []Segment
	for _, s := range l.Sheets {
		cols := map[int]bool{}
		for _, c := range s.Columns {
			n, err := excelize.ColumnNameToNumber(c)
			if err != nil {
				return nil, layoutErrorf("Sheet %q: %q is not a column.", s.Name, c)
			}
			cols[n] = true
		}
		keep := func(row, col int) bool {
			return !(s.HeaderRow && row == 1) && (len(cols) == 0 || cols[col])
		}
		var info xlsxInfoColumns
		if info.context, err = layoutColumn(s.Name, s.ContextColumn); err != nil {
			return nil, err
		}
		if info.limit, err = layoutColumn(s.Name, s.LimitColumn); err != nil {
			return nil, err
		}
		if segments, err = appendTextCells(segments, f, s.Name, stringCells[s.Name], comments.sheetNotes(s.Name), keep, info, plainText); err != nil {
			return nil, err
		}
	}
	if len(segments) == 0 {
		return nil, &XLSXNoTextError{Msg: "The chosen sheets and columns hold no text to translate."}
	}
	return segments, nil
}

// layoutColumn is the 1-based number of a sheet's optional column letter; 0
// when there is none.
func layoutColumn(sheet, letter string) (int, error) {
	if letter == "" {
		return 0, nil
	}
	n, err := excelize.ColumnNameToNumber(letter)
	if err != nil {
		return 0, layoutErrorf("Sheet %q: %q is not a column.", sheet, letter)
	}
	return n, nil
}

// layoutReadsLanguageColumn reports a layout that would read a column headed
// by a language code in row 1 of the first sheet (the codes Parse reads
// without a layout) as source text: a chosen column there, or that whole
// sheet. Short headings such as "ID" or "SKU" read as codes too, so other
// columns stay choosable.
func layoutReadsLanguageColumn(f *excelize.File, l XLSXLayout) (bool, error) {
	sheets := f.GetSheetList()
	if len(sheets) == 0 {
		return false, nil
	}
	var first *XLSXSheetLayout
	for i := range l.Sheets {
		if l.Sheets[i].Name == sheets[0] {
			first = &l.Sheets[i]
		}
	}
	if first == nil {
		return false, nil
	}
	header, err := xlsxFirstRow(f, sheets[0])
	if err != nil {
		return false, err
	}
	sourceCol, targetCols, err := detectLanguageColumns(header)
	if err != nil {
		return false, nil
	}
	if len(first.Columns) == 0 {
		return true, nil
	}
	languages := map[int]bool{sourceCol: true}
	for _, col := range targetCols {
		languages[col] = true
	}
	for _, letter := range first.Columns {
		if n, err := excelize.ColumnNameToNumber(letter); err == nil && languages[n-1] {
			return true, nil
		}
	}
	return false, nil
}

// xlsxFirstRow is row 1 of a sheet, read as a stream: the rest of the sheet
// is not decoded.
func xlsxFirstRow(f *excelize.File, sheet string) ([]string, error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, fmt.Errorf("xlsx: rows of %q: %w", sheet, err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Error()
	}
	cols, err := rows.Columns()
	if err != nil {
		return nil, fmt.Errorf("xlsx: row 1 of %q: %w", sheet, err)
	}
	return cols, nil
}

// ValidateXLSXContextColumn checks a sheet's context column: a real column,
// and neither one of the columns to translate nor a target column. Empty is
// no context column.
func ValidateXLSXContextColumn(column string, columns []string, targets []XLSXTargetColumn) error {
	if column == "" {
		return nil
	}
	if !validColumn(column) {
		return layoutErrorf("%q is not a column, such as D.", column)
	}
	if slices.Contains(columns, column) {
		return layoutErrorf("Column %s is both translated and context. Choose one.", column)
	}
	for _, t := range targets {
		if t.Column == column {
			return layoutErrorf("Column %s is both a target and context. Choose one.", column)
		}
	}
	return nil
}

// ValidateXLSXLimitColumn checks a sheet's limit column: a real column, and
// none of the columns to translate, the target columns or the context column.
// Empty is no limit column.
func ValidateXLSXLimitColumn(column, contextColumn string, columns []string, targets []XLSXTargetColumn) error {
	if column == "" {
		return nil
	}
	if !validColumn(column) {
		return layoutErrorf("%q is not a column, such as E.", column)
	}
	if slices.Contains(columns, column) {
		return layoutErrorf("Column %s is both translated and the character limit. Choose one.", column)
	}
	for _, t := range targets {
		if t.Column == column {
			return layoutErrorf("Column %s is both a target and the character limit. Choose one.", column)
		}
	}
	if column == contextColumn {
		return layoutErrorf("Column %s is both context and the character limit. Choose one.", column)
	}
	return nil
}
