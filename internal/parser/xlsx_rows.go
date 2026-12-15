package parser

import (
	"context"
	"fmt"
	"iter"
	"strings"

	"github.com/xuri/excelize/v2"
)

// XLSXBook is an open workbook read as a table: rows of cell text, the form
// an import of records (terms) reads. Parse reads a workbook as segments.
type XLSXBook struct{ f *excelize.File }

// WithXLSXBook opens a workbook with the same checks as Parse and runs fn on
// it, turning an excelize panic into an error. The book is valid only inside
// fn, so a Rows sequence must be consumed there.
func WithXLSXBook(ctx context.Context, content []byte, op string, fn func(XLSXBook) error) error {
	return WithXLSX(ctx, content, op, func(f *excelize.File) error { return fn(XLSXBook{f: f}) })
}

// VisibleSheets lists the sheets a user sees in Excel, in tab order.
func (b XLSXBook) VisibleSheets() ([]string, error) {
	var out []string
	for _, name := range b.f.GetSheetList() {
		visible, err := b.f.GetSheetVisible(name)
		if err != nil {
			return nil, fmt.Errorf("xlsx: sheet %q visibility: %w", name, err)
		}
		if visible {
			out = append(out, name)
		}
	}
	return out, nil
}

// Rows yields the rows of sheet top to bottom, each as its cells' text the
// way Excel shows it, left to right. A row is as long as its last filled
// cell, so rows differ in length. A read error is the last pair yielded.
func (b XLSXBook) Rows(sheet string) iter.Seq2[[]string, error] {
	return func(yield func([]string, error) bool) {
		rows, err := b.f.Rows(sheet)
		if err != nil {
			yield(nil, fmt.Errorf("xlsx: rows of %q: %w", sheet, err))
			return
		}
		defer rows.Close()
		n := 0
		for rows.Next() {
			n++
			cells, err := rows.Columns()
			if err != nil {
				yield(nil, fmt.Errorf("xlsx: row %d of %q: %w", n, sheet, err))
				return
			}
			if !yield(cells, nil) {
				return
			}
		}
		if err := rows.Error(); err != nil {
			yield(nil, fmt.Errorf("xlsx: rows of %q: %w", sheet, err))
		}
	}
}

// XLSXColumnLetter is the letter of the 1-based column n: 1 is "A", 27 "AA".
// ok is false outside Excel's grid.
func XLSXColumnLetter(n int) (letter string, ok bool) {
	letter, err := excelize.ColumnNumberToName(n)
	return letter, err == nil
}

// XLSXColumnNumber is the 1-based number of a column letter, in any case.
// ok is false for anything that is not a column of Excel's grid.
func XLSXColumnNumber(letter string) (n int, ok bool) {
	letter = strings.TrimSpace(letter)
	if !validColumn(strings.ToUpper(letter)) {
		return 0, false
	}
	n, err := excelize.ColumnNameToNumber(letter)
	return n, err == nil
}
