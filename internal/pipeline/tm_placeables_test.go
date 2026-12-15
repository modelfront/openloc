package pipeline

import (
	"context"
	"encoding/json"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/placeable"
)

// A fuzzy hit whose source differs from the segment's only in a number or a
// termbase term is filled with the segment's number or the new term's
// approved translation, stays a fuzzy match, and its history row says how
// many values were replaced. A hit that differs in a word as well keeps the
// entry's target. "scanner" names two concepts; the one in the project's
// domain is swapped in. A source term marked forbidden is no term.
func TestTranslateFile_FuzzyHitTakesSegmentPlaceables(t *testing.T) {
	terms := []db.LookupSettingsTermsByTokensRow{
		{ConceptID: 1, SourceTerm: "printer", TargetTerm: "Drucker", Status: "approved", SourceStatus: "approved"},
		{ConceptID: 2, SourceTerm: "scanner", TargetTerm: "Scanner", Status: "approved", SourceStatus: "approved", Domain: "IT"},
		{ConceptID: 3, SourceTerm: "scanner", TargetTerm: "Abtaster", Status: "approved", SourceStatus: "approved", Domain: "Medicine"},
		{ConceptID: 4, SourceTerm: "plotter", TargetTerm: "Plotter", Status: "approved", SourceStatus: "forbidden"},
	}
	for _, tc := range []struct {
		name, source, entrySource, entryTarget, want string
		wantReplaced                                 int
	}{
		{"differs only in a number", "Order 12 boxes before Friday.",
			"Order 5 boxes before Friday.", "Bestellen Sie 5 Kartons vor Freitag.", "Bestellen Sie 12 Kartons vor Freitag.", 1},
		{"differs in a word too", "Order 12 boxes before Friday.",
			"Order 5 crates before Friday.", "Bestellen Sie 5 Kisten vor Freitag.", "Bestellen Sie 5 Kisten vor Freitag.", 0},
		{"differs only in a term", "Order 12 scanners for the scanner room.",
			"Order 12 scanners for the printer room.", "Bestellen Sie 12 Scanner für den Raum mit dem Drucker.",
			"Bestellen Sie 12 Scanner für den Raum mit dem Scanner.", 1},
		{"differs in a forbidden source term", "Order 12 scanners for the plotter room.",
			"Order 12 scanners for the printer room.", "Bestellen Sie 12 Scanner für den Raum mit dem Drucker.",
			"Bestellen Sie 12 Scanner für den Raum mit dem Drucker.", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			source := tc.source
			mq := newMockQuerier()
			mq.addFileProject(1, 10, nil, "en", []string{"de"})
			mq.setProjectFuzzyThreshold(10, 0.6)
			mq.setProjectLabels(10, "", "IT")
			mq.untranslated[1] = []db.ListUntranslatedByFileRow{{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: source}}
			mq.settingsTMs[langKey(10, "en", "de")] = []db.LookupSettingsTMsRow{{TmID: 50, Mode: "read_write", Priority: 0}}
			mq.settingsTerms[langKey(10, "en", "de")] = terms
			mq.fuzzyTMEntries["50:en:de:"+source] = []db.GetTMEntriesByIDsRow{{
				ID: 1, TmID: 50, SourceLanguage: "en", TargetLanguage: "de",
				SourceText: tc.entrySource, TargetText: tc.entryTarget, Status: db.TmEntryStatusConfirmed,
			}}

			svc := newMockService(mq, &passthroughTxRunner{q: mq}, nil).SetTMSearch(mq, nil)
			if _, err := svc.TranslateFile(context.Background(), 1, 1, "en", "de", nil, FullPipeline); err != nil {
				t.Fatalf("TranslateFile: %v", err)
			}
			if len(mq.updateTMFuzzyCalls) != 1 {
				t.Fatalf("fuzzy fills = %d, want 1", len(mq.updateTMFuzzyCalls))
			}
			if got := *mq.updateTMFuzzyCalls[0].ActiveText; got != tc.want {
				t.Errorf("filled %q, want %q", got, tc.want)
			}
			if len(mq.updateHumanCalls) != 0 {
				t.Errorf("a fuzzy fill was approved")
			}
			if len(mq.insertHistoryCalls) != 1 {
				t.Fatalf("history rows = %d, want 1", len(mq.insertHistoryCalls))
			}
			var details map[string]any
			if err := json.Unmarshal(mq.insertHistoryCalls[0].Details, &details); err != nil {
				t.Fatalf("history details: %v", err)
			}
			got, _ := details[placeable.HistoryDetail].(float64)
			if int(got) != tc.wantReplaced {
				t.Errorf("history %s = %v, want %d", placeable.HistoryDetail, details[placeable.HistoryDetail], tc.wantReplaced)
			}
			// The row keeps the count too, for the Match column; none is NULL.
			row := mq.updateActiveSourceCalls[0].TmPlaceablesReplaced
			if (tc.wantReplaced == 0) != (row == nil) || (row != nil && int(*row) != tc.wantReplaced) {
				t.Errorf("row tm_placeables_replaced = %v, want %d", row, tc.wantReplaced)
			}
		})
	}
}
