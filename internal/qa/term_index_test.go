package qa

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A source in half-width katakana or full-width Latin finds a glossary term
// written normally, as the editor's lookup does; a fold that changes only
// the case adds nothing.
func TestTermIndex_FindsTermsAcrossWidthVariants(t *testing.T) {
	rows := []db.ListSettingsTermsForQARow{
		{ID: 1, ConceptID: 10, SourceTerm: "ウィンドウ", TargetTerm: "window", Status: "approved", SourceStatus: "approved"},
		{ID: 2, ConceptID: 20, SourceTerm: "server", TargetTerm: "Server", Status: "approved", SourceStatus: "approved"},
	}
	ix := newTermIndex(rows, false)
	for source, want := range map[string]int64{
		"ｳｨﾝﾄﾞｳを開く":           10,
		"Restart the ｓｅｒｖｅｒ.": 20,
		"Restart the SERVER.": 20,
	} {
		got := ix.concepts(source)
		if len(got) != 1 || got[0].ConceptID != want {
			t.Errorf("%q: concepts %+v, want concept %d", source, got, want)
		}
	}
	if got := termLookupText("Restart the SERVER."); got != "Restart the SERVER." {
		t.Errorf("a case-only fold adds text: %q", got)
	}
}
