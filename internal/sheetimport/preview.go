package sheetimport

import (
	"context"
	"errors"
	"iter"
	"strings"

	"openloc/internal/parser"
)

// Limits of a preview: the rows shown under the first one, the columns
// listed, and the length of a cell.
const (
	PreviewRows      = 10
	PreviewColumns   = 100
	PreviewCellRunes = 200
)

// Sheet is the start of one visible sheet, for the step where the user says
// what each column holds; a CSV is one sheet without a name.
type Sheet struct {
	Name    string          `json:"name"`
	Columns []PreviewColumn `json:"columns"`
	// Rows are the first rows, the first one included, each as long as Columns.
	Rows [][]string `json:"rows"`
	// MoreColumns: the sheet is wider than Columns.
	MoreColumns bool `json:"more_columns"`
}

// PreviewColumn is a column and its text in the first row.
type PreviewColumn struct {
	Letter string `json:"letter"`
	Title  string `json:"title"`
}

// Head is the first rows of one sheet as the file holds them: the first row
// and the PreviewRows after it, without the rows the source could not read.
type Head struct {
	Name string
	Rows [][]string
}

// ReadHeads reads the first rows of every visible sheet that has any (of
// the one table of a CSV). A file with no rows at all is an Error, as is a
// file the user can fix.
func ReadHeads(ctx context.Context, format string, content []byte, op string) ([]Head, error) {
	var out []Head
	add := func(name string, rows iter.Seq2[[]string, error]) error {
		head, err := FirstRows(rows)
		if err != nil {
			return err
		}
		if len(head) > 0 {
			out = append(out, Head{Name: name, Rows: head})
		}
		return nil
	}
	var err error
	if format == FormatCSV {
		err = WithRows(ctx, format, content, "", op, func(rows iter.Seq2[[]string, error]) error { return add("", rows) })
	} else {
		err = workbookError(withBook(ctx, true, content, op, func(b parser.XLSXBook) error {
			sheets, err := b.VisibleSheets()
			if err != nil {
				return err
			}
			for _, name := range sheets {
				if err := add(name, b.Rows(name)); err != nil {
					return err
				}
			}
			return nil
		}))
	}
	if err != nil {
		return nil, err
	}
	if len(out) == 0 {
		return nil, Errorf("The file has no rows to import.")
	}
	return out, nil
}

// FirstRows reads the first row and the PreviewRows after it, without the
// rows a source could not read. Rows with no cells at the end are dropped.
func FirstRows(rows iter.Seq2[[]string, error]) ([][]string, error) {
	var head [][]string
	for cells, err := range rows {
		if errors.Is(err, ErrUnreadableRow) {
			continue
		}
		if err != nil {
			return nil, err
		}
		head = append(head, cells)
		if len(head) == PreviewRows+1 {
			break
		}
	}
	for len(head) > 0 && len(head[len(head)-1]) == 0 {
		head = head[:len(head)-1]
	}
	return head, nil
}

// Sheet is the head as the preview shows it: at most PreviewColumns columns,
// every row as wide as that, cells trimmed and cut at PreviewCellRunes.
func (h Head) Sheet() Sheet {
	width := 0
	for _, row := range h.Rows {
		width = max(width, len(row))
	}
	sheet := Sheet{Name: h.Name, MoreColumns: width > PreviewColumns}
	width = min(width, PreviewColumns)

	sheet.Columns = make([]PreviewColumn, width)
	for i := range width {
		sheet.Columns[i] = PreviewColumn{Letter: Letter(i), Title: previewCell(cellAt(h.Rows[0], i))}
	}
	sheet.Rows = make([][]string, len(h.Rows))
	for r, row := range h.Rows {
		sheet.Rows[r] = make([]string, width)
		for i := range width {
			sheet.Rows[r][i] = previewCell(cellAt(row, i))
		}
	}
	return sheet
}

// Titles is the first row's cells, at most PreviewColumns of them: the
// headings a mapping is guessed from.
func (h Head) Titles() []string {
	titles := h.Rows[0]
	if len(titles) > PreviewColumns {
		titles = titles[:PreviewColumns]
	}
	return titles
}

func cellAt(row []string, i int) string {
	if i >= len(row) {
		return ""
	}
	return strings.TrimSpace(row[i])
}

func previewCell(text string) string {
	if runes := []rune(text); len(runes) > PreviewCellRunes {
		return string(runes[:PreviewCellRunes]) + "…"
	}
	return text
}
