package parser

import "testing"

// A target that comes back from Trados names its tags by tag-def id. Read
// against the segment's stored source, its tags become the stored ones
// again, and its plain text OpenLoc's, so an untouched segment compares
// equal to what OpenLoc has.
func TestRestoreSDLTags_GeneratedFileRoundTrip(t *testing.T) {
	storedSource := `Press <g id="1" ctype="bold">Start</g> now.<x id="2" ctype="lb" original_tag="br"/> <bpt id="3">&lt;a&gt;</bpt>here<ept id="3">&lt;/a&gt;</ept>`
	storedTarget := `Drücken Sie <g id="1" ctype="bold">Start</g>.<x id="2" ctype="lb" original_tag="br"/> <bpt id="3">&lt;a&gt;</bpt>hier<ept id="3">&lt;/a&gt;</ept>`
	doc := mustSerializeSDLXLIFF(t, []BilingualSegment{
		{Key: "other", SourceText: "Before", SourceRichText: `<g id="1" ctype="italic">Before</g>`},
		{Key: "p:1", SourceText: "Press Start now. here", SourceRichText: storedSource,
			TargetText: "Drücken Sie Start. hier", TargetRichText: storedTarget, Status: "approved"},
	})
	seg := parseByKey(t, doc)["p:1"]
	if seg.RichText == storedSource {
		t.Fatalf("the file should carry SDL tags, not the stored ones: %s", seg.RichText)
	}

	got, plain, ok := RestoreSDLTags(storedSource, seg.RichText, seg.TargetRichText, seg.Target, nil)
	if !ok {
		t.Fatalf("restore refused: source %s target %s", seg.RichText, seg.TargetRichText)
	}
	if !XLIFFRichTextEqual(got, storedTarget) {
		t.Errorf("restored target\n %s\nwant\n %s", got, storedTarget)
	}
	// The line break reads as "\n", as OpenLoc stores it.
	if want := "Drücken Sie Start.\n hier"; plain != want {
		t.Errorf("restored plain %q, want %q", plain, want)
	}
}

// A translator who moves tags and drops one in Trados gets the stored tags
// in their new places.
func TestRestoreSDLTags_MovedAndDroppedTags(t *testing.T) {
	storedSource := `<g id="1" ctype="bold">A</g> b<x id="2" ctype="lb"/>`
	incomingSource := `<g id="7">A</g> b<x id="8"></x>`
	got, _, ok := RestoreSDLTags(storedSource, incomingSource, `B <g id="7">a</g>`, "", nil)
	if !ok {
		t.Fatal("restore refused")
	}
	if want := `B <g id="1" ctype="bold">a</g>`; !XLIFFRichTextEqual(got, want) {
		t.Errorf("got %s, want %s", got, want)
	}
}

// When the file's source tags do not line up with the stored ones, the
// target is left as the file has it.
func TestRestoreSDLTags_MismatchRefuses(t *testing.T) {
	for name, c := range map[string]struct{ stored, incoming string }{
		"count":       {`<g id="1">A</g>`, `<g id="7">A</g><x id="8"></x>`},
		"kind":        {`<g id="1">A</g>`, `<x id="7"></x>A`},
		"no stored":   {``, `<g id="7">A</g>`},
		"no incoming": {`<g id="1">A</g>`, `A`},
	} {
		if _, _, ok := RestoreSDLTags(c.stored, c.incoming, `<g id="7">B</g>`, "", nil); ok {
			t.Errorf("%s: want no restore", name)
		}
	}
}

// A target tag the source does not have (Trados added it) stays as it is.
func TestRestoreSDLTags_UnknownTargetTagKept(t *testing.T) {
	got, _, ok := RestoreSDLTags(`<g id="1" ctype="bold">A</g>`, `<g id="7">A</g>`, `<g id="7">B</g><x id="99"></x>`, "", nil)
	if !ok {
		t.Fatal("restore refused")
	}
	if want := `<g id="1" ctype="bold">B</g><x id="99"></x>`; got != want {
		t.Errorf("got %s, want %s", got, want)
	}
}

// The restored target carries the tags exactly as OpenLoc stored them, in
// the stored form (an empty element as <x …></x>), not a rewritten one.
func TestRestoreSDLTags_KeepsStoredForm(t *testing.T) {
	storedSource := `A<x id="1" ctype="lb"></x>B <g id="2" ctype="bold">C</g>`
	storedTarget := `a<x id="1" ctype="lb"></x>b <g id="2" ctype="bold">c</g>`
	doc := mustSerializeSDLXLIFF(t, []BilingualSegment{{
		Key: "k", SourceText: "AB C", SourceRichText: storedSource,
		TargetText: "ab c", TargetRichText: storedTarget, Status: "approved",
	}})
	seg := parseByKey(t, doc)["k"]
	got, _, ok := RestoreSDLTags(storedSource, seg.RichText, seg.TargetRichText, "", nil)
	if !ok || got != storedTarget {
		t.Errorf("restored %q (ok=%v), want exactly %q", got, ok, storedTarget)
	}
}

// A file whose source already holds the stored tags (an uploaded Trados
// SDLXLIFF) needs no restore: the target is left exactly as read.
func TestRestoreSDLTags_FileWithStoredTagsUnchanged(t *testing.T) {
	stored := `Press <g id="647" xid="a1">Start</g><x id="4"></x>`
	target := `Drücken <g id="647" xid="a1">Start</g><x id="4"></x>`
	if got, _, ok := RestoreSDLTags(stored, stored, target, "", nil); ok || got != target {
		t.Errorf("got %q ok=%v, want the target unchanged and no restore", got, ok)
	}
}
