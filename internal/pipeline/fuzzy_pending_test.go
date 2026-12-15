package pipeline

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/segmentprompt"
)

// A fuzzy hit on another project's pending entry, as an index that lags
// behind returns it, never fills the segment; the project's own pending entry
// does.
func TestTranslateFile_FuzzySkipsAnotherProjectsPendingEntry(t *testing.T) {
	for _, tc := range []struct {
		name       string
		owner      int64
		wantFilled bool
	}{
		{"another project's pending entry", 99, false},
		{"own pending entry", 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			projectID := int64(10)
			mq := newMockQuerier()
			mq.addFileProject(1, projectID, nil, "en", []string{"de"})
			mq.setProjectFuzzyThreshold(projectID, 0.6)
			mq.untranslated[1] = []db.ListUntranslatedByFileRow{
				{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Link to reset your password."},
			}
			mq.settingsTMs[langKey(projectID, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 50, Mode: "read_write", Priority: 0}}
			owner := tc.owner
			mq.fuzzyTMEntries["50:en:de:Link to reset your password."] = []db.GetTMEntriesByIDsRow{{
				ID: 1, TmID: 50, SourceLanguage: "en", TargetLanguage: "de",
				SourceText: "Reset your password.", TargetText: "Setzen Sie Ihr Passwort zurück.",
				Status: db.TmEntryStatusPending, ProjectID: &owner,
			}}

			svc := newMockService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, nil)
			if _, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline); err != nil {
				t.Fatalf("TranslateFile: %v", err)
			}
			if filled := len(mq.updateTMFuzzyCalls) == 1; filled != tc.wantFilled {
				t.Fatalf("fuzzy fills %d, want filled=%v", len(mq.updateTMFuzzyCalls), tc.wantFilled)
			}
		})
	}
}

// The prompt's tm_match follows the same rule: another project's pending
// entry is not sent, the project's own is.
func TestRunAIStep_TMMatchSkipsAnotherProjectsPendingEntry(t *testing.T) {
	for _, tc := range []struct {
		name     string
		owner    int64
		wantSent bool
	}{
		{"another project's pending entry", 99, false},
		{"own pending entry", 10, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			mq := llmStepFixture(t, segmentprompt.KeyTMMatch)
			mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 7, Mode: "read_write", Priority: 0}}
			owner := tc.owner
			mq.fuzzyTMEntries["7:en:de:Hello A"] = []db.GetTMEntriesByIDsRow{{
				ID: 1, TmID: 7, SourceLanguage: "en", TargetLanguage: "de", SourceText: "Hello A", TargetText: "Hallo A (aus TM)",
				Status: db.TmEntryStatusPending, ProjectID: &owner,
			}}
			_, sent := decodeBody(t, runStep(t, mq)[0])["tm_matches"]
			if sent != tc.wantSent {
				t.Fatalf("tm_matches sent = %v, want %v", sent, tc.wantSent)
			}
		})
	}
}
