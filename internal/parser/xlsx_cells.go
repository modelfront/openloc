package parser

import (
	"fmt"
	"regexp"
	"strings"
	"unicode"

	"github.com/xuri/excelize/v2"
)

// A workbook without language codes in row 1 is translated cell by cell:
// every text cell of every visible sheet is a segment, keyed "<sheet>!<cell>",
// and the export writes each translation back into its own cell.
//
// Cells that hold no text to translate are left alone: numbers, dates,
// booleans, formulas (their value is computed) and text without a letter
// ("00123", "—"). Hidden sheets are skipped.

// xlsxRowKeyRe matches row keys ("row_12"): stored files segmented by
// column A carry them, and their translations export to column B.
var xlsxRowKeyRe = regexp.MustCompile(`^row_\d+$`)

func xlsxCellKey(sheet, cell string) string { return sheet + "!" + cell }

// splitXLSXCellKey splits at the last "!": a cell reference never holds one,
// a sheet name may.
func splitXLSXCellKey(key string) (sheet, cell string, ok bool) {
	i := strings.LastIndex(key, "!")
	if i <= 0 || i == len(key)-1 {
		return "", "", false
	}
	return key[:i], key[i+1:], true
}

// parseXLSXCells returns a segment per text cell of the visible sheets, in
// reading order: sheet by sheet, row by row, left to right. content is the
// workbook f was opened from; xlsxStringCells reads the cell types from it.
// plainText takes the strings as plain text rather than HTML (XLSX.PlainText).
func parseXLSXCells(f *excelize.File, content []byte, plainText bool) ([]Segment, error) {
	stringCells, err := xlsxStringCells(content)
	if err != nil {
		return nil, err
	}
	comments := newXLSXComments(f, content)
	var segments []Segment
	for _, sheet := range f.GetSheetList() {
		visible, err := f.GetSheetVisible(sheet)
		if err != nil {
			return nil, fmt.Errorf("xlsx: sheet %q visibility: %w", sheet, err)
		}
		if !visible {
			continue
		}
		if segments, err = appendTextCells(segments, f, sheet, stringCells[sheet], comments.sheetNotes(sheet), nil, xlsxInfoColumns{}, plainText); err != nil {
			return nil, err
		}
	}
	if len(segments) == 0 {
		return nil, &XLSXNoTextError{Msg: "The workbook has no text to translate on its visible sheets."}
	}
	return segments, nil
}

// xlsxInfoColumns are a sheet's columns that describe the text of their row
// and are never segments themselves, 1-based; 0 is none.
type xlsxInfoColumns struct {
	// context: the cell is the context of its row's segments.
	context int
	// limit: the cell is the MaxLength of its row's segments (limitValue).
	limit int
}

// xlsxInfoCell is the trimmed text of the row's cell in col; "" when col is
// 0 or past the row's last cell.
func xlsxInfoCell(row []string, col int) string {
	if col <= 0 || col > len(row) {
		return ""
	}
	return strings.TrimSpace(row[col-1])
}

// appendTextCells appends a segment per text cell of sheet, row by row, left
// to right. keep, when set, picks cells by their 1-based row and column.
// info names the columns that describe their row instead of being segments.
// notes are the sheet's cell comments by cell reference
// (xlsxComments.sheetNotes).
func appendTextCells(segments []Segment, f *excelize.File, sheet string, stringCells map[string]bool, notes map[string][]string, keep func(row, col int) bool, info xlsxInfoColumns, plainText bool) ([]Segment, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return nil, fmt.Errorf("xlsx: read rows of %q: %w", sheet, err)
	}
	for r, row := range rows {
		rowContext := xlsxInfoCell(row, info.context)
		rowLimit := limitValue(xlsxInfoCell(row, info.limit))
		for c, value := range row {
			if c+1 == info.context || c+1 == info.limit || !hasLetter(value) || (keep != nil && !keep(r+1, c+1)) {
				continue
			}
			cell, err := excelize.CoordinatesToCellName(c+1, r+1)
			if err != nil {
				return nil, fmt.Errorf("xlsx: cell name: %w", err)
			}
			if !stringCells[cell] {
				continue
			}
			plain, rich := importString(value, plainText)
			key := xlsxCellKey(sheet, cell)
			segments = append(segments, Segment{
				Key:       key,
				Text:      plain,
				RichText:  rich,
				Position:  len(segments),
				StringID:  key,
				Context:   rowContext,
				Notes:     notes[cell],
				MaxLength: rowLimit,
			})
		}
	}
	return segments, nil
}

func hasLetter(s string) bool {
	for _, r := range s {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// xlsxRowKeyed reports translations keyed by row ("row_N"), the keys of a
// stored file segmented by column A.
func xlsxRowKeyed(translations map[string]string) bool {
	if len(translations) == 0 {
		return false
	}
	for key := range translations {
		if !xlsxRowKeyRe.MatchString(key) {
			return false
		}
	}
	return true
}

// writeXLSXCells writes each translation into the cell its key names, keeping
// the cell's style, or, on a sheet of dest (sheet → 1-based column), into that
// column of the cell's row. The source cell's text decides the markup written
// (exportString).
func writeXLSXCells(f *excelize.File, translations map[string]string, plainText bool, dest map[string]int) error {
	for key, translated := range translations {
		if translated == "" {
			continue
		}
		sheet, cell, ok := splitXLSXCellKey(key)
		if !ok {
			return fmt.Errorf("segment key %q names no cell", key)
		}
		if idx, err := f.GetSheetIndex(sheet); err != nil || idx < 0 {
			return fmt.Errorf("segment key %q names a sheet the workbook does not have", key)
		}
		_, row, err := excelize.CellNameToCoordinates(cell)
		if err != nil {
			return fmt.Errorf("segment key %q names no cell: %w", key, err)
		}
		source, err := f.GetCellValue(sheet, cell)
		if err != nil {
			return fmt.Errorf("read cell %s: %w", key, err)
		}
		target := cell
		if col := dest[sheet]; col > 0 {
			if target, err = excelize.CoordinatesToCellName(col, row); err != nil {
				return fmt.Errorf("target cell of %s: %w", key, err)
			}
		}
		if err := f.SetCellValue(sheet, target, exportString(translated, source, plainText)); err != nil {
			return fmt.Errorf("set cell %s: %w", key, err)
		}
	}
	return nil
}
