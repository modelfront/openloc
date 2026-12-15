package mcp_test

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// An en→it TM on an it→en project serves it in reverse: search_tm shows its
// entry in the searched direction and get_tm_matches offers its English side,
// both marked reversed.
func TestIntegrationMCPTMReversed_SearchAndMatches(t *testing.T) {
	f := newFixtureWithTMSearch(t, nil)
	project := testutil.SeedProject(t, f.q, f.tenantA.ID, "Italian to English", "it", []string{"en"})
	file := testutil.SeedFile(t, f.q, project.ID, "doc.txt", db.FileFormatTxt)
	testutil.SeedSegment(t, f.q, file.ID, "Reimposta la password.", 0)
	job := testutil.SeedJob(t, f.q, file.ID, "en")
	tm := testutil.SeedTMWithLangs(t, f.q, f.tenantA.ID, "English to Italian", "en", []string{"it"})
	testutil.SeedTMAssignment(t, f.q, project.SettingsProfileID, tm.ID, "read", 0)
	testutil.SeedTMEntry(t, f.q, tm.ID, "en", "it", "Reset your password.", "Reimposta la password.")
	s := connect(t, f.url, writeToken(t, f, f.tenantA.ID, f.ownerA.ID))

	var hits struct {
		Matches []struct {
			SourceText     string `json:"source_text"`
			TargetText     string `json:"target_text"`
			SourceLanguage string `json:"source_language"`
			Reversed       bool   `json:"reversed"`
		} `json:"matches"`
	}
	if isErr, text := callTool(t, s, "openloc_search_tm", map[string]any{
		"project_id": project.ID, "query": "password", "target_language": "en",
	}, &hits); isErr {
		t.Fatalf("search_tm: %s", text)
	}
	if m := hits.Matches; len(m) != 1 || m[0].SourceText != "Reimposta la password." || m[0].TargetText != "Reset your password." ||
		m[0].SourceLanguage != "it" || !m[0].Reversed {
		t.Errorf("search_tm = %+v, want the entry in the it→en direction, reversed", m)
	}

	var matches struct {
		Matches []struct {
			TargetText string `json:"target_text"`
			Percent    int16  `json:"percent"`
			Reversed   bool   `json:"reversed"`
		} `json:"matches"`
	}
	if isErr, text := callTool(t, s, "openloc_get_tm_matches",
		map[string]any{"job_id": job.ID, "source_text": "Reimposta la password."}, &matches); isErr {
		t.Fatalf("get_tm_matches: %s", text)
	}
	if m := matches.Matches; len(m) != 1 || m[0].TargetText != "Reset your password." || m[0].Percent != 95 || !m[0].Reversed {
		t.Errorf("get_tm_matches = %+v, want the English side at 95%%, reversed", m)
	}
}
