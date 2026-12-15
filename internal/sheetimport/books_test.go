package sheetimport

import (
	"context"
	"errors"
	"iter"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"openloc/internal/parser"
)

func workbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	if err := f.SetSheetRow("Sheet1", "A1", &[]string{"English", "German"}); err != nil {
		t.Fatal(err)
	}
	buf, err := f.WriteToBuffer()
	if err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func firstRow(rows iter.Seq2[[]string, error]) error {
	for _, err := range rows {
		return err
	}
	return nil
}

// While every request place is taken, a short request read answers
// parser.ErrBusy, and an import read still reads the workbook.
func TestWithBook_OnlyRequestReadsTakeAPlace(t *testing.T) {
	content := workbook(t)
	release := requestBooks.HoldForTesting(10 * time.Millisecond)
	defer release()

	if _, err := ReadHeads(context.Background(), FormatXLSX, content, "test"); !errors.Is(err, parser.ErrBusy) {
		t.Errorf("ReadHeads: err = %v, want parser.ErrBusy", err)
	}
	if err := WithRows(context.Background(), FormatXLSX, content, "", "test", firstRow); !errors.Is(err, parser.ErrBusy) {
		t.Errorf("WithRows: err = %v, want parser.ErrBusy", err)
	}
	if err := WithImportRows(context.Background(), FormatXLSX, content, "", "test", firstRow); err != nil {
		t.Errorf("WithImportRows: %v", err)
	}
}
