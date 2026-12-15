package mcp_test

import (
	"fmt"
	"sort"
	"testing"

	"openloc/internal/testutil"
)

// search_tm offers a project its own pending entries, flagged, and never
// another project's; get_tm counts the confirmed entries only.
func TestIntegrationMCPTMPending_SearchScopesToTheProjectCountSkipsIt(t *testing.T) {
	f := newFixture(t)
	writer := testutil.SeedProject(t, f.q, f.tenantA.ID, "Writer Project", "en", []string{"de"})
	tm := testutil.SeedTM(t, f.q, f.tenantA.ID, "Shared")
	for _, p := range []int64{f.projectA.SettingsProfileID, writer.SettingsProfileID} {
		testutil.SeedTMAssignment(t, f.q, p, tm.ID, "read", 1)
	}
	insert := func(target, status string) {
		testutil.Exec(t, f.pool, `
			INSERT INTO translation_memory (tm_id, source_language, target_language, source_text, target_text,
			                                source_hash, target_hash, created_by, updated_by, tu_id, status, project_id, origin)
			VALUES ($1, 'en', 'de', 'Hello world', $2, md5('Hello world'), md5($2), '', '', '', $3::tm_entry_status, $4, 'editor')`,
			tm.ID, target, status, writer.ID)
	}
	insert("Hallo Welt", "confirmed")
	insert("Hallo Welt (Entwurf)", "pending")
	s := connect(t, f.url, f.tokenA)

	search := func(projectID int64) string {
		t.Helper()
		var out struct {
			Matches []struct {
				TargetText string `json:"target_text"`
				Pending    bool   `json:"pending"`
			} `json:"matches"`
		}
		if isErr, text := callTool(t, s, "openloc_search_tm", map[string]any{
			"project_id": projectID, "query": "Hello", "target_language": "de",
		}, &out); isErr {
			t.Fatalf("search_tm: %s", text)
		}
		var got []string
		for _, m := range out.Matches {
			got = append(got, fmt.Sprintf("%s pending=%v", m.TargetText, m.Pending))
		}
		sort.Strings(got)
		return fmt.Sprint(got)
	}
	if got, want := search(writer.ID), fmt.Sprint([]string{"Hallo Welt (Entwurf) pending=true", "Hallo Welt pending=false"}); got != want {
		t.Errorf("writer project's search = %s, want %s", got, want)
	}
	if got, want := search(f.projectA.ID), fmt.Sprint([]string{"Hallo Welt pending=false"}); got != want {
		t.Errorf("another project's search = %s, want %s", got, want)
	}

	var info struct {
		EntryCount int64 `json:"entry_count"`
	}
	if isErr, text := callTool(t, s, "openloc_get_tm", map[string]any{"tm_id": tm.ID}, &info); isErr {
		t.Fatalf("get_tm: %s", text)
	}
	if info.EntryCount != 1 {
		t.Errorf("get_tm entry_count = %d, want 1 (confirmed only)", info.EntryCount)
	}
}
