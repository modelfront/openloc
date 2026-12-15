package file_test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// importedRow is one translation as a bilingual import stored it.
type importedRow struct {
	text, status, origin, confirmedVia string
	percent                            int // -1: NULL
	locked                             bool
	fromFile                           bool   // translations.status_from_file
	history                            int    // file_import history rows
	conf                               string // the SDL conf the latest history row records
}

// loadImportedRows reads the file's translations by segment key.
func loadImportedRows(t *testing.T, pool *pgxpool.Pool, fileID int64) map[string]importedRow {
	t.Helper()
	rows, err := pool.Query(context.Background(), `
		SELECT s.segment_key, coalesce(t.active_text, ''), t.status::text, coalesce(t.origin::text, ''),
		       t.confirmed_via, coalesce(t.tm_match_percent, -1), t.locked,
		       (SELECT count(*) FROM translation_history h WHERE h.translation_id = t.id AND h.kind = 'file_import'),
		       coalesce((SELECT h.details->'attributes'->>'conf' FROM translation_history h
		                 WHERE h.translation_id = t.id AND h.kind = 'file_import' ORDER BY h.id DESC LIMIT 1), ''),
		       t.status_from_file
		FROM translations t JOIN segments s ON s.id = t.segment_id
		WHERE s.file_id = $1`, fileID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]importedRow{}
	for rows.Next() {
		var key *string
		var r importedRow
		if err := rows.Scan(&key, &r.text, &r.status, &r.origin, &r.confirmedVia, &r.percent, &r.locked, &r.history, &r.conf, &r.fromFile); err != nil {
			t.Fatal(err)
		}
		got[ptr.Deref(key)] = r
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	return got
}

func checkImportedRows(t *testing.T, got, want map[string]importedRow) {
	t.Helper()
	if len(got) != len(want) {
		t.Errorf("got %d rows, want %d: %+v", len(got), len(want), got)
	}
	for key, w := range want {
		if g := got[key]; g != w {
			t.Errorf("%s:\n got  %+v\n want %+v", key, g, w)
		}
	}
}

// A bilingual upload keeps what the file says about each target: SDLXLIFF
// conf, lock, origin and score land on the translation, a confirmation is
// marked file_import (kept out of TM), the history row records the file's
// attributes, and a target the file says nothing about stays a plain "File"
// import.
func TestIntegrationUploadBilingualKeepsSegmentMeta(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "BilingualMeta")
	user := testutil.SeedUser(t, q, tenant.ID, "u@bilingual-meta.test", "pass")
	content, err := os.ReadFile("../parser/testdata/meta.sdlxliff")
	if err != nil {
		t.Fatal(err)
	}
	project := testutil.SeedProject(t, q, tenant.ID, "Meta", "en", []string{"de"})
	rec := testutil.DoFileUpload(t, router, fmt.Sprintf("/api/projects/%d/files", project.ID), "manual.sdlxliff", "application/octet-stream", string(content), user.ID, tenant.ID)
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var resp struct {
		Data db.File `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &resp)

	checkImportedRows(t, loadImportedRows(t, pool, resp.Data.ID), map[string]importedRow{
		"u1":   {text: "Drücken Sie die Starttaste.", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 100, locked: true, history: 1, conf: "Draft", fromFile: true},
		"u2:2": {text: "Öffnen Sie den Deckel.", status: "approved", origin: "tm", confirmedVia: "file_import", percent: 85, history: 1, conf: "Translated", fromFile: true},
		"u2:3": {text: "Entfernen Sie den Filter.", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 99, history: 1, conf: "Draft", fromFile: true},
		"u3":   {text: "Reinigen Sie den Filter wöchentlich.", status: "approved", origin: "mt", confirmedVia: "file_import", percent: -1, history: 1, conf: "ApprovedSignOff", fromFile: true},
		"u4":   {text: "Sicherheitshinweise", status: "needs_review", origin: "tm", confirmedVia: "user", percent: 101, locked: true, history: 1, conf: "Draft", fromFile: true},
		// An auto-propagated repetition keeps the match Trados recorded.
		"u5": {text: "Drücken Sie die Starttaste.", status: "approved", origin: "tm", confirmedVia: "file_import", percent: 100, history: 1, conf: "Translated", fromFile: true},
		"u6": {text: "Garantie", status: "needs_review", origin: "file_import", confirmedVia: "user", percent: -1, history: 1},
	})
}
