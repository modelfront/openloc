package mcp_test

import (
	"context"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

func TestIntegrationMCPListTMEntries_FiltersByLastEditor(t *testing.T) {
	rf := newResourcesFixture(t)
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.ownerA.ID))
	tm := testutil.SeedTM(t, rf.q, rf.tenantA.ID, "Editor TM")

	const ana = "Ana <ana@test.com>"
	for _, e := range []struct{ src, by string }{{"Contract", ana}, {"Invoice", ana}, {"Contract term", "Ben <ben@test.com>"}} {
		if _, err := rf.q.InsertTM(context.Background(), db.InsertTMParams{
			TmID: tm.ID, SourceLanguage: "en", TargetLanguage: "de", SourceText: e.src, TargetText: e.src + " de", CreatedBy: e.by,
		}); err != nil {
			t.Fatalf("seed entry: %v", err)
		}
	}

	type entry struct {
		SourceText string `json:"source_text"`
		UpdatedBy  string `json:"updated_by"`
	}
	var page struct {
		Entries []entry `json:"entries"`
		Total   int64   `json:"total"`
	}
	if isErr, text := callTool(t, s, "openloc_list_tm_entries", map[string]any{"tm_id": tm.ID, "updated_by": ana}, &page); isErr {
		t.Fatalf("list_tm_entries: %s", text)
	}
	if page.Total != 2 || len(page.Entries) != 2 {
		t.Fatalf("got %+v, want Ana's 2 entries", page)
	}
	for _, e := range page.Entries {
		if e.UpdatedBy != ana {
			t.Errorf("entry %q last edited by %q, want %q", e.SourceText, e.UpdatedBy, ana)
		}
	}

	// With a search, the filter narrows the matches too.
	page.Entries = nil
	if isErr, text := callTool(t, s, "openloc_list_tm_entries", map[string]any{"tm_id": tm.ID, "query": "contract", "updated_by": ana}, &page); isErr {
		t.Fatalf("list_tm_entries search: %s", text)
	}
	if page.Total != 1 || len(page.Entries) != 1 || page.Entries[0].SourceText != "Contract" {
		t.Fatalf("got %+v, want only Ana's \"Contract\"", page)
	}
}

// Each entry carries who created it and when, and who changed it last and
// when; an entry with no person recorded shows none.
func TestIntegrationMCPListTMEntries_CarryTheirStamps(t *testing.T) {
	rf := newResourcesFixture(t)
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.ownerA.ID))
	tm := testutil.SeedTM(t, rf.q, rf.tenantA.ID, "Stamps TM")

	created := time.Date(2025, 1, 1, 10, 0, 0, 0, time.UTC)
	changed := time.Date(2025, 6, 1, 12, 0, 0, 0, time.UTC)
	testutil.SeedTMEntryStamped(t, rf.pool, tm.ID, "en", "de", "Contract", "Vertrag",
		testutil.TMEntryStamps{CreatedBy: "Ana <ana@test.com>", UpdatedBy: "Ben <ben@test.com>", CreatedAt: created, UpdatedAt: changed})
	testutil.SeedTMEntryStamped(t, rf.pool, tm.ID, "en", "de", "Contract term", "Vertragslaufzeit",
		testutil.TMEntryStamps{CreatedAt: created, UpdatedAt: created, Origin: "editor"})

	type entry struct {
		SourceText string `json:"source_text"`
		CreatedBy  string `json:"created_by"`
		CreatedAt  string `json:"created_at"`
		UpdatedBy  string `json:"updated_by"`
		UpdatedAt  string `json:"updated_at"`
	}
	for _, args := range []map[string]any{{"tm_id": tm.ID}, {"tm_id": tm.ID, "query": "contract"}} {
		var page struct {
			Entries []entry `json:"entries"`
		}
		if isErr, text := callTool(t, s, "openloc_list_tm_entries", args, &page); isErr {
			t.Fatalf("list_tm_entries %v: %s", args, text)
		}
		got := map[string]entry{}
		for _, e := range page.Entries {
			got[e.SourceText] = e
		}
		want := entry{"Contract", "Ana <ana@test.com>", "2025-01-01T10:00:00Z", "Ben <ben@test.com>", "2025-06-01T12:00:00Z"}
		if got["Contract"] != want {
			t.Errorf("%v: Ana's entry = %+v, want %+v", args, got["Contract"], want)
		}
		if marker := got["Contract term"]; marker.SourceText == "" || marker.CreatedBy != "" || marker.UpdatedBy != "" {
			t.Errorf("%v: the editor's entry = %+v, want no creator and no last editor", args, marker)
		}
	}
}
