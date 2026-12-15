package parser

import (
	"context"
	"reflect"
	"testing"
)

// bookRows reads every row of sheet from the layout workbook.
func bookRows(t *testing.T, sheet string) ([][]string, error) {
	t.Helper()
	var got [][]string
	err := WithXLSXBook(context.Background(), layoutWorkbook(t), "test rows", func(b XLSXBook) error {
		for cells, err := range b.Rows(sheet) {
			if err != nil {
				return err
			}
			got = append(got, cells)
		}
		return nil
	})
	return got, err
}

func TestXLSXBook_RowsAreCellTextTopToBottom(t *testing.T) {
	got, err := bookRows(t, "Products")
	if err != nil {
		t.Fatal(err)
	}
	want := [][]string{
		{"ID", "English", "Note"},
		{"P-1", "Blue chair", "Bestseller"},
		{"P-2", "Red table"},
		{"P-3", "42"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
}

func TestXLSXBook_RowsKeepEmptyCellsAndRowsInPlace(t *testing.T) {
	got, err := bookRows(t, "Notes")
	if err != nil {
		t.Fatal(err)
	}
	// A1 and B2 are filled: the empty A2 keeps B2 in the second column.
	want := [][]string{{"Handle with care"}, {"", "Keep dry"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("rows = %q, want %q", got, want)
	}
}

func TestXLSXBook_RowsStopWhenTheCallerBreaks(t *testing.T) {
	read := 0
	err := WithXLSXBook(context.Background(), layoutWorkbook(t), "test rows", func(b XLSXBook) error {
		for _, err := range b.Rows("Products") {
			if err != nil {
				return err
			}
			read++
			break
		}
		return nil
	})
	if err != nil || read != 1 {
		t.Fatalf("read %d rows, err %v; want 1 row and no error", read, err)
	}
}

func TestXLSXBook_AMissingSheetIsAnError(t *testing.T) {
	if _, err := bookRows(t, "No such sheet"); err == nil {
		t.Fatal("rows of a missing sheet: want an error")
	}
}

func TestXLSXBook_VisibleSheetsLeaveOutHiddenOnes(t *testing.T) {
	var got []string
	err := WithXLSXBook(context.Background(), layoutWorkbook(t), "test sheets", func(b XLSXBook) (err error) {
		got, err = b.VisibleSheets()
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
	if want := []string{"Products", "Notes"}; !reflect.DeepEqual(got, want) {
		t.Fatalf("sheets = %q, want %q", got, want)
	}
}

func TestXLSXColumnNumberAndLetter(t *testing.T) {
	for letter, want := range map[string]int{"A": 1, "z": 26, " AA ": 27, "XFD": 16384} {
		if n, ok := XLSXColumnNumber(letter); !ok || n != want {
			t.Errorf("XLSXColumnNumber(%q) = %d, %v; want %d", letter, n, ok, want)
		}
	}
	for _, bad := range []string{"", "1", "A1", "XFE", "É"} {
		if n, ok := XLSXColumnNumber(bad); ok {
			t.Errorf("XLSXColumnNumber(%q) = %d, want not ok", bad, n)
		}
	}
	if l, ok := XLSXColumnLetter(28); !ok || l != "AB" {
		t.Errorf("XLSXColumnLetter(28) = %q, %v; want AB", l, ok)
	}
	if _, ok := XLSXColumnLetter(0); ok {
		t.Error("XLSXColumnLetter(0): want not ok")
	}
}
