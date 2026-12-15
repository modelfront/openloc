package parser

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"
)

// XLSXCell names one cell of a workbook.
type XLSXCell struct {
	Sheet string
	Cell  string // "B4"
}

// WithXLSX opens a workbook with the same checks as Parse and runs fn on it,
// turning an excelize panic into an error.
func WithXLSX(ctx context.Context, content []byte, op string, fn func(*excelize.File) error) (err error) {
	defer recoverXLSX(ctx, op, &err)
	f, err := openXLSX(content)
	if err != nil {
		return err
	}
	defer f.Close()
	return fn(f)
}

// XLSXSegmentCells maps segment keys of a workbook to the cell that shows
// their text: the source cell, or with target the cell the export writes the
// translation into (see XLSX.reconstruct). A cell key ("Sheet!B4") names its
// own cell, except on the target side of a sheet whose layout has target
// columns, where it is the targetLang column of its row. A row key ("row_N")
// is on the first sheet: its source is in the source language column (column
// A without language codes) and its translation in targetLang's column
// (column B without codes). A key that names no cell is left out.
func XLSXSegmentCells(ctx context.Context, content []byte, keys []string, target bool, targetLang string, layout *XLSXLayout) (map[string]XLSXCell, error) {
	dest := map[string]int{}
	if target && layout != nil {
		var err error
		if dest, err = layoutTargetColumns(*layout, targetLang); err != nil {
			return nil, err
		}
	}
	out := make(map[string]XLSXCell, len(keys))
	var rowKeys []string
	for _, key := range keys {
		if xlsxRowKeyRe.MatchString(key) {
			rowKeys = append(rowKeys, key)
			continue
		}
		sheet, cell, ok := splitXLSXCellKey(key)
		if !ok {
			continue
		}
		if col := dest[sheet]; col > 0 {
			_, row, err := excelize.CellNameToCoordinates(cell)
			if err != nil {
				continue
			}
			if cell, err = excelize.CoordinatesToCellName(col, row); err != nil {
				continue
			}
		}
		out[key] = XLSXCell{Sheet: sheet, Cell: cell}
	}
	if len(rowKeys) == 0 {
		return out, nil
	}
	err := WithXLSX(ctx, content, "xlsx preview cells", func(f *excelize.File) error {
		sheets := f.GetSheetList()
		if len(sheets) == 0 {
			return fmt.Errorf("xlsx: no sheets")
		}
		header, err := xlsxFirstRow(f, sheets[0])
		if err != nil {
			return err
		}
		col := 0
		sourceCol, targetCols, detectErr := detectLanguageColumns(header)
		switch {
		case detectErr != nil && target:
			col = 1
		case detectErr == nil && target:
			if col, err = xlsxTargetColumn(targetCols, targetLang); err != nil {
				return err
			}
		case detectErr == nil:
			col = sourceCol
		}
		for _, key := range rowKeys {
			row, err := strconv.Atoi(strings.TrimPrefix(key, "row_"))
			if err != nil {
				continue
			}
			cell, err := excelize.CoordinatesToCellName(col+1, row)
			if err != nil {
				continue
			}
			out[key] = XLSXCell{Sheet: sheets[0], Cell: cell}
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}
