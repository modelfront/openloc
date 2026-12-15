package pipeline

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// A line-break chip is "\n" in a segment's plain text, as every parser writes
// the source. An engine's tagged result must give the same plain target, or
// the words on either side of the break run together in active_text.
func TestTranslateFile_Tier2_LineBreakChipIsNewlineInPlainText(t *testing.T) {
	mq := newMockQuerier()
	mq.addFileProject(1, 10, nil, "en", []string{"de"})
	richSrc := `Line one<x id="1" ctype="lb"/>Line two`
	engineOut := `Zeile eins<x id="1" ctype="lb"/>Zeile zwei`
	mq.untranslated[1] = []db.ListUntranslatedByFileRow{
		{ID: 100, SegmentID: 1, TargetLanguage: "de", SourceText: "Line one\nLine two", SourceRichText: &richSrc},
	}

	engine := &fakeTaggedEngine{taggedOut: engineOut}
	svc := newService(mq, &passthroughTxRunner{q: mq}, nil, fixedEngine(engine)).SetTMSearch(mq, nil)
	if _, err := svc.TranslateFile(context.Background(), int64(1), 1, "en", "de", nil, TranslatePhases{UseMT: true}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}

	got := mtCallByID(mq.updateMTCalls, 100)
	if got == nil {
		t.Fatal("no MT update for row 100")
	}
	if strDeref(got.ActiveRichText) != engineOut {
		t.Errorf("active_rich_text = %q, want %q", strDeref(got.ActiveRichText), engineOut)
	}
	if want := "Zeile eins\nZeile zwei"; strDeref(got.ActiveText) != want {
		t.Errorf("active_text = %q, want %q", strDeref(got.ActiveText), want)
	}
}

// The same rule for every rich-to-plain conversion of an engine's output: the
// XLIFF chip, with or without original_tag, and the bare <br> the editor and
// the import of HTML in text write.
func TestStripInlineTags_LineBreakIsNewline(t *testing.T) {
	cases := map[string]string{
		`a<x id="1" ctype="lb"/>b`:                            "a\nb",
		`a<x id="7" ctype="lb" original_tag="br"/>b`:          "a\nb",
		`a<br>b<br/>c<br />d`:                                 "a\nb\nc\nd",
		`a<x id="2" ctype="x-xml-meta-ref"/>b`:                "ab",
		`<g id="1" ctype="bold">x</g><x id="2" ctype="lb"/>y`: "x\ny",
	}
	for in, want := range cases {
		if got := stripInlineTags(in); got != want {
			t.Errorf("stripInlineTags(%q) = %q, want %q", in, got, want)
		}
	}
}
