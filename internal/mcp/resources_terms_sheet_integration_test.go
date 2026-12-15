package mcp_test

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/xuri/excelize/v2"

	"openloc/internal/testutil"
)

// sheetWorkbook is a customer glossary: a header, one row per concept, a
// column per language.
func sheetWorkbook(t *testing.T) string {
	t.Helper()
	f := excelize.NewFile()
	rows := [][]string{
		{"English", "Definition", "German", "pt-BR"},
		{"printer", "A device that prints", "Drucker", "impressora"},
		{"scanner; reader", "", "Scanner", ""},
		{"", "", "ohne Quelle", ""},
	}
	for r, row := range rows {
		for c, v := range row {
			cell, err := excelize.CoordinatesToCellName(c+1, r+1)
			if err != nil {
				t.Fatal(err)
			}
			if err := f.SetCellValue("Sheet1", cell, v); err != nil {
				t.Fatal(err)
			}
		}
	}
	var buf bytes.Buffer
	if err := f.Write(&buf); err != nil {
		t.Fatal(err)
	}
	return buf.String()
}

// sheetMappingArg maps A to the source term and C to German.
func sheetMappingArg(separator string) map[string]any {
	m := map[string]any{"header_row": true, "columns": []map[string]any{
		{"column": "A", "field": "source_term"},
		{"column": "B", "field": "definition"},
		{"column": "C", "field": "target_term", "language": "de"},
		{"column": "D", "field": "target_term", "language": "pt-BR"},
	}}
	if separator != "" {
		m["term_separator"] = separator
	}
	return m
}

func TestIntegrationMCPImportTermsWithAMapping(t *testing.T) {
	rf := newResourcesFixture(t)
	ctx := context.Background()
	testutil.SeedLanguages(t, rf.pool, map[string]string{"en": "English", "de": "German", "pt-br": "Portuguese (Brazil)"})
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.pmA.ID))
	base := testutil.SeedTermBase(t, rf.q, rf.tenantA.ID, "Devices", "en", "")
	xlsxID := rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "devices.xlsx", sheetWorkbook(t))

	// The preview gives the columns by letter, the first rows and a mapping.
	var preview struct {
		Format string `json:"format"`
		Sheets []struct {
			Name    string `json:"name"`
			Columns []struct {
				Letter string `json:"letter"`
				Title  string `json:"title"`
			} `json:"columns"`
			Rows      [][]string `json:"rows"`
			Suggested struct {
				HeaderRow bool `json:"header_row"`
				Columns   []struct {
					Column   string `json:"column"`
					Field    string `json:"field"`
					Language string `json:"language"`
				} `json:"columns"`
			} `json:"suggested"`
		} `json:"sheets"`
	}
	if isErr, text := callTool(t, s, "openloc_preview_terms_file", map[string]any{"term_base_id": base.ID, "upload_id": xlsxID}, &preview); isErr {
		t.Fatalf("preview: %s", text)
	}
	if preview.Format != "xlsx" || len(preview.Sheets) != 1 {
		t.Fatalf("preview = %+v, want one xlsx sheet", preview)
	}
	sheet := preview.Sheets[0]
	if len(sheet.Columns) != 4 || sheet.Columns[3].Letter != "D" || sheet.Columns[3].Title != "pt-BR" {
		t.Errorf("columns = %+v", sheet.Columns)
	}
	if len(sheet.Rows) != 4 || sheet.Rows[1][2] != "Drucker" {
		t.Errorf("rows = %q", sheet.Rows)
	}
	var guess []string
	for _, c := range sheet.Suggested.Columns {
		guess = append(guess, c.Column+"="+c.Field+":"+c.Language)
	}
	if got, want := strings.Join(guess, " "), "A=source_term:en B=definition: C=target_term:de D=target_term:pt-br"; got != want || !sheet.Suggested.HeaderRow {
		t.Errorf("suggested = %s (header row %v), want %s", got, sheet.Suggested.HeaderRow, want)
	}
	var stored int
	if err := rf.pool.QueryRow(ctx, `SELECT count(*) FROM term_concept WHERE term_base_id = $1`, base.ID).Scan(&stored); err != nil || stored != 0 {
		t.Fatalf("the preview stored %d concepts (%v)", stored, err)
	}

	// An .xlsx without a mapping is refused with the way forward.
	if isErr, text := callTool(t, s, "openloc_import_terms", map[string]any{"term_base_id": base.ID, "upload_id": xlsxID}, nil); !isErr || !strings.Contains(text, "openloc_preview_terms_file") {
		t.Errorf("xlsx without a mapping: isErr=%v %q, want a pointer to the preview tool", isErr, text)
	}
	// A mapping the service refuses carries its message.
	bad := map[string]any{"header_row": true, "columns": []map[string]any{{"column": "A", "field": "source_term"}}}
	if isErr, text := callTool(t, s, "openloc_import_terms", map[string]any{"term_base_id": base.ID, "upload_id": xlsxID, "mapping": bad}, nil); !isErr || !strings.Contains(text, "at least one column as a target term") {
		t.Errorf("mapping without a target: isErr=%v %q", isErr, text)
	}

	var res struct {
		Format   string `json:"format"`
		Imported int    `json:"imported"`
		Terms    int    `json:"terms"`
		Skipped  int    `json:"skipped"`
	}
	if isErr, text := callTool(t, s, "openloc_import_terms", map[string]any{
		"term_base_id": base.ID, "upload_id": xlsxID, "mapping": sheetMappingArg(";"),
	}, &res); isErr {
		t.Fatalf("import with a mapping: %s", text)
	}
	if res.Format != "xlsx" || res.Imported != 2 || res.Terms != 6 || res.Skipped != 1 {
		t.Errorf("import = %+v, want 2 concepts, 6 terms, 1 skipped row", res)
	}
	rows, err := rf.pool.Query(ctx, `
		SELECT t.language || ':' || t.text || ':' || c.definition
		FROM term t JOIN term_concept c ON c.id = t.concept_id
		WHERE c.term_base_id = $1 ORDER BY 1`, base.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var got []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		got = append(got, line)
	}
	want := "de:Drucker:A device that prints | de:Scanner: | en:printer:A device that prints | en:reader: | en:scanner: | pt-br:impressora:A device that prints"
	if strings.Join(got, " | ") != want {
		t.Errorf("stored terms = %s\nwant           %s", strings.Join(got, " | "), want)
	}

	// A CSV with a mapping goes the same way; a TBX has no columns to preview.
	csvID := rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "more.csv", "Term,Definition,German,Portuguese\nrouter,,Router,roteador\n")
	if isErr, text := callTool(t, s, "openloc_import_terms", map[string]any{
		"term_base_id": base.ID, "upload_id": csvID, "mapping": sheetMappingArg(""),
	}, &res); isErr || res.Format != "csv" || res.Imported != 1 || res.Terms != 3 {
		t.Errorf("CSV with a mapping: isErr=%v %q %+v", isErr, text, res)
	}
	// The 10 MB cap holds for both tools. The cap is a number here, so a
	// raised limit fails.
	const tenMB = 10 << 20
	bigID := rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "big.csv", strings.Repeat("term,,Begriff,\n", tenMB/15+1))
	for tool, args := range map[string]map[string]any{
		"openloc_preview_terms_file": {"term_base_id": base.ID, "upload_id": bigID},
		"openloc_import_terms":       {"term_base_id": base.ID, "upload_id": bigID, "mapping": sheetMappingArg("")},
	} {
		if isErr, text := callTool(t, s, tool, args, nil); !isErr || !strings.Contains(text, "larger than 10 MB") {
			t.Errorf("%s on a file over 10 MB: isErr=%v %q", tool, isErr, text)
		}
	}
	if err := rf.pool.QueryRow(ctx, `SELECT count(*) FROM term_concept WHERE term_base_id = $1`, base.ID).Scan(&stored); err != nil || stored != 3 {
		t.Errorf("%d concepts after the refused file (%v), want the 3 from before", stored, err)
	}
	tbxID := rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "printers.tbx", importTBX)
	if isErr, text := callTool(t, s, "openloc_preview_terms_file", map[string]any{"term_base_id": base.ID, "upload_id": tbxID}, nil); !isErr || !strings.Contains(text, "only .xlsx and .csv") {
		t.Errorf("preview of a TBX: isErr=%v %q", isErr, text)
	}
}
