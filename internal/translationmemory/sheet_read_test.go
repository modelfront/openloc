package translationmemory

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"openloc/internal/sheetimport"
)

// The background import reads its workbook without a request place, so it
// runs while previews hold every one of them.
func TestSheetFile_BackgroundReadsTakeNoRequestPlace(t *testing.T) {
	path := filepath.Join(t.TempDir(), "table.xlsx")
	book := excelize.NewFile()
	for i, row := range [][]string{{"English", "German"}, {"car", "Auto"}, {"bus", "Bus"}} {
		if err := book.SetSheetRow("Sheet1", "A"+string(rune('1'+i)), &row); err != nil {
			t.Fatal(err)
		}
	}
	if err := book.SaveAs(path); err != nil {
		t.Fatal(err)
	}
	if err := book.Close(); err != nil {
		t.Fatal(err)
	}
	f := sheetFile{path: path, format: sheetimport.FormatXLSX, author: "QA <qa@example.com>",
		plan: mustSheetPlan(t, SheetMapping{HeaderRow: true, Columns: cols("A:source:en", "B:target:de")})}

	release := sheetimport.HoldRequestBooksForTesting(10 * time.Millisecond)
	defer release()
	if n, err := f.count(context.Background()); err != nil || n != 2 {
		t.Fatalf("count with every request place taken = %d, %v; want 2", n, err)
	}
	var units []importUnit
	err := f.units(context.Background(), 10, func(batch []importUnit) error {
		units = append(units, batch...)
		return nil
	}, nil)
	if err != nil || len(units) != 2 {
		t.Fatalf("units with every request place taken = %d, %v; want 2", len(units), err)
	}
}
