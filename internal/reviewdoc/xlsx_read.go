package reviewdoc

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/xuri/excelize/v2"

	"openloc/internal/parser"
	"openloc/internal/segnum"
)

// xlsxCols are the 0-based columns of the Review sheet the reader takes, -1
// when the sheet has none: a reviewer may delete or move columns.
type xlsxCols struct {
	number, source, target, comment, key int
}

// ReadXLSX reads an Excel review file. It opens the workbook through the
// parser's XLSX guards (size budget, grid check, encryption, a recovered
// panic), so a file that is not a usable workbook is one of parser's
// ErrXLSX* errors; one with no review sheet is ErrNotReviewFile. A cell
// reads as Excel shows it.
func ReadXLSX(ctx context.Context, content []byte) (*Document, error) {
	doc := &Document{SourceMustMatch: true}
	err := parser.WithXLSX(ctx, content, "review-xlsx-read", func(f *excelize.File) error {
		sheet, cols, err := findReviewSheet(f)
		if err != nil {
			return err
		}
		rowAt, err := readXLSXRows(f, sheet, cols, doc)
		if err != nil {
			return err
		}
		addXLSXComments(doc, rowAt, parser.XLSXSheetComments(f, content, sheet))
		readXLSXMeta(f, doc)
		doc.HeaderTargetLanguage = xlsxHeading(f, sheet)
		return nil
	})
	if err != nil {
		return nil, err
	}
	return doc, nil
}

// findReviewSheet is the first sheet whose row 1 has a Source and a Target
// header, with the columns its headers name.
func findReviewSheet(f *excelize.File) (string, xlsxCols, error) {
	for _, sheet := range f.GetSheetList() {
		header, err := firstRow(f, sheet)
		if err != nil {
			return "", xlsxCols{}, err
		}
		cols := xlsxCols{-1, -1, -1, -1, -1}
		for i, cell := range header {
			switch strings.ToLower(strings.TrimSpace(cell)) {
			case "#":
				cols.number = i
			case "source":
				cols.source = i
			case "target":
				cols.target = i
			case "comment":
				cols.comment = i
			case "key":
				cols.key = i
			}
		}
		if cols.source >= 0 && cols.target >= 0 {
			return sheet, cols, nil
		}
	}
	return "", xlsxCols{}, ErrNotReviewFile
}

func firstRow(f *excelize.File, sheet string) ([]string, error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, fmt.Errorf("%w: rows of %q: %v", parser.ErrXLSXMalformed, sheet, err)
	}
	defer rows.Close()
	if !rows.Next() {
		return nil, rows.Error()
	}
	return rows.Columns()
}

// readXLSXRows appends the sheet's rows below the header to doc and returns
// each one's index in doc.Rows by its 1-based row number. A row with none of
// the read cells filled is left out.
func readXLSXRows(f *excelize.File, sheet string, cols xlsxCols, doc *Document) (map[int]int, error) {
	rows, err := f.Rows(sheet)
	if err != nil {
		return nil, fmt.Errorf("%w: rows of %q: %v", parser.ErrXLSXMalformed, sheet, err)
	}
	defer rows.Close()
	rowAt := map[int]int{}
	for n := 1; rows.Next(); n++ {
		if n == 1 {
			continue
		}
		cells, err := rows.Columns()
		if err != nil {
			return nil, fmt.Errorf("%w: row %d of %q: %v", parser.ErrXLSXMalformed, n, sheet, err)
		}
		cell := func(i int) string {
			if i < 0 || i >= len(cells) {
				return ""
			}
			return cells[i]
		}
		row := DocRow{
			Key:     strings.TrimSpace(cell(cols.key)),
			Source:  cell(cols.source),
			Target:  cell(cols.target),
			Comment: cell(cols.comment),
		}
		number := strings.TrimSpace(cell(cols.number))
		if segnum.IsLabel(number) {
			row.Number = number
		}
		if number == "" && row.Key == "" && row.Source == "" && row.Target == "" && row.Comment == "" {
			continue
		}
		rowAt[n] = len(doc.Rows)
		doc.Rows = append(doc.Rows, row)
	}
	if err := rows.Error(); err != nil {
		return nil, fmt.Errorf("%w: rows of %q: %v", parser.ErrXLSXMalformed, sheet, err)
	}
	return rowAt, nil
}

// addXLSXComments gives each row the notes and threaded comments anchored in
// any of its cells, left to right.
func addXLSXComments(doc *Document, rowAt map[int]int, comments map[string][]parser.XLSXComment) {
	type anchored struct {
		col, row int
		list     []parser.XLSXComment
	}
	var all []anchored
	for ref, list := range comments {
		col, row, err := excelize.CellNameToCoordinates(ref)
		if err != nil {
			continue
		}
		all = append(all, anchored{col, row, list})
	}
	slices.SortFunc(all, func(a, b anchored) int {
		if a.row != b.row {
			return a.row - b.row
		}
		return a.col - b.col
	})
	for _, a := range all {
		i, ok := rowAt[a.row]
		if !ok {
			continue
		}
		for _, c := range a.list {
			doc.Rows[i].FileComments = append(doc.Rows[i].FileComments, Comment{Author: c.Author, Text: c.Text})
		}
	}
}

// readXLSXMeta reads the workbook's own properties and who saved it last.
// Properties that cannot be read count as dropped, as in a Word file.
func readXLSXMeta(f *excelize.File, doc *Document) {
	if props, err := f.GetCustomProps(); err == nil {
		for _, p := range props {
			doc.Meta.setProp(p.Name, fmt.Sprint(p.Value))
		}
		doc.HasMeta = doc.Meta.FileID != 0
	}
	if dp, err := f.GetDocProps(); err == nil && dp != nil {
		doc.LastModifiedBy = strings.TrimSpace(dp.LastModifiedBy)
	}
}

// xlsxHeading is the target language of the heading line, which the How to
// review sheet holds in its first rows; "" when no other sheet has one.
func xlsxHeading(f *excelize.File, reviewSheet string) string {
	for _, sheet := range f.GetSheetList() {
		if sheet == reviewSheet {
			continue
		}
		for r := 1; r <= 5; r++ {
			v, err := f.GetCellValue(sheet, fmt.Sprintf("A%d", r))
			if err != nil {
				break
			}
			if lang := headerLanguage(v); lang != "" {
				return lang
			}
		}
	}
	return ""
}
