package translationmemory_test

import (
	"bytes"
	"context"
	"encoding/json"
	"encoding/xml"
	"fmt"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/xuri/excelize/v2"

	"openloc/internal/sheetimport"
	"openloc/internal/testutil"
	"openloc/internal/translationmemory"
)

// workbook builds an .xlsx with the given sheets, each a list of rows.
func workbook(t *testing.T, sheets map[string][][]string, order ...string) string {
	t.Helper()
	f := excelize.NewFile()
	defer f.Close()
	for i, name := range order {
		if i == 0 {
			if err := f.SetSheetName("Sheet1", name); err != nil {
				t.Fatal(err)
			}
		} else if _, err := f.NewSheet(name); err != nil {
			t.Fatal(err)
		}
		for r, row := range sheets[name] {
			for c, text := range row {
				cell, err := excelize.CoordinatesToCellName(c+1, r+1)
				if err != nil {
					t.Fatal(err)
				}
				if err := f.SetCellValue(name, cell, text); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

func mappingJSON(t *testing.T, m translationmemory.SheetMapping) map[string]string {
	t.Helper()
	b, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return map[string]string{"mapping": string(b)}
}

// glossarySheet: English source in B, German in C and French in D, with a
// duplicate inside the file, a row without a source, an empty target cell,
// a blank row and an entry the TM already holds.
var glossarySheet = [][]string{
	{"ID", "English", "German", "French"},
	{"1", "car", "Auto", "voiture"},
	{"2", "bus", "Bus", ""},
	{"3", "", "Zug", "train"},
	{},
	{"4", "car", "Auto", "automobile"},
	{"5", "door", "Tür", "porte"},
}

var glossaryMapping = translationmemory.SheetMapping{Sheet: "Terms", HeaderRow: true, Columns: []sheetimport.ColumnMapping{
	{Column: "B", Field: "source", Language: "en"},
	{Column: "C", Field: "target", Language: "de-DE"},
	{Column: "D", Field: "target", Language: "fr"},
}}

// The sheet named in the mapping is read; each row gives an entry per filled
// target cell, as confirmed plain text by the importing user at import time.
// Rows without a source, empty target cells, duplicates in the file and
// entries the TM holds are skipped and counted on the import row. A later
// row with a source an earlier one gave another target replaces it: a sheet
// has no dates, so under the default conflict policy the later unit wins.
func TestIntegrationSheetImport_ExcelRowsBecomeEntries(t *testing.T) {
	e := newXLIFFImportEnv(t)
	if _, err := e.pool.Exec(context.Background(), `UPDATE users SET name = 'Ann Example' WHERE id = $1`, e.user); err != nil {
		t.Fatal(err)
	}
	seedEntry(t, e, "en", "fr", "door", "porte")
	content := workbook(t, map[string][][]string{"Other": {{"x", "y"}}, "Terms": glossarySheet}, "Other", "Terms")

	before := time.Now().Add(-time.Second)
	resp, imp := e.upload(t, "glossary.xlsx", content, mappingJSON(t, glossaryMapping))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	// 5 rows with text × 2 targets = 10 units: 5 imported (car/Auto,
	// car/voiture, bus/Bus, door/Tür, and car/automobile, which overwrites
	// car/voiture); bus/"" no translation,
	// the two cells of the row without a source, car/Auto again in the file,
	// door/porte already in the TM.
	if done.Status != "completed" || done.TotalUnits != 10 || done.Imported != 5 || done.Skipped != 5 {
		t.Fatalf("import = %s total %d imported %d skipped %d, want completed 10/5/5", done.Status, done.TotalUnits, done.Imported, done.Skipped)
	}
	b := translationmemory.ParseImportBreakdown(done.Breakdown)
	if b.NoTranslation != 1 || b.NoSource != 2 || b.DuplicateInFile != 1 || b.DuplicateInTM != 1 || b.Overwritten != 1 {
		t.Errorf("breakdown = %+v, want 1 no translation, 2 no source, 1 duplicate in file, 1 in TM, 1 overwritten", b)
	}

	rows, err := e.pool.Query(context.Background(), `SELECT source_language, target_language, source_text, target_text,
		created_by, updated_by, status::text, created_at, source_rich_text IS NULL AND target_rich_text IS NULL
		FROM translation_memory WHERE tm_id = $1 AND created_by <> 'seed' ORDER BY source_text, target_language, target_text`, e.tm)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var src, tgt, srcText, tgtText, by, updatedBy, status string
		var at time.Time
		var plain bool
		if err := rows.Scan(&src, &tgt, &srcText, &tgtText, &by, &updatedBy, &status, &at, &plain); err != nil {
			t.Fatal(err)
		}
		if by != "Ann Example <xliff-import@test.com>" || updatedBy != by || status != "confirmed" || !plain || at.Before(before) {
			t.Errorf("%s→%s %q: by %q/%q, status %s, plain %v, at %v", src, tgt, srcText, by, updatedBy, status, plain, at)
		}
		got = append(got, fmt.Sprintf("%s|%s %s=%s", src, tgt, srcText, tgtText))
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	want := "en|de-de bus=Bus, en|de-de car=Auto, en|fr car=automobile, en|de-de door=Tür"
	if strings.Join(got, ", ") != want {
		t.Errorf("entries = %s\nwant      %s", strings.Join(got, ", "), want)
	}
}

// seedEntry adds a confirmed entry to the env's TM, created by "seed".
func seedEntry(t *testing.T, e xliffImportEnv, src, tgt, srcText, tgtText string) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `INSERT INTO translation_memory (tm_id, source_language, target_language,
		source_text, target_text, source_hash, target_hash, created_by, updated_by)
		VALUES ($1, $2, $3, $4, $5, md5($4), md5($5), 'seed', 'seed')`, e.tm, src, tgt, srcText, tgtText); err != nil {
		t.Fatal(err)
	}
}

// A CSV is read the same way: a byte order mark is dropped, and each line
// that cannot be read is one skipped unit. The quote on line 3 is never
// closed, so lines 3 and 4 are both unreadable.
func TestIntegrationSheetImport_CSV(t *testing.T) {
	e := newXLIFFImportEnv(t)
	content := "\ufeffsource,target\nHello,Hallo\n\"broken,line\nBye,Tschüss\n"
	m := translationmemory.SheetMapping{HeaderRow: true, Columns: []sheetimport.ColumnMapping{
		{Column: "A", Field: "source", Language: "en"}, {Column: "B", Field: "target", Language: "de"},
	}}
	resp, imp := e.upload(t, "memory.csv", content, mappingJSON(t, m))
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("upload status %d, want 202", resp.StatusCode)
	}
	done := waitImportDone(t, e.q, imp.ID)
	b := translationmemory.ParseImportBreakdown(done.Breakdown)
	if done.Status != "completed" || done.TotalUnits != 3 || done.Imported != 1 || done.Skipped != 2 || b.Unreadable != 2 {
		t.Fatalf("import = %s total %d imported %d skipped %d, breakdown %+v; want 1 of 3 imported, 2 unreadable",
			done.Status, done.TotalUnits, done.Imported, done.Skipped, b)
	}
	got := tmRows(t, e.pool, e.tm)
	if len(got) != 1 || got[0].srcText != "Hello" || got[0].tgtText != "Hallo" || got[0].src != "en" {
		t.Fatalf("TM rows = %+v, want only Hello/Hallo, without a byte order mark", got)
	}
}

// Files and mappings the user can fix are refused at once, with a reason,
// and leave no import row.
func TestIntegrationSheetImport_Refusals(t *testing.T) {
	e := newXLIFFImportEnv(t)
	xlsx := workbook(t, map[string][][]string{"Terms": glossarySheet}, "Terms")
	valid := mappingJSON(t, glossaryMapping)
	noSheet := glossaryMapping
	noSheet.Sheet = "Missing"
	cases := []struct {
		name, file, content string
		fields              map[string]string
		want                string
	}{
		{"xlsx without a mapping", "g.xlsx", xlsx, nil, "needs a column mapping"},
		{"csv without a mapping", "g.csv", "a,b\n", nil, "needs a column mapping"},
		{"mapping that is not JSON", "g.xlsx", xlsx, map[string]string{"mapping": "{"}, "must be a JSON object"},
		{"mapping on a TMX", "g.tmx", "<tmx/>", valid, "Only .xlsx and .csv"},
		{"no such sheet", "g.xlsx", xlsx, mappingJSON(t, noSheet), `no sheet named`},
		{"not a workbook", "g.xlsx", "plain text", valid, ""},
		{"no rows under the header", "g.csv", "English,German\n,\n", mappingJSON(t, translationmemory.SheetMapping{
			HeaderRow: true, Columns: []sheetimport.ColumnMapping{{Column: "A", Field: "source", Language: "en"}, {Column: "B", Field: "target", Language: "de"}},
		}), "no rows to import"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := postImport(t, e, "/import", tc.file, tc.content, tc.fields, e.user, e.tenant)
			if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), tc.want) {
				t.Fatalf("status %d %s, want 400 with %q", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}

	defer func(old int64) { translationmemory.MaxSheetImportSize = old }(translationmemory.MaxSheetImportSize)
	translationmemory.MaxSheetImportSize = 10
	rec := postImport(t, e, "/import", "g.xlsx", xlsx, valid, e.user, e.tenant)
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "up to 0 MB") {
		t.Errorf("too large: status %d %s, want 400", rec.Code, rec.Body.String())
	}
	if imports, err := e.q.ListTMImports(context.Background(), e.tm); err != nil || len(imports) != 0 {
		t.Errorf("%d import rows (%v), want none", len(imports), err)
	}
}

// The preview reads every visible sheet and guesses a mapping from its
// headings, then the TM's languages; nothing is stored.
func TestIntegrationSheetImport_Preview(t *testing.T) {
	e := newXLIFFImportEnv(t)
	testutil.SeedLanguages(t, e.pool, map[string]string{"en": "English", "de": "German", "fr": "French"})
	tm := testutil.SeedTMWithLangs(t, e.q, e.tenant, "Sheet TM", "en-us", []string{"de-de"})
	content := workbook(t, map[string][][]string{"Other": {{"car", "Auto"}}, "Terms": glossarySheet}, "Other", "Terms")
	rec := postImportTo(t, e, tm.ID, "/import/sheet/preview", "glossary.xlsx", content, nil, e.user, e.tenant)
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d %s, want 200", rec.Code, rec.Body.String())
	}
	var env struct {
		Data translationmemory.SheetPreview `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil {
		t.Fatal(err)
	}
	p := env.Data
	if p.Format != "xlsx" || len(p.Sheets) != 2 || p.Sheets[1].Name != "Terms" || len(p.Sheets[1].Rows) != len(glossarySheet) {
		t.Fatalf("preview = %+v", p)
	}
	guess := func(s translationmemory.SheetPreviewSheet) string {
		out := fmt.Sprintf("header=%v", s.Suggested.HeaderRow)
		for _, c := range s.Suggested.Columns {
			out += fmt.Sprintf(" %s=%s:%s", c.Column, c.Field, c.Language)
		}
		return out
	}
	if got := guess(p.Sheets[0]); got != "header=false A=source:en-us B=target:de-de" {
		t.Errorf("Other: %s", got)
	}
	if got := guess(p.Sheets[1]); got != "header=true B=source:en-us C=target:de-de D=target:fr" {
		t.Errorf("Terms: %s", got)
	}
	if imports, err := e.q.ListTMImports(context.Background(), tm.ID); err != nil || len(imports) != 0 {
		t.Errorf("%d import rows (%v), want none", len(imports), err)
	}
	if rec := postImportTo(t, e, tm.ID, "/import/sheet/preview", "memory.tmx", "<tmx/>", nil, e.user, e.tenant); rec.Code != http.StatusBadRequest {
		t.Errorf("a TMX file: status %d, want 400", rec.Code)
	}
}

// Import and preview are for managers of the TM's own organization: a
// linguist is refused, another organization finds no such TM.
func TestIntegrationSheetImport_Access(t *testing.T) {
	e := newXLIFFImportEnv(t)
	content := workbook(t, map[string][][]string{"Terms": glossarySheet}, "Terms")
	fields := mappingJSON(t, glossaryMapping)
	// Both French targets of "car" stay, so the count shows every row went in.
	fields["on_conflict"] = "both"
	linguist := testutil.SeedUserWithRole(t, e.q, e.tenant, "sheet-linguist@test.com", "pass", "linguist")
	other := testutil.SeedTenant(t, e.q, "SheetImportOther")
	outsider := testutil.SeedUser(t, e.q, other.ID, "sheet-other@test.com", "pass")
	for _, path := range []string{"/import", "/import/sheet/preview"} {
		if rec := postImport(t, e, path, "g.xlsx", content, fields, linguist.ID, e.tenant); rec.Code != http.StatusForbidden {
			t.Errorf("linguist %s: status %d, want 403", path, rec.Code)
		}
		rec := postImport(t, e, path, "g.xlsx", content, fields, outsider.ID, other.ID)
		if rec.Code != http.StatusNotFound || strings.Contains(rec.Body.String(), "Terms") {
			t.Errorf("another organization %s: status %d %s, want 404", path, rec.Code, rec.Body.String())
		}
	}
	manager := testutil.SeedUserWithRole(t, e.q, e.tenant, "sheet-pm@test.com", "pass", "project_manager")
	resp, imp := uploadImport(t, e.router, e.tm, "g.xlsx", content, fields, manager.ID, e.tenant)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("project manager: status %d, want 202", resp.StatusCode)
	}
	if done := waitImportDone(t, e.q, imp.ID); done.Status != "completed" || done.Imported != 6 {
		t.Errorf("project manager's import = %s, %d imported; want completed, 6", done.Status, done.Imported)
	}
	if n := len(tmRows(t, e.pool, e.tm)); n != 6 {
		t.Errorf("TM holds %d entries, want only the manager's 6", n)
	}
}

func postImport(t *testing.T, e xliffImportEnv, path, name, content string, fields map[string]string, userID, tenantID int64) *httptest.ResponseRecorder {
	t.Helper()
	return postImportTo(t, e, e.tm, path, name, content, fields, userID, tenantID)
}

// postImportTo posts content as the file name, with fields, to a route under
// /api/tms/{tmID}.
func postImportTo(t *testing.T, e xliffImportEnv, tmID int64, path, name, content string, fields map[string]string, userID, tenantID int64) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	w := multipart.NewWriter(&buf)
	for k, v := range fields {
		if err := w.WriteField(k, v); err != nil {
			t.Fatal(err)
		}
	}
	part, err := w.CreateFormFile("file", name)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := part.Write([]byte(content)); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return testutil.DoRequestRaw(t, e.router, "POST", fmt.Sprintf("/api/tms/%d%s", tmID, path), &buf, w.FormDataContentType(), userID, tenantID)
}

// The skipped-units report of a sheet import names each skipped cell by its
// target cell, or the line for an unreadable row, with the reason in words.
func TestIntegrationSheetImport_ReportNamesTheSkippedCells(t *testing.T) {
	e := newXLIFFImportEnv(t)
	content := "English,German,French\ncar,Auto,\n,Zug,train\n\"open,quote\nlost,row\n"
	m := translationmemory.SheetMapping{HeaderRow: true, Columns: []sheetimport.ColumnMapping{
		{Column: "A", Field: "source", Language: "en"},
		{Column: "B", Field: "target", Language: "de"},
		{Column: "C", Field: "target", Language: "fr"},
	}}
	_, imp := e.upload(t, "table.csv", content, mappingJSON(t, m))
	if done := waitImportDone(t, e.q, imp.ID); done.Imported != 1 || done.Skipped != 5 {
		t.Fatalf("import = %+v, want 1 imported and 5 skipped", done)
	}

	rec := e.reportAs(t, imp.ID, "csv")
	if rec.Code != http.StatusOK {
		t.Fatalf("csv report: status %d: %s", rec.Code, rec.Body.String())
	}
	lines := strings.Split(strings.TrimSpace(strings.TrimPrefix(rec.Body.String(), "\ufeff")), "\n")
	want := []string{
		"2,C2,No translation,,car,",
		"3,B3,No source,,,Zug",
		"3,C3,No source,,,train",
		"4,row 4,Unreadable row,,,",
		"5,row 5,Unreadable row,,,",
	}
	if got := lines[1:]; !slices.Equal(got, want) {
		t.Errorf("csv report rows =\n%s\nwant\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
	}

	rec = e.reportAs(t, imp.ID, "tmx")
	if rec.Code != http.StatusOK {
		t.Fatalf("tmx report: status %d: %s", rec.Code, rec.Body.String())
	}
	// tmx.ParseEntries leaves out units without a source, so read the units
	// as XML: each tuid with its languages and texts.
	var doc struct {
		Units []struct {
			ID   string `xml:"tuid,attr"`
			Tuvs []struct {
				Lang string `xml:"http://www.w3.org/XML/1998/namespace lang,attr"`
				Seg  string `xml:"seg"`
			} `xml:"tuv"`
		} `xml:"body>tu"`
	}
	if err := xml.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("tmx report: %v", err)
	}
	var units []string
	for _, u := range doc.Units {
		s := u.ID
		for _, tuv := range u.Tuvs {
			s += " " + tuv.Lang + ":" + tuv.Seg
		}
		units = append(units, s)
	}
	want = []string{"C2 en:car fr:", "B3 en: de:Zug", "C3 en: fr:train", "row 4 : :", "row 5 : :"}
	if !slices.Equal(units, want) {
		t.Errorf("tmx report units = %q, want %q", units, want)
	}
	if !strings.Contains(rec.Body.String(), ">Unreadable row</prop>") || !strings.Contains(rec.Body.String(), ">No source</prop>") {
		t.Errorf("tmx report does not name the reasons:\n%s", rec.Body.String())
	}
}
