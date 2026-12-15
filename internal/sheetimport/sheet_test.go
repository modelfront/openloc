package sheetimport

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A line the reader cannot parse is one unreadable row. A quote that is
// never closed runs to the end of the file, so each line after it is an
// unreadable row too, never lost without a count.
func TestCSVRows_DropTheByteOrderMarkAndFlagUnreadableLines(t *testing.T) {
	content := "\ufeffterm,es\ncar,coche\nst\"ray,quote\nbus,autobús\n\"broken,line\ntrain,tren\ntram,tranvía\n"
	var got []string
	for cells, err := range CSVRows(strings.NewReader(content)) {
		switch {
		case errors.Is(err, ErrUnreadableRow):
			got = append(got, "unreadable")
		case err != nil:
			t.Fatalf("row error: %v", err)
		default:
			got = append(got, strings.Join(cells, "|"))
		}
	}
	want := []string{"term|es", "car|coche", "unreadable", "bus|autobús", "unreadable", "unreadable", "unreadable"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows =\n%q\nwant\n%q", got, want)
	}
}

func TestFormat(t *testing.T) {
	for name, want := range map[string]string{"Glossary.XLSX": FormatXLSX, "terms.csv": FormatCSV} {
		if got, ok := Format(name); !ok || got != want {
			t.Errorf("Format(%q) = %q, %v; want %q", name, got, ok, want)
		}
	}
	for _, name := range []string{"terms.tbx", "terms.xls", "terms"} {
		if got, ok := Format(name); ok {
			t.Errorf("Format(%q) = %q, want not ok", name, got)
		}
	}
}

func TestColumnIndex(t *testing.T) {
	seen := map[int]bool{}
	if i, letter, err := ColumnIndex(" ab ", seen); err != nil || i != 27 || letter != "AB" {
		t.Fatalf("ColumnIndex(ab) = %d, %q, %v; want 27, AB", i, letter, err)
	}
	if _, _, err := ColumnIndex("AB", seen); err == nil || !strings.Contains(err.Error(), "mapped twice") {
		t.Fatalf("second AB: err %v, want mapped twice", err)
	}
	var serr Error
	if _, _, err := ColumnIndex("A1", seen); !errors.As(err, &serr) || !strings.Contains(serr.Msg, "not a column letter") {
		t.Fatalf("A1: err %v, want a column letter Error", err)
	}
}

func TestLanguage(t *testing.T) {
	if got, err := Language("B", " es_ES ", "", "text"); err != nil || got != "es-es" {
		t.Fatalf("Language(es_ES) = %q, %v; want es-es", got, err)
	}
	if got, err := Language("B", "", "de", "text"); err != nil || got != "de" {
		t.Fatalf("fallback = %q, %v; want de", got, err)
	}
	if _, err := Language("B", "", "", "text"); err == nil || err.Error() != "Column B: choose the language of the text." {
		t.Fatalf("no language: err %v", err)
	}
	if _, err := Language("B", "klingon", "", "text"); err == nil || !strings.Contains(err.Error(), "not a language code") {
		t.Fatalf("unknown language: err %v", err)
	}
}

func TestHeadSheet_PadsRowsCutsLongCellsAndLimitsColumns(t *testing.T) {
	long := strings.Repeat("é", PreviewCellRunes+5)
	wide := make([]string, PreviewColumns+3)
	for i := range wide {
		wide[i] = "x"
	}
	head := Head{Name: "Glossary", Rows: [][]string{{"English", "Spanish"}, {" car ", long}, wide}}
	sheet := head.Sheet()

	if len(sheet.Columns) != PreviewColumns || !sheet.MoreColumns || sheet.Name != "Glossary" {
		t.Fatalf("%d columns, more_columns %v; want %d and true", len(sheet.Columns), sheet.MoreColumns, PreviewColumns)
	}
	if sheet.Columns[0] != (PreviewColumn{Letter: "A", Title: "English"}) || sheet.Columns[27].Letter != "AB" {
		t.Fatalf("columns = %+v ...", sheet.Columns[:2])
	}
	for r, row := range sheet.Rows {
		if len(row) != PreviewColumns {
			t.Fatalf("row %d has %d cells, want %d", r, len(row), PreviewColumns)
		}
	}
	if sheet.Rows[1][0] != "car" {
		t.Errorf("cell = %q, want it trimmed", sheet.Rows[1][0])
	}
	if got := []rune(sheet.Rows[1][1]); len(got) != PreviewCellRunes+1 || got[len(got)-1] != '…' {
		t.Errorf("long cell has %d runes, want %d and an ellipsis", len(got), PreviewCellRunes+1)
	}
	if got := (Head{Rows: [][]string{wide}}).Titles(); len(got) != PreviewColumns {
		t.Errorf("%d titles, want %d", len(got), PreviewColumns)
	}
}

func TestFirstRows_StopsAfterThePreviewAndDropsTrailingEmptyRows(t *testing.T) {
	many := func(yield func([]string, error) bool) {
		for i := 0; i < 1000; i++ {
			if !yield([]string{"row"}, nil) {
				return
			}
		}
		t.Error("the source was read to its end")
	}
	head, err := FirstRows(many)
	if err != nil || len(head) != PreviewRows+1 {
		t.Fatalf("%d rows, err %v; want %d", len(head), err, PreviewRows+1)
	}

	few := func(yield func([]string, error) bool) {
		_ = yield([]string{"a"}, nil) && yield(nil, ErrUnreadableRow) && yield([]string{"b"}, nil) && yield(nil, nil)
	}
	head, err = FirstRows(few)
	if want := [][]string{{"a"}, {"b"}}; err != nil || !reflect.DeepEqual(head, want) {
		t.Fatalf("rows = %q, err %v; want %q", head, err, want)
	}
}

// guessed renders Columns' answer as "A=source:en B=target:".
func guessed(cols []Guess) string {
	parts := make([]string, 0, len(cols))
	for i, c := range cols {
		if c.Role == "" {
			continue
		}
		parts = append(parts, Letter(i)+"="+c.Role+":"+c.Lang)
	}
	return strings.Join(parts, " ")
}

func TestGuesserColumns_WithoutAttributesOrSourceLanguage(t *testing.T) {
	g := NewGuesser([]db.Language{{Code: "en", Name: "English"}, {Code: "de", Name: "German"}, {Code: "fr", Name: "French"}})

	// No source language: the first language column is the source.
	cols, hasText := g.Columns([]string{"Notes", "German", "English", "French"})
	if got := guessed(cols); !hasText || got != "B=source:de C=target:en D=target:fr" {
		t.Fatalf("columns = %s, text %v", got, hasText)
	}
	// With one, its column is the source, wherever it stands; a column only
	// called a target takes the sole target language.
	g.SourceLanguage, g.SoleTarget = "en", "fr"
	cols, _ = g.Columns([]string{"German", "English", "Translation"})
	if got := guessed(cols); got != "A=target:de B=source:en C=target:fr" {
		t.Fatalf("columns = %s", got)
	}
	// Without Attribute, an attribute word is no heading at all.
	if cols, hasText := g.Columns([]string{"Definition", "Note"}); hasText || guessed(cols) != "" {
		t.Fatalf("columns = %s, text %v; want nothing", guessed(cols), hasText)
	}
}
