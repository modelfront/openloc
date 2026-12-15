package pipeline

import (
	"fmt"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentprompt"
)

// tmMatchTargets returns the targets of a body's tm_matches list, in order.
func tmMatchTargets(t *testing.T, body map[string]any) []string {
	t.Helper()
	list, _ := body["tm_matches"].([]any)
	out := make([]string, 0, len(list))
	for _, m := range list {
		out = append(out, fmt.Sprint(m.(map[string]any)["target"]))
	}
	return out
}

// A prompt's tm_match_limit sends that many matches: the higher-priority TM's
// hits first (best score first), then the next TM's, with a repeated
// translation sent once.
func TestRunAIStep_SendsSeveralTMMatches(t *testing.T) {
	mq := llmStepFixture(t, segmentprompt.KeyTMMatch)
	p := mq.aiPrompts[fixtureSystemPromptID]
	p.TmMatchLimit = 3
	mq.aiPrompts[fixtureSystemPromptID] = p
	mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{
		{TmID: 7, Mode: "read_write", Priority: 0},
		{TmID: 8, Mode: "read_write", Priority: 1},
	}
	mq.fuzzyTMEntries["7:en:de:Hello A"] = []db.GetTMEntriesByIDsRow{
		{ID: 1, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello AB", TargetText: "first TM, second best"},
		{ID: 2, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "first TM, best"},
	}
	mq.fuzzyTMEntries["8:en:de:Hello A"] = []db.GetTMEntriesByIDsRow{
		{ID: 3, TmID: 8, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "first TM, best"},
		{ID: 4, TmID: 8, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "second TM"},
		{ID: 5, TmID: 8, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "over the limit"},
	}

	bodies := runStep(t, mq)

	got := fmt.Sprint(tmMatchTargets(t, decodeBody(t, bodies[0])))
	if want := "[first TM, best first TM, second best second TM]"; got != want {
		t.Errorf("tm_matches targets %s, want %s", got, want)
	}
}

// The default limit is one match: what every prompt sent before the setting.
func TestRunAIStep_OneTMMatchByDefault(t *testing.T) {
	mq := llmStepFixture(t, segmentprompt.KeyTMMatch)
	mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 7, Mode: "read_write", Priority: 0}}
	mq.fuzzyTMEntries["7:en:de:Hello A"] = []db.GetTMEntriesByIDsRow{
		{ID: 1, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello AB", TargetText: "second best"},
		{ID: 2, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "best"},
	}

	bodies := runStep(t, mq)

	if got := fmt.Sprint(tmMatchTargets(t, decodeBody(t, bodies[0]))); got != "[best]" {
		t.Errorf("tm_matches targets %s, want only the best", got)
	}
}
