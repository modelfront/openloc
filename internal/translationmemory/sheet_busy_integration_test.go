package translationmemory_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/sheetimport"
	"openloc/internal/translationmemory"
)

// A preview or an import that finds every request place taken answers 503
// with the busy code, and starts no import.
func TestIntegrationSheetImport_BusyServerAnswers503(t *testing.T) {
	e := newXLIFFImportEnv(t)
	content := workbook(t, map[string][][]string{"Sheet1": {{"English", "German"}, {"car", "Auto"}}}, "Sheet1")
	mapping := translationmemory.SheetMapping{HeaderRow: true, Columns: []sheetimport.ColumnMapping{
		{Column: "A", Field: "source", Language: "en"},
		{Column: "B", Field: "target", Language: "de"},
	}}
	release := sheetimport.HoldRequestBooksForTesting(10 * time.Millisecond)
	defer release()

	for _, path := range []string{"/import/sheet/preview", "/import"} {
		rec := postImport(t, e, path, "table.xlsx", content, mappingJSON(t, mapping), e.user, e.tenant)
		if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"parser_busy"`) {
			t.Errorf("POST %s = %d %s, want 503 parser_busy", path, rec.Code, rec.Body.String())
		}
	}
	imports, err := e.q.ListTMImports(context.Background(), e.tm)
	if err != nil {
		t.Fatal(err)
	}
	if len(imports) != 0 {
		t.Errorf("imports = %d, want none", len(imports))
	}
}
