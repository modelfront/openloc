package mcp_test

import (
	"context"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
)

// The assistant previews an attached workbook for a TM, then imports it with
// the mapping: each row gives one entry per filled target cell, under the
// importing user's name. Another organization's TM is not found.
func TestIntegrationMCPImportTMSheet(t *testing.T) {
	rf := newResourcesFixture(t)
	ctx := context.Background()
	testutil.SeedLanguages(t, rf.pool, map[string]string{"en": "English", "de": "German", "pt-br": "Portuguese (Brazil)"})
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.pmA.ID))
	tm := testutil.SeedTMWithLangs(t, rf.q, rf.tenantA.ID, "Devices", "en", []string{"de"})
	xlsxID := rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "devices.xlsx", sheetWorkbook(t))

	var preview struct {
		TMID   int64  `json:"tm_id"`
		Format string `json:"format"`
		Sheets []struct {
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
	if isErr, text := callTool(t, s, "openloc_preview_tm_file", map[string]any{"tm_id": tm.ID, "upload_id": xlsxID}, &preview); isErr {
		t.Fatalf("preview: %s", text)
	}
	if preview.TMID != tm.ID || preview.Format != "xlsx" || len(preview.Sheets) != 1 || len(preview.Sheets[0].Rows) != 4 {
		t.Fatalf("preview = %+v", preview)
	}
	var guess []string
	for _, c := range preview.Sheets[0].Suggested.Columns {
		guess = append(guess, c.Column+"="+c.Field+":"+c.Language)
	}
	if got, want := strings.Join(guess, " "), "A=source:en C=target:de D=target:pt-br"; got != want || !preview.Sheets[0].Suggested.HeaderRow {
		t.Errorf("suggested = %s, want %s", got, want)
	}

	// Without a mapping the tool names the way forward.
	if isErr, text := callTool(t, s, "openloc_import_tmx", map[string]any{"tm_id": tm.ID, "upload_id": xlsxID}, nil); !isErr || !strings.Contains(text, "openloc_preview_tm_file") {
		t.Errorf("xlsx without a mapping: isErr=%v %q", isErr, text)
	}
	mapping := map[string]any{"header_row": true, "columns": []map[string]any{
		{"column": "A", "field": "source", "language": "en"},
		{"column": "C", "field": "target", "language": "de"},
		{"column": "D", "field": "target", "language": "pt-BR"},
	}}
	var imp struct {
		ImportID int64 `json:"import_id"`
	}
	if isErr, text := callTool(t, s, "openloc_import_tmx", map[string]any{"tm_id": tm.ID, "upload_id": xlsxID, "mapping": mapping}, &imp); isErr {
		t.Fatalf("import with a mapping: %s", text)
	}

	var done listedImport
	for deadline := time.Now().Add(10 * time.Second); time.Now().Before(deadline) && done.Status != "completed"; time.Sleep(100 * time.Millisecond) {
		var list struct {
			Imports []listedImport `json:"imports"`
		}
		if isErr, text := callTool(t, s, "openloc_list_tm_imports", map[string]any{"tm_id": tm.ID}, &list); isErr {
			t.Fatalf("list_tm_imports: %s", text)
		}
		if len(list.Imports) == 1 {
			done = list.Imports[0]
		}
	}
	// 3 rows × 2 targets: printer→Drucker and →impressora, "scanner;
	// reader"→Scanner go in; its empty pt-BR cell and both cells of the row
	// without a source are skipped.
	if done.Status != "completed" || done.Total != 6 || done.Imported != 3 || done.Breakdown.NoSource != 2 || done.Breakdown.NoTranslation != 1 {
		t.Fatalf("import = %+v", done)
	}
	var by string
	if err := rf.pool.QueryRow(ctx, `SELECT DISTINCT created_by FROM translation_memory WHERE tm_id = $1`, tm.ID).Scan(&by); err != nil || !strings.Contains(by, rf.pmA.Email) {
		t.Errorf("created_by = %q (%v), want the importing user", by, err)
	}

	// Another organization's TM is not found, for the preview and the import.
	sB := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantB.ID, rf.ownerB.ID))
	xlsxB := rf.stageUpload(t, rf.tenantB.ID, rf.ownerB.ID, "devices.xlsx", sheetWorkbook(t))
	if isErr, text := callTool(t, sB, "openloc_preview_tm_file", map[string]any{"tm_id": tm.ID, "upload_id": xlsxB}, nil); !isErr || strings.Contains(text, "Drucker") {
		t.Errorf("another organization's preview: isErr=%v %q", isErr, text)
	}
	if isErr, _ := callTool(t, sB, "openloc_import_tmx", map[string]any{"tm_id": tm.ID, "upload_id": xlsxB, "mapping": mapping}, nil); !isErr {
		t.Error("another organization imported into the TM")
	}
}

// listedImport is one import as openloc_list_tm_imports lists it.
type listedImport struct {
	Status    string `json:"status"`
	Total     int32  `json:"total_units"`
	Imported  int32  `json:"imported"`
	Breakdown struct {
		NoSource      int32 `json:"no_source"`
		NoTranslation int32 `json:"no_translation"`
	} `json:"breakdown"`
}
