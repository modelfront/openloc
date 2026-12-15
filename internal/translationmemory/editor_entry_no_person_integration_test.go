package translationmemory_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

type noPersonTM struct {
	router           http.Handler
	tenantID, userID int64
	tmID             int64
	editorID, anaID  int64
}

// seedNoPersonTM stores one entry the editor wrote with no person recorded
// (no creator, no last editor, origin 'editor') and one Ana created and Ben
// changed.
func seedNoPersonTM(t *testing.T) noPersonTM {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	tenant := testutil.SeedTenant(t, q, "NoPersonCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "pm@test.com", "pass")
	tm := testutil.SeedTM(t, q, tenant.ID, "No person TM")
	at := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	return noPersonTM{
		router: apptest.NewTestRouter(pool), tenantID: tenant.ID, userID: user.ID, tmID: tm.ID,
		editorID: testutil.SeedTMEntryStamped(t, pool, tm.ID, "en", "fr", "Confirmed in editor", "Confirmé",
			testutil.TMEntryStamps{CreatedAt: at, UpdatedAt: at, Origin: "editor"}),
		anaID: testutil.SeedTMEntryStamped(t, pool, tm.ID, "en", "fr", "Confirmed by Ana", "Confirmé par Ana",
			testutil.TMEntryStamps{CreatedBy: editorAna, UpdatedBy: editorBen, CreatedAt: at, UpdatedAt: at}),
	}
}

type stampedRow struct {
	ID        int64  `json:"id"`
	CreatedBy string `json:"created_by"`
	UpdatedBy string `json:"updated_by"`
	Origin    string `json:"origin"`
}

func (m noPersonTM) entries(t *testing.T, query string) []stampedRow {
	t.Helper()
	rec := testutil.DoRequest(t, m.router, "GET", fmt.Sprintf("/api/tms/%d/entries%s", m.tmID, query), nil, m.userID, m.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data []stampedRow `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	return body.Data
}

func wantStamps(t *testing.T, what string, rows []stampedRow, id int64, createdBy, updatedBy, origin string) {
	t.Helper()
	for _, r := range rows {
		if r.ID == id {
			if r.CreatedBy != createdBy || r.UpdatedBy != updatedBy || r.Origin != origin {
				t.Errorf("%s: entry %d = %+v, want created_by %q, updated_by %q, origin %q", what, id, r, createdBy, updatedBy, origin)
			}
			return
		}
	}
	t.Errorf("%s: entry %d missing from %+v", what, id, rows)
}

// The TM browser's list and search show an editor entry with no person as
// the editor's, with no creator and no last editor.
func TestIntegrationTMEntriesHTTP_ShowAnEditorEntryWithNoPerson(t *testing.T) {
	m := seedNoPersonTM(t)
	rows := m.entries(t, "")
	wantStamps(t, "list", rows, m.editorID, "", "", "editor")
	wantStamps(t, "list", rows, m.anaID, editorAna, editorBen, "import")

	rows = m.entries(t, "?q=Confirmed")
	wantStamps(t, "search", rows, m.editorID, "", "", "editor")
	wantStamps(t, "search", rows, m.anaID, editorAna, editorBen, "import")
}

// Editing an entry with no creator makes the editing user its last editor
// and leaves it with no creator.
func TestIntegrationTMEntryEditHTTP_KeepsNoCreator(t *testing.T) {
	m := seedNoPersonTM(t)
	rec := testutil.DoRequest(t, m.router, "PATCH", fmt.Sprintf("/api/tms/%d/entries/%d", m.tmID, m.editorID),
		map[string]string{"source_text": "Confirmed in editor", "target_text": "Confirmé dans l'éditeur"}, m.userID, m.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data stampedRow `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if body.Data.CreatedBy != "" || body.Data.Origin != "editor" || !strings.Contains(body.Data.UpdatedBy, "pm@test.com") {
		t.Fatalf("edited entry = %+v, want no creator, origin editor, last changed by the editing user", body.Data)
	}
}

// The Edited by list offers only people.
func TestIntegrationTMEditorsHTTP_OmitsNoPerson(t *testing.T) {
	m := seedNoPersonTM(t)
	rec := testutil.DoRequest(t, m.router, "GET", fmt.Sprintf("/api/tms/%d/editors", m.tmID), nil, m.userID, m.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 1 || body.Data[0] != editorBen {
		t.Fatalf("got editors %q; want [%q]", body.Data, editorBen)
	}
}

// The TMX export names no person for the entry with none, and the people of
// the other.
func TestIntegrationTMXExport_NamesNoPersonForNone(t *testing.T) {
	m := seedNoPersonTM(t)
	rec := testutil.DoRequest(t, m.router, "GET", fmt.Sprintf("/api/tms/%d/export", m.tmID), nil, m.userID, m.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	body := rec.Body.String()
	if !strings.Contains(body, "Confirmed in editor") || !strings.Contains(body, `creationid="Ana &lt;ana@test.com&gt;"`) {
		t.Fatalf("export lacks the entries or Ana's creationid:\n%s", body)
	}
	if n := strings.Count(body, "creationid="); n != 1 {
		t.Fatalf("export has %d creationid attributes, want only Ana's:\n%s", n, body)
	}
}
