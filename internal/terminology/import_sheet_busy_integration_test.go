package terminology_test

import (
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"openloc/internal/sheetimport"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// While previews hold every request place, a glossary preview answers 503
// with the busy code, and a glossary import still runs: it writes while it
// reads, so it takes no request place.
func TestIntegrationSheetImport_BusyServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	seedLanguages(t, pool)
	user, tenant := testutil.RegisterUser(t, q, "sheetbusy")
	base := testutil.SeedTermBase(t, q, tenant, "Busy glossary", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	workbook := glossaryWorkbook(t)

	release := sheetimport.HoldRequestBooksForTesting(10 * time.Millisecond)
	defer release()

	rec := testutil.DoMultipartUpload(t, router, path+"/preview", "glossary.xlsx", workbook, nil, user, tenant, "")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), `"parser_busy"`) {
		t.Fatalf("preview = %d %s, want 503 parser_busy", rec.Code, rec.Body.String())
	}

	mapping := terminology.SheetMapping{Sheet: "Glossary", HeaderRow: true, Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm, Language: "en"},
		{Column: "E", Field: terminology.FieldTargetTerm, Language: "es-es"},
	}}
	rec = testutil.DoMultipartUpload(t, router, path+"/sheet", "glossary.xlsx", workbook, mappingField(t, mapping), user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	got := storedTerms(t, q, base.ID)
	if !slices.ContainsFunc(got, func(s sheetTerm) bool { return s == sheetTerm{"en", "doorbell", "approved", "", "", ""} }) {
		t.Fatalf("stored terms = %+v, want the doorbell concept", got)
	}
}
