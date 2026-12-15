package file

import (
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
)

// A tagged segment that comes back from Trados untouched, in the SDLXLIFF
// OpenLoc generated, is no change: its tags are read back as the stored ones.
func TestRestoreSDLTargets_UntouchedTaggedSegmentIsNoChange(t *testing.T) {
	source := `Press <g id="1" ctype="bold">Start</g>.`
	target := `Drücken Sie <g id="1" ctype="bold">Start</g>.`
	doc, err := parser.SerializeBilingualSDLXLIFF(parser.SDLXLIFFFile{
		Original: "a.docx", SourceLang: "en", TargetLang: "de", FileID: "f", Created: time.Now(),
	}, []parser.BilingualSegment{{
		Key: "p:1", SourceText: "Press Start.", SourceRichText: source,
		TargetText: "Drücken Sie Start.", TargetRichText: target, Status: "approved",
	}})
	if err != nil {
		t.Fatal(err)
	}
	incoming, err := parser.XLIFF{}.Parse(doc)
	if err != nil {
		t.Fatal(err)
	}
	key, text := "p:1", "Drücken Sie Start."
	rows := []db.ListTranslationsByFileForReimportRow{{
		TranslationID: 1, SegmentKey: &key, SourceText: "Press Start.", SourceRichText: &source,
		Status: db.TranslationStatusApproved, ActiveText: &text, ActiveRichText: &target,
	}}

	before, _ := computeReimportDiff(rows, incoming, diffOptions{})
	if before.UntouchedNoChange != 0 {
		t.Fatalf("without the restore the SDL tags should read as a change, got %+v", before)
	}
	restored := restoreSDLTargets(rows, incoming, nil)
	after, plan := computeReimportDiff(rows, restored, diffOptions{})
	if after.UntouchedNoChange != 1 || len(plan) != 0 {
		t.Errorf("want no change after the restore, got untouched=%d plan=%d", after.UntouchedNoChange, len(plan))
	}
	if incoming[0].TargetRichText == restored[0].TargetRichText {
		t.Error("restoreSDLTargets must not change the caller's slice")
	}
}

// Only an SDLXLIFF's targets are rewritten: another file keeps its tags.
func TestRestoreSDLTargets_OnlySDLXLIFF(t *testing.T) {
	key, stored := "p:1", `<g id="1" ctype="bold">A</g>`
	rows := []db.ListTranslationsByFileForReimportRow{{SegmentKey: &key, SourceRichText: &stored}}
	incoming := []parser.Segment{{
		Key: "p:1", RichText: `<g id="7">A</g>`, TargetRichText: `<g id="7">B</g>`,
		Meta: &parser.SegmentMeta{Raw: map[string]string{"dialect": "xliff"}},
	}}
	if got := restoreSDLTargets(rows, incoming, nil)[0].TargetRichText; got != `<g id="7">B</g>` {
		t.Errorf("a plain XLIFF target was rewritten: %s", got)
	}
}
