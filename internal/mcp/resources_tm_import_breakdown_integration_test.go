package mcp_test

import (
	"context"
	"strings"
	"testing"
	"time"

	sdk "github.com/modelcontextprotocol/go-sdk/mcp"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A bilingual XLIFF in en → de: a confirmed unit, a draft, and a locked unit
// (translate="no") that is confirmed.
const lockedUnitXLIFF = `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.txt" source-language="en" target-language="de" datatype="plaintext"><body>
    <trans-unit id="1" approved="yes"><source>Hello</source><target>Hallo</target></trans-unit>
    <trans-unit id="2"><source>Draft</source><target state="needs-review-translation">Entwurf</target></trans-unit>
    <trans-unit id="3" translate="no" approved="yes"><source>Brand</source><target>Marke</target></trans-unit>
  </body></file>
</xliff>`

// mcpImport is an import as the list tool returns it.
type mcpImport struct {
	ImportID   int64  `json:"import_id"`
	Status     string `json:"status"`
	Imported   int32  `json:"imported"`
	Skipped    int32  `json:"skipped"`
	OnConflict string `json:"on_conflict"`
	Breakdown  struct {
		Overwritten          int32            `json:"overwritten"`
		KeptExisting         int32            `json:"kept_existing"`
		NotConfirmed         int32            `json:"not_confirmed"`
		NotConfirmedStatuses map[string]int32 `json:"not_confirmed_statuses"`
		Locked               int32            `json:"locked"`
		DuplicateInTM        int32            `json:"duplicate_in_tm"`
	} `json:"breakdown"`
}

// finishedMCPImport follows an import with the list tool until it has ended.
func finishedMCPImport(t *testing.T, s *sdk.ClientSession, tmID, importID int64) mcpImport {
	t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		var list struct {
			Imports []mcpImport `json:"imports"`
		}
		if isErr, text := callTool(t, s, "openloc_list_tm_imports", map[string]any{"tm_id": tmID}, &list); isErr {
			t.Fatalf("list_tm_imports: %s", text)
		}
		for _, imp := range list.Imports {
			if imp.ImportID == importID && (imp.Status == "completed" || imp.Status == "failed") {
				return imp
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("the import never ended")
	return mcpImport{}
}

// The import tool leaves a locked unit out and says so in the breakdown;
// include_locked takes it.
func TestIntegrationMCPImportXLIFFBreakdownAndLockedUnits(t *testing.T) {
	rf := newResourcesFixture(t)
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.pmA.ID))
	tm := testutil.SeedTMWithLangs(t, rf.q, rf.tenantA.ID, "Locked units", "en", []string{"de"})

	start := func(args map[string]any) int64 {
		t.Helper()
		args["tm_id"] = tm.ID
		args["upload_id"] = rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "done.xlf", lockedUnitXLIFF)
		var imp struct {
			ImportID int64 `json:"import_id"`
		}
		if isErr, text := callTool(t, s, "openloc_import_tmx", args, &imp); isErr {
			t.Fatalf("import_tmx: %s", text)
		}
		return imp.ImportID
	}

	first := finishedMCPImport(t, s, tm.ID, start(map[string]any{}))
	if first.Status != "completed" || first.Imported != 1 || first.Skipped != 2 {
		t.Fatalf("import = %+v, want completed with 1 imported and 2 skipped", first)
	}
	if b := first.Breakdown; b.Locked != 1 || b.NotConfirmed != 1 || b.NotConfirmedStatuses["needs-review-translation"] != 1 {
		t.Errorf("breakdown = %+v, want 1 locked and 1 not confirmed (needs-review-translation)", b)
	}

	second := finishedMCPImport(t, s, tm.ID, start(map[string]any{"include_locked": true}))
	if second.Imported != 1 || second.Breakdown.Locked != 0 || second.Breakdown.DuplicateInTM != 1 {
		t.Errorf("import with include_locked = %+v, want the locked unit imported and 1 duplicate of the TM", second)
	}
	entries, err := rf.q.ListTMEntriesBatch(context.Background(), db.ListTMEntriesBatchParams{TmID: tm.ID, BatchLimit: 10})
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, e := range entries {
		found = found || e.SourceText == "Brand" && e.TargetText == "Marke"
	}
	if !found {
		t.Errorf("the TM holds %d entries, none of them the locked unit", len(entries))
	}
}

// The import tool takes on_conflict: without it a unit with an entry's
// source and another target overwrites the entry; existing keeps the entry.
// An unknown policy is refused.
func TestIntegrationMCPImportOnConflict(t *testing.T) {
	rf := newResourcesFixture(t)
	s := connect(t, rf.url, writeToken(t, rf.fixture, rf.tenantA.ID, rf.pmA.ID))
	tm := testutil.SeedTMWithLangs(t, rf.q, rf.tenantA.ID, "Conflicts", "en", []string{"de"})
	start := func(target string, args map[string]any) (int64, bool, string) {
		t.Helper()
		args["tm_id"] = tm.ID
		args["upload_id"] = rf.stageUpload(t, rf.tenantA.ID, rf.pmA.ID, "done.xlf",
			strings.Replace(lockedUnitXLIFF, "<target>Hallo</target>", "<target>"+target+"</target>", 1))
		var imp struct {
			ImportID int64 `json:"import_id"`
		}
		isErr, text := callTool(t, s, "openloc_import_tmx", args, &imp)
		return imp.ImportID, isErr, text
	}
	id, _, _ := start("Hallo", map[string]any{})
	finishedMCPImport(t, s, tm.ID, id)

	id, _, _ = start("Servus", map[string]any{"on_conflict": "existing"})
	if kept := finishedMCPImport(t, s, tm.ID, id); kept.OnConflict != "existing" || kept.Breakdown.KeptExisting != 1 {
		t.Errorf("existing: %+v, want 1 kept existing", kept)
	}
	id, _, _ = start("Moin", map[string]any{})
	if over := finishedMCPImport(t, s, tm.ID, id); over.OnConflict != "newest" || over.Breakdown.Overwritten != 1 {
		t.Errorf("default: %+v, want newest with 1 overwritten", over)
	}
	if _, isErr, text := start("Hi", map[string]any{"on_conflict": "latest"}); !isErr || !strings.Contains(text, "on_conflict must be") {
		t.Errorf("on_conflict=latest: error %v %q, want refused", isErr, text)
	}
}
