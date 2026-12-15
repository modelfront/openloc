package translationmemory_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/translationmemory"
)

const (
	editorAna = "Ana <ana@test.com>"
	editorBen = "Ben <ben@test.com>"
)

type editorTM struct {
	svc      *translationmemory.Service
	router   http.Handler
	q        db.Querier
	tenantID int64
	userID   int64
	tmID     int64
}

// seedEditorTM stores three entries by Ana and two by Ben. InsertTM stamps
// updated_by with the created_by value.
func seedEditorTM(t *testing.T) editorTM {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	tenant := testutil.SeedTenant(t, q, "EditorCorp")
	user := testutil.SeedUser(t, q, tenant.ID, "pm@test.com", "pass")
	tm := testutil.SeedTM(t, q, tenant.ID, "Editor TM")
	seed := []struct{ by, src string }{
		{editorAna, "Hello one"}, {editorAna, "Hello two"}, {editorAna, "Goodbye"},
		{editorBen, "Hello three"}, {editorBen, "Goodbye again"},
	}
	for _, s := range seed {
		if _, err := q.InsertTM(context.Background(), db.InsertTMParams{
			TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "fr",
			SourceText: s.src, TargetText: s.src + " fr", CreatedBy: s.by,
		}); err != nil {
			t.Fatalf("seed entry: %v", err)
		}
	}
	return editorTM{
		svc:    translationmemory.NewService(q, pool),
		router: apptest.NewTestRouter(pool),
		q:      q, tenantID: tenant.ID, userID: user.ID, tmID: tm.ID,
	}
}

func TestIntegrationListEntries_FiltersByLastEditor(t *testing.T) {
	e := seedEditorTM(t)
	page, err := e.svc.ListEntries(context.Background(), e.tmID, translationmemory.EntryFilter{UpdatedBy: editorBen})
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(page.Entries) != 2 || page.Total != 2 {
		t.Fatalf("got %d entries, total %d; want Ben's 2", len(page.Entries), page.Total)
	}
	for _, en := range page.Entries {
		if en.TranslationMemory.UpdatedBy != editorBen {
			t.Errorf("entry %d last edited by %q, want %q", en.TranslationMemory.ID, en.TranslationMemory.UpdatedBy, editorBen)
		}
	}
}

func TestIntegrationListEntries_EditorFilterCombinesWithSearch(t *testing.T) {
	e := seedEditorTM(t)
	page, err := e.svc.ListEntries(context.Background(), e.tmID, translationmemory.EntryFilter{
		UpdatedBy: editorAna, Query: "hello",
	})
	if err != nil {
		t.Fatalf("search: %v", err)
	}
	if len(page.Matches) != 2 || page.Total != 2 {
		t.Fatalf("got %d matches, total %d; want Ana's 2 entries with \"hello\"", len(page.Matches), page.Total)
	}
	for _, m := range page.Matches {
		if m.UpdatedBy != editorAna {
			t.Errorf("match %d last edited by %q, want %q", m.ID, m.UpdatedBy, editorAna)
		}
	}
}

func TestIntegrationTMEntriesHTTP_FiltersByLastEditor(t *testing.T) {
	e := seedEditorTM(t)
	rec := testutil.DoRequest(t, e.router, "GET",
		fmt.Sprintf("/api/tms/%d/entries?updated_by=%s", e.tmID, url.QueryEscape(editorAna)),
		nil, e.userID, e.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data []struct {
			UpdatedBy string `json:"updated_by"`
		} `json:"data"`
		Total int64 `json:"total"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 3 || body.Total != 3 {
		t.Fatalf("got %d entries, total %d; want Ana's 3", len(body.Data), body.Total)
	}
	for _, d := range body.Data {
		if d.UpdatedBy != editorAna {
			t.Errorf("entry last edited by %q, want %q", d.UpdatedBy, editorAna)
		}
	}
}

func TestIntegrationTMEditorsHTTP_ListsDistinctEditors(t *testing.T) {
	e := seedEditorTM(t)
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/editors", e.tmID), nil, e.userID, e.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 2 || body.Data[0] != editorAna || body.Data[1] != editorBen {
		t.Fatalf("got editors %q; want [%q %q]", body.Data, editorAna, editorBen)
	}
}

// A TMX unit with neither creationid nor changeid is stored with an empty
// updated_by. The filter reads '' as "no filter", so it is not an option.
func TestIntegrationTMEditorsHTTP_OmitsEmptyEditor(t *testing.T) {
	e := seedEditorTM(t)
	if _, err := e.q.InsertTM(context.Background(), db.InsertTMParams{
		TmID: e.tmID, SourceLanguage: "en", TargetLanguage: "fr",
		SourceText: "No editor", TargetText: "Sans éditeur", CreatedBy: "",
	}); err != nil {
		t.Fatalf("seed entry: %v", err)
	}
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/editors", e.tmID), nil, e.userID, e.tenantID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var body struct {
		Data []string `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if len(body.Data) != 2 || body.Data[0] != editorAna || body.Data[1] != editorBen {
		t.Fatalf("got editors %q; want [%q %q]", body.Data, editorAna, editorBen)
	}
}

func TestIntegrationTMEditorsHTTP_OtherTenantGets404(t *testing.T) {
	e := seedEditorTM(t)
	other := testutil.SeedTenant(t, e.q, "OtherCorp")
	outsider := testutil.SeedUser(t, e.q, other.ID, "outsider@test.com", "pass")
	rec := testutil.DoRequest(t, e.router, "GET", fmt.Sprintf("/api/tms/%d/editors", e.tmID), nil, outsider.ID, other.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	if body := rec.Body.String(); strings.Contains(body, "ana@test.com") || strings.Contains(body, "ben@test.com") {
		t.Fatalf("another tenant's editors leaked: %s", body)
	}
}
