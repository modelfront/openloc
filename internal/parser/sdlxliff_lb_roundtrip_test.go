package parser

import "testing"

// An XLIFF 1.2 upload with a cross-reference and a line-break tag, sent to
// Trados as a bilingual SDLXLIFF and brought back untouched, gets back the
// tags it was stored with.
func TestSDLXLIFFRoundTrip_XLIFF12LineBreakUpload(t *testing.T) {
	upload := `<?xml version="1.0" encoding="UTF-8"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">
  <file original="a.xml" source-language="en-US" target-language="de-DE" datatype="xml">
    <body>
      <trans-unit id="u1">
        <source><x id="1" ctype="x-xml-meta-ref" original_markup="&lt;meta-ref type=&quot;static&quot; linkid=&quot;1&quot;&gt;"/> <x id="2" ctype="lb"/>Alarm tone</source>
        <target state="needs-review-translation"><x id="1" ctype="x-xml-meta-ref" original_markup="&lt;meta-ref type=&quot;static&quot; linkid=&quot;1&quot;&gt;"/><x id="2" ctype="lb"/>Alarmton</target>
      </trans-unit>
    </body>
  </file>
</xliff>`
	segs, err := XLIFF{}.Parse([]byte(upload))
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse upload: %v (%d segments)", err, len(segs))
	}
	up := segs[0]
	if up.TargetRichText == "" {
		t.Fatalf("upload target has no rich text")
	}

	doc := mustSerializeSDLXLIFF(t, []BilingualSegment{{
		Key: up.Key, SourceText: up.Text, SourceRichText: up.RichText,
		TargetText: up.Target, TargetRichText: up.TargetRichText, Status: "approved",
	}})
	back := parseByKey(t, doc)[up.Key]
	got, plain, ok := RestoreSDLTags(up.RichText, back.RichText, back.TargetRichText, back.Target, SDLLineBreakTagIDs(doc))
	if !ok {
		t.Fatalf("restore refused: source %s target %s", back.RichText, back.TargetRichText)
	}
	if !XLIFFRichTextEqual(got, up.TargetRichText) {
		t.Errorf("restored target\n %s\nwant\n %s", got, up.TargetRichText)
	}
	if plain != up.Target {
		t.Errorf("restored plain %q, want %q", plain, up.Target)
	}
}

// A line break the translator typed in the editor is a tag the source does
// not have (`original_tag="br"`). After the Trados round trip it is still a
// line break, not a bare <x id="N"></x>.
func TestSDLXLIFFRoundTrip_TypedLineBreakStaysLineBreak(t *testing.T) {
	storedSource := `A <x id="1" ctype="lb"></x>B`
	storedTarget := `a<x id="2" ctype="lb" original_tag="br"/>a <x id="1" ctype="lb"></x>b`
	doc := mustSerializeSDLXLIFF(t, []BilingualSegment{{
		Key: "k", SourceText: "A B", SourceRichText: storedSource,
		TargetText: "a\na b", TargetRichText: storedTarget, Status: "approved",
	}})
	back := parseByKey(t, doc)["k"]
	got, plain, ok := RestoreSDLTags(storedSource, back.RichText, back.TargetRichText, back.Target, SDLLineBreakTagIDs(doc))
	if !ok {
		t.Fatalf("restore refused: source %s target %s", back.RichText, back.TargetRichText)
	}
	if got != storedTarget {
		t.Errorf("restored target\n %s\nwant\n %s", got, storedTarget)
	}
	if plain != "a\na b" {
		t.Errorf("restored plain %q, want %q", plain, "a\na b")
	}
}

// Only a tag-def named "lb" in the header counts; a body that names one
// does not.
func TestSDLLineBreakTagIDs(t *testing.T) {
	doc := `<xliff><file><header><tag-defs><tag id="1"><ph name="lb">&lt;x/&gt;</ph></tag><tag id="2"><ph name="x-xml-meta-ref">m</ph></tag><tag id="3"><bpt name="bold">b</bpt><ept name="bold">e</ept></tag></tag-defs></header>` +
		`<body><tag id="9"><ph name="lb"/></tag></body></file></xliff>`
	got := SDLLineBreakTagIDs([]byte(doc))
	if len(got) != 1 || !got["1"] {
		t.Errorf("got %v, want only tag 1", got)
	}
	if got := SDLLineBreakTagIDs([]byte("not xml <")); len(got) != 0 {
		t.Errorf("not XML: got %v, want none", got)
	}
}
