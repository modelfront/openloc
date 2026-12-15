package terminology_test

import (
	"bytes"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/xuri/excelize/v2"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/sheetimport"
	"openloc/internal/terminology"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// glossaryWorkbook builds a workbook the way a customer sends one: the
// visible sheet "Glossary" with a header, one row per concept and a column
// per language, an empty sheet and a hidden one.
func glossaryWorkbook(t *testing.T) []byte {
	t.Helper()
	f := excelize.NewFile()
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(f.SetSheetName("Sheet1", "Glossary"))
	rows := [][]any{
		{"English", "Part of speech", "Definition", "Example", "Spanish (Spain)", "fr-FR", "Notes", "Status"},
		{"doorbell", "noun", "A button at the door", "Ring the doorbell.", "timbre", "sonnette", "Brand term", "Forbidden"},
		{"camera; cam", "noun", "", "", "cámara", "caméra; appareil", "", ""},
		{},
		{"", "", "", "", "sin fuente", "", "", ""},
		{"chime", "", "The sound of the bell", "", "", "", "", ""},
	}
	for r, row := range rows {
		for c, v := range row {
			cell, err := excelize.CoordinatesToCellName(c+1, r+1)
			must(err)
			must(f.SetCellValue("Glossary", cell, v))
		}
	}
	_, err := f.NewSheet("Empty")
	must(err)
	_, err = f.NewSheet("Hidden")
	must(err)
	must(f.SetCellValue("Hidden", "A1", "secret"))
	must(f.SetSheetVisible("Hidden", false))
	var buf bytes.Buffer
	must(f.Write(&buf))
	return buf.Bytes()
}

func seedLanguages(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	testutil.SeedLanguages(t, pool, map[string]string{
		"en": "English", "es": "Spanish", "es-es": "Spanish (Spain)", "fr-fr": "French (France)",
	})
}

// sheetTerm is a stored term with its concept's fields, for comparing.
type sheetTerm struct {
	Language, Text, Status, PartOfSpeech, Notes, Definition string
}

func storedTerms(t *testing.T, q db.Querier, baseID int64) []sheetTerm {
	t.Helper()
	rows, err := q.ListConceptTermsForExport(testutil.Ctx(), baseID)
	if err != nil {
		t.Fatalf("ListConceptTermsForExport: %v", err)
	}
	out := make([]sheetTerm, len(rows))
	for i, r := range rows {
		out[i] = sheetTerm{r.Language, r.Text, r.Status, r.PartOfSpeech, r.Notes, r.Definition}
	}
	slices.SortFunc(out, func(a, b sheetTerm) int {
		return strings.Compare(a.Language+"\x00"+a.Text, b.Language+"\x00"+b.Text)
	})
	return out
}

func mappingField(t *testing.T, m terminology.SheetMapping) map[string]string {
	t.Helper()
	raw, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"mapping": string(raw)}
}

func errorMessage(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var resp struct {
		Error struct {
			Message string `json:"message"`
		} `json:"error"`
	}
	testutil.DecodeJSON(t, rec, &resp)
	return resp.Error.Message
}

func TestIntegrationSheetImport_WorkbookPreviewThenImport(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	seedLanguages(t, pool)
	user, tenant := testutil.RegisterUser(t, q, "sheet")
	base := testutil.SeedTermBase(t, q, tenant, "Glossary", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	workbook := glossaryWorkbook(t)

	// Preview: the visible sheets with rows, their first rows, and a mapping
	// guessed from the header.
	rec := testutil.DoMultipartUpload(t, router, path+"/preview", "glossary.xlsx", workbook, nil, user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var preview struct {
		Data terminology.SheetPreview `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &preview)
	if len(preview.Data.Sheets) != 1 || preview.Data.Sheets[0].Name != "Glossary" {
		t.Fatalf("sheets = %+v, want only the visible sheet with rows", preview.Data.Sheets)
	}
	sheet := preview.Data.Sheets[0]
	if len(sheet.Columns) != 8 || sheet.Columns[4].Letter != "E" || sheet.Columns[4].Title != "Spanish (Spain)" {
		t.Fatalf("columns = %+v", sheet.Columns)
	}
	if len(sheet.Rows) != 6 || sheet.Rows[1][0] != "doorbell" || sheet.Rows[3][0] != "" {
		t.Fatalf("rows = %q", sheet.Rows)
	}
	suggested := sheet.Suggested
	wantColumns := []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm, Language: "en"},
		{Column: "B", Field: terminology.FieldPartOfSpeech},
		{Column: "C", Field: terminology.FieldDefinition},
		{Column: "D", Field: terminology.FieldExample},
		{Column: "E", Field: terminology.FieldTargetTerm, Language: "es-es"},
		{Column: "F", Field: terminology.FieldTargetTerm, Language: "fr-fr"},
		{Column: "G", Field: terminology.FieldNotes},
		{Column: "H", Field: terminology.FieldStatus},
	}
	if !suggested.HeaderRow || suggested.Sheet != "Glossary" || !slices.Equal(suggested.Columns, wantColumns) {
		t.Fatalf("suggested = %+v", suggested)
	}
	if got := storedTerms(t, q, base.ID); len(got) != 0 {
		t.Fatalf("the preview stored %d terms", len(got))
	}

	// Import with the suggested mapping and a separator.
	suggested.TermSeparator = ";"
	rec = testutil.DoMultipartUpload(t, router, path+"/sheet", "glossary.xlsx", workbook, mappingField(t, suggested), user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var result struct {
		Data terminology.ImportResult `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &result)
	// Three concepts; the empty row is not counted, the row without a source is.
	if want := (terminology.ImportResult{Imported: 3, Terms: 9, Skipped: 1}); result.Data != want {
		t.Fatalf("result = %+v, want %+v", result.Data, want)
	}

	doorbell := "A button at the door"
	notes := "Brand term; Example: Ring the doorbell."
	want := []sheetTerm{
		{"en", "cam", "approved", "noun", "", ""},
		{"en", "camera", "approved", "noun", "", ""},
		{"en", "chime", "approved", "", "", "The sound of the bell"},
		{"en", "doorbell", "approved", "noun", "", doorbell},
		{"es-es", "cámara", "approved", "noun", "", ""},
		{"es-es", "timbre", "forbidden", "noun", notes, doorbell},
		{"fr-fr", "appareil", "approved", "noun", "", ""},
		{"fr-fr", "caméra", "approved", "noun", "", ""},
		{"fr-fr", "sonnette", "forbidden", "noun", notes, doorbell},
	}
	if got := storedTerms(t, q, base.ID); !slices.Equal(got, want) {
		t.Fatalf("stored terms =\n%+v\nwant\n%+v", got, want)
	}

	// The base now lists the languages the file brought.
	stored, err := q.GetTermBase(testutil.Ctx(), db.GetTermBaseParams{ID: base.ID, TenantID: tenant})
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(stored.TargetLanguages, []string{"es-es", "fr-fr"}) {
		t.Fatalf("target languages = %v, want [es-es fr-fr]", stored.TargetLanguages)
	}
}

func TestIntegrationSheetImport_CSV(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	seedLanguages(t, pool)
	user, tenant := testutil.RegisterUser(t, q, "sheetcsv")
	base := testutil.SeedTermBase(t, q, tenant, "CSV glossary", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)

	recognized := func(t *testing.T, content string) terminology.SheetPreview {
		t.Helper()
		rec := testutil.DoMultipartUpload(t, router, path+"/preview", "terms.csv", []byte(content), nil, user, tenant, "")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var resp struct {
			Data terminology.SheetPreview `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &resp)
		return resp.Data
	}

	t.Run("a CSV with the plain import's header needs no mapping", func(t *testing.T) {
		if p := recognized(t, "\ufeffsource_term,target_term,status\nhello,hola,approved\n"); !p.Recognized {
			t.Fatalf("preview = %+v, want recognized", p)
		}
	})

	t.Run("a customer CSV is not recognized and imports with a mapping", func(t *testing.T) {
		content := "\ufeffTerm,Definition,Spanish,French (France)\nrouter,A network device,enrutador,routeur\n,,suelto,\n"
		p := recognized(t, content)
		if p.Recognized || p.Format != sheetimport.FormatCSV || len(p.Sheets) != 1 {
			t.Fatalf("preview = %+v, want one unrecognized CSV sheet", p)
		}
		if p.Sheets[0].Columns[0].Title != "Term" {
			t.Fatalf("first title = %q: the byte order mark must be gone", p.Sheets[0].Columns[0].Title)
		}
		rec := testutil.DoMultipartUpload(t, router, path+"/sheet", "terms.csv", []byte(content),
			mappingField(t, p.Sheets[0].Suggested), user, tenant, "")
		testutil.AssertStatus(t, rec, http.StatusOK)

		want := []sheetTerm{
			{"en", "router", "approved", "", "", "A network device"},
			{"es", "enrutador", "approved", "", "", "A network device"},
			{"fr-fr", "routeur", "approved", "", "", "A network device"},
		}
		if got := storedTerms(t, q, base.ID); !slices.Equal(got, want) {
			t.Fatalf("stored terms = %+v, want %+v", got, want)
		}
	})
}

// The header is the first row the reader could read, in the preview and in
// the import alike: a broken line above it does not turn the header into a
// concept.
func TestIntegrationSheetImport_CSVHeaderUnderAnUnreadableLine(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	seedLanguages(t, pool)
	user, tenant := testutil.RegisterUser(t, q, "sheetbadline")
	base := testutil.SeedTermBase(t, q, tenant, "Broken first line", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	// A quote inside an unquoted field is a line the CSV reader refuses.
	content := []byte("exported by a\"tool,v2\nTerm,Spanish\ncar,coche\n")

	rec := testutil.DoMultipartUpload(t, router, path+"/preview", "terms.csv", content, nil, user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var preview struct {
		Data terminology.SheetPreview `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &preview)
	suggested := preview.Data.Sheets[0].Suggested
	if !suggested.HeaderRow || preview.Data.Sheets[0].Columns[1].Title != "Spanish" {
		t.Fatalf("preview = %+v, want Term/Spanish as the header row", preview.Data.Sheets[0])
	}

	rec = testutil.DoMultipartUpload(t, router, path+"/sheet", "terms.csv", content, mappingField(t, suggested), user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	var result struct {
		Data terminology.ImportResult `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &result)
	if result.Data.Imported != 1 || result.Data.Skipped != 1 {
		t.Fatalf("result = %+v, want 1 concept and the unreadable line skipped", result.Data)
	}
	want := []sheetTerm{{"en", "car", "approved", "", "", ""}, {"es", "coche", "approved", "", "", ""}}
	if got := storedTerms(t, q, base.ID); !slices.Equal(got, want) {
		t.Fatalf("stored terms = %+v, want only car/coche", got)
	}
}

func TestIntegrationSheetImport_Refusals(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	user, tenant := testutil.RegisterUser(t, q, "sheetbad")
	base := testutil.SeedTermBase(t, q, tenant, "Refusals", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	workbook := glossaryWorkbook(t)
	valid := terminology.SheetMapping{HeaderRow: true, Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm},
		{Column: "E", Field: terminology.FieldTargetTerm, Language: "es-es"},
	}}
	withSheet := func(name string) terminology.SheetMapping {
		m := valid
		m.Sheet = name
		return m
	}
	// The cap as a number, so a raised limit fails here.
	const tenMB = 10 << 20
	row := []byte("term,definition,,,término\n")
	oversize := bytes.Repeat(row, tenMB/len(row)+1)

	cases := []struct {
		name, route, filename string
		content               []byte
		fields                map[string]string
		want                  string
	}{
		{"a mapping without a target", "/sheet", "g.xlsx", workbook,
			mappingField(t, terminology.SheetMapping{Columns: valid.Columns[:1]}), "at least one column as a target term"},
		{"a mapping that is not JSON", "/sheet", "g.xlsx", workbook, map[string]string{"mapping": "A=source"}, "mapping field must be a JSON object"},
		{"no mapping at all", "/sheet", "g.xlsx", workbook, nil, "mapping field must be a JSON object"},
		{"a sheet that does not exist", "/sheet", "g.xlsx", workbook, mappingField(t, withSheet("Nope")), `no sheet named "Nope"`},
		{"a hidden sheet", "/sheet", "g.xlsx", workbook, mappingField(t, withSheet("Hidden")), `no sheet named "Hidden"`},
		{"a sheet without rows", "/sheet", "g.xlsx", workbook, mappingField(t, withSheet("Empty")), "no rows to import"},
		{"a file that is not a workbook", "/sheet", "g.xlsx", []byte("not a zip"), mappingField(t, valid), "not a valid Excel workbook"},
		{"a preview of a file that is not a workbook", "/preview", "g.xlsx", []byte("not a zip"), nil, "not a valid Excel workbook"},
		{"an old Excel file", "/preview", "g.xls", workbook, nil, "Excel 97–2003 files (.xls) are not supported"},
		{"another file type", "/preview", "g.tbx", []byte("<tbx/>"), nil, "Only .xlsx and .csv files"},
		{"an empty CSV", "/preview", "g.csv", nil, nil, "no rows to import"},
		// One row over the cap, then a request the server stops reading.
		{"a preview of a file just over 10 MB", "/preview", "big.csv", oversize, nil, "larger than 10 MB"},
		{"an import of a file just over 10 MB", "/sheet", "big.csv", oversize, mappingField(t, valid), "larger than 10 MB"},
		{"an import far over 10 MB", "/sheet", "huge.csv", bytes.Repeat(oversize, 2), mappingField(t, valid), "larger than 10 MB"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := testutil.DoMultipartUpload(t, router, path+tc.route, tc.filename, tc.content, tc.fields, user, tenant, "")
			testutil.AssertStatus(t, rec, http.StatusBadRequest)
			if msg := errorMessage(t, rec); !strings.Contains(msg, tc.want) {
				t.Fatalf("message = %q, want it to contain %q", msg, tc.want)
			}
		})
	}
	if got := storedTerms(t, q, base.ID); len(got) != 0 {
		t.Fatalf("a refused import stored terms: %+v", got)
	}
}

func TestIntegrationSheetImport_LargerThanOneBatch(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	user, tenant := testutil.RegisterUser(t, q, "sheetbig")
	base := testutil.SeedTermBase(t, q, tenant, "Big", "en", "")

	const rows = 450
	var csv strings.Builder
	for i := range rows {
		fmt.Fprintf(&csv, "term %d,término %d\n", i, i)
	}
	mapping := terminology.SheetMapping{Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm},
		{Column: "B", Field: terminology.FieldTargetTerm, Language: "es"},
	}}
	rec := testutil.DoMultipartUpload(t, router, fmt.Sprintf("/api/terminology/%d/import/sheet", base.ID),
		"big.csv", []byte(csv.String()), mappingField(t, mapping), user, tenant, "")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := storedTerms(t, q, base.ID); len(got) != 2*rows {
		t.Fatalf("stored %d terms, want %d", len(got), 2*rows)
	}
}

// Both routes look the base up by id and tenant first, so another tenant's
// base id is a 404 that reads and writes nothing.
func TestIntegrationSheetImport_CrossTenant(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	_, victim := testutil.RegisterUser(t, q, "sheetvictim")
	attackerUser, attacker := testutil.RegisterUser(t, q, "sheetattacker")
	base := testutil.SeedTermBase(t, q, victim, "Victim glossary", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	content := []byte("term,es\nstolen,robado\n")
	mapping := terminology.SheetMapping{HeaderRow: true, Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm},
		{Column: "B", Field: terminology.FieldTargetTerm, Language: "es"},
	}}

	rec := testutil.DoMultipartUpload(t, router, path+"/sheet", "terms.csv", content, mappingField(t, mapping), attackerUser, attacker, "")
	if got := storedTerms(t, q, base.ID); len(got) != 0 {
		t.Errorf("the attacker's import wrote into the base: %+v", got)
	}
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	rec = testutil.DoMultipartUpload(t, router, path+"/preview", "terms.csv", content, nil, attackerUser, attacker, "")
	if strings.Contains(rec.Body.String(), "stolen") {
		t.Errorf("the attacker got a preview: %s", rec.Body.String())
	}
	testutil.AssertStatus(t, rec, http.StatusNotFound)
}

// Managers, admins and owners import; a linguist does not.
func TestIntegrationSheetImport_Roles(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "SheetRoles")
	base := testutil.SeedTermBase(t, q, tenant.ID, "Roles glossary", "en", "")
	path := fmt.Sprintf("/api/terminology/%d/import", base.ID)
	mapping := terminology.SheetMapping{Columns: []terminology.ColumnMapping{
		{Column: "A", Field: terminology.FieldSourceTerm},
		{Column: "B", Field: terminology.FieldTargetTerm, Language: "es"},
	}}

	linguist := testutil.SeedUserWithRole(t, q, tenant.ID, "sheet-ling@test.com", "pass", "linguist")
	for _, route := range []string{"/preview", "/sheet"} {
		rec := testutil.DoMultipartUpload(t, router, path+route, "terms.csv", []byte("blocked,bloqueado\n"),
			mappingField(t, mapping), linguist.ID, tenant.ID, "linguist")
		testutil.AssertStatus(t, rec, http.StatusForbidden)
	}
	if got := storedTerms(t, q, base.ID); len(got) != 0 {
		t.Fatalf("the linguist's import stored terms: %+v", got)
	}

	for i, role := range []string{"project_manager", "admin", "owner"} {
		user := testutil.SeedUserWithRole(t, q, tenant.ID, "sheet-"+role+"@test.com", "pass", role)
		row := fmt.Sprintf("term %d,término %d\n", i, i)
		rec := testutil.DoMultipartUpload(t, router, path+"/preview", "terms.csv", []byte(row), nil, user.ID, tenant.ID, role)
		testutil.AssertStatus(t, rec, http.StatusOK)
		rec = testutil.DoMultipartUpload(t, router, path+"/sheet", "terms.csv", []byte(row),
			mappingField(t, mapping), user.ID, tenant.ID, role)
		testutil.AssertStatus(t, rec, http.StatusOK)
	}
	if got := storedTerms(t, q, base.ID); len(got) != 6 {
		t.Fatalf("stored %d terms after three imports, want 6", len(got))
	}
}
