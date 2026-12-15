package preview

import (
	"context"
	"fmt"
	"html"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/xuri/excelize/v2"

	"openloc/internal/parser"
)

// A rendered sheet stops at these limits; Document.Truncated says so.
const (
	maxSheetRows = 2000
	maxSheetCols = 100
)

// sheetStyle draws a sheet like a spreadsheet: grid lines, a header row of
// column letters and a column of row numbers.
const sheetStyle = `body{margin:0;font-family:Calibri,Carlito,"Segoe UI",sans-serif;font-size:11pt}` +
	`table{border-collapse:collapse;table-layout:fixed}` +
	`td{border:1px solid #e1e4e8;padding:1px 4px;vertical-align:bottom;white-space:pre;overflow:hidden;text-overflow:clip}` +
	`th{background:#f3f4f6;color:#57606a;font-weight:normal;font-size:12px;border:1px solid #d0d7de;position:sticky;top:0;z-index:1}` +
	`th.rh{position:sticky;left:0;z-index:1;width:44px;text-align:center}`

// RenderXLSX renders one visible sheet of a workbook as an HTML table. cells
// maps a cell to the segments shown in it; their ids go on the cell's
// data-seg attribute. sheet picks the sheet; empty or unknown picks the first
// visible sheet that holds a segment.
func RenderXLSX(ctx context.Context, content []byte, sheet string, cells map[parser.XLSXCell][]int64) (Document, error) {
	var doc Document
	err := parser.WithXLSX(ctx, content, "xlsx preview", func(f *excelize.File) error {
		visible, err := visibleSheets(f)
		if err != nil {
			return err
		}
		if len(visible) == 0 {
			return fmt.Errorf("preview: workbook has no visible sheet")
		}
		doc.Sheets = visible
		doc.Sheet = pickSheet(visible, sheet, cells)
		styles := newStyleCache(f)
		body, truncated, err := renderSheet(f, doc.Sheet, cells, styles)
		if err != nil {
			return err
		}
		doc.Kind = KindHTML
		doc.HTML = page(sheetStyle+"td{"+styles.baseCSS()+"}", body)
		doc.Truncated = truncated
		return nil
	})
	if err != nil {
		return Document{}, err
	}
	return doc, nil
}

func visibleSheets(f *excelize.File) ([]string, error) {
	var out []string
	for _, s := range f.GetSheetList() {
		ok, err := f.GetSheetVisible(s)
		if err != nil {
			return nil, fmt.Errorf("preview: sheet visibility: %w", err)
		}
		if ok {
			out = append(out, s)
		}
	}
	return out, nil
}

func pickSheet(visible []string, want string, cells map[parser.XLSXCell][]int64) string {
	if slices.Contains(visible, want) {
		return want
	}
	for _, s := range visible {
		for c := range cells {
			if c.Sheet == s {
				return s
			}
		}
	}
	return visible[0]
}

// span is a merged range's size at its top-left cell.
type span struct{ cols, rows int }

func renderSheet(f *excelize.File, sheet string, cells map[parser.XLSXCell][]int64, styles *styleCache) (string, bool, error) {
	rows, err := f.GetRows(sheet)
	if err != nil {
		return "", false, fmt.Errorf("preview: read rows: %w", err)
	}
	nCols := 0
	for _, r := range rows {
		nCols = max(nCols, len(r))
	}
	spans, covered, err := mergedCells(f, sheet)
	if err != nil {
		return "", false, err
	}
	truncated := len(rows) > maxSheetRows || nCols > maxSheetCols
	rows = rows[:min(len(rows), maxSheetRows)]
	nCols = min(nCols, maxSheetCols)

	var b strings.Builder
	b.WriteString(`<table><colgroup><col style="width:44px">`)
	for c := 1; c <= nCols; c++ {
		name, _ := excelize.ColumnNumberToName(c)
		w, err := f.GetColWidth(sheet, name)
		if err != nil {
			return "", false, fmt.Errorf("preview: column width: %w", err)
		}
		fmt.Fprintf(&b, `<col style="width:%dpx">`, int(math.Round(w*7+5)))
	}
	b.WriteString(`</colgroup><thead><tr><th class="rh"></th>`)
	for c := 1; c <= nCols; c++ {
		name, _ := excelize.ColumnNumberToName(c)
		b.WriteString("<th>" + name + "</th>")
	}
	b.WriteString(`</tr></thead><tbody>`)
	for r := 1; r <= len(rows); r++ {
		h, err := f.GetRowHeight(sheet, r)
		if err != nil {
			return "", false, fmt.Errorf("preview: row height: %w", err)
		}
		fmt.Fprintf(&b, `<tr style="height:%dpx"><th class="rh">%d</th>`, int(math.Round(h*96/72)), r)
		row := rows[r-1]
		for c := 1; c <= nCols; c++ {
			name, _ := excelize.CoordinatesToCellName(c, r)
			if covered[name] {
				continue
			}
			b.WriteString("<td")
			if sp, ok := spans[name]; ok {
				if sp.cols > 1 {
					fmt.Fprintf(&b, ` colspan="%d"`, min(sp.cols, nCols-c+1))
				}
				if sp.rows > 1 {
					fmt.Fprintf(&b, ` rowspan="%d"`, min(sp.rows, len(rows)-r+1))
				}
			}
			if ids := cells[parser.XLSXCell{Sheet: sheet, Cell: name}]; len(ids) > 0 {
				b.WriteString(` data-seg="` + joinIDs(ids) + `"`)
			}
			if css, err := styles.css(sheet, name); err != nil {
				return "", false, err
			} else if css != "" {
				b.WriteString(` style="` + html.EscapeString(css) + `"`)
			}
			b.WriteString(">")
			if c <= len(row) {
				b.WriteString(html.EscapeString(row[c-1]))
			}
			b.WriteString("</td>")
		}
		b.WriteString("</tr>")
	}
	b.WriteString("</tbody></table>")
	return b.String(), truncated, nil
}

func mergedCells(f *excelize.File, sheet string) (map[string]span, map[string]bool, error) {
	merges, err := f.GetMergeCells(sheet, true)
	if err != nil {
		return nil, nil, fmt.Errorf("preview: merged cells: %w", err)
	}
	spans := map[string]span{}
	covered := map[string]bool{}
	for _, m := range merges {
		c1, r1, err1 := excelize.CellNameToCoordinates(m.GetStartAxis())
		c2, r2, err2 := excelize.CellNameToCoordinates(m.GetEndAxis())
		if err1 != nil || err2 != nil || c2 < c1 || r2 < r1 {
			continue
		}
		start, _ := excelize.CoordinatesToCellName(c1, r1)
		spans[start] = span{cols: c2 - c1 + 1, rows: r2 - r1 + 1}
		for r := r1; r <= min(r2, maxSheetRows); r++ {
			for c := c1; c <= min(c2, maxSheetCols); c++ {
				if r != r1 || c != c1 {
					name, _ := excelize.CoordinatesToCellName(c, r)
					covered[name] = true
				}
			}
		}
	}
	return spans, covered, nil
}

func joinIDs(ids []int64) string {
	parts := make([]string, len(ids))
	for i, id := range ids {
		parts[i] = strconv.FormatInt(id, 10)
	}
	return strings.Join(parts, " ")
}
