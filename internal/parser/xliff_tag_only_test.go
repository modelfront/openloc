package parser

import (
	"strings"
	"testing"
)

// A segment holding only inline tags (a page-number field, an image) is
// content: Trados counts it, so the import keeps it. A segment with neither
// text nor tags stays out, and so does a unit whose <seg-source> holds no
// <mrk mtype="seg"> (t7): Trados does not count it. Tag-only segments do not
// shift the keys of the text segments, so existing projects still match their
// files.
func TestXLIFFTagOnlySegmentsAreImported(t *testing.T) {
	segs, err := XLIFF{}.Parse(readFixture(t, "testdata/tag_only.sdlxliff"))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	type want struct {
		key, text, rich, target, targetRich string
		locked, confirmed                   bool
	}
	wants := []want{
		{key: "t1", text: "Introduction", target: "Einleitung", confirmed: true},
		{key: "t2", rich: `<x id="12"></x>`, targetRich: `<x id="12"></x>`, locked: true, confirmed: true},
		{key: "t3", rich: `<x id="13"></x>`},
		{key: "t4:4", text: "Page", target: "Seite", confirmed: true},
		{key: "t4:5", rich: `<x id="14"></x>`, targetRich: `<x id="14"></x>`, confirmed: true},
		{key: "t5", rich: `<g id="20"><x id="21"></x></g>`},
		{key: "t6:7", text: "Done.", target: "Fertig."},
	}
	if len(segs) != len(wants) {
		var keys []string
		for _, s := range segs {
			keys = append(keys, s.Key)
		}
		t.Fatalf("got %d segments (%s), want %d", len(segs), strings.Join(keys, ", "), len(wants))
	}
	for i, w := range wants {
		s := segs[i]
		if s.Key != w.key || s.Text != w.text || s.RichText != w.rich || s.Target != w.target || s.TargetRichText != w.targetRich {
			t.Errorf("segment %d = {%q %q %q %q %q}, want {%q %q %q %q %q}", i,
				s.Key, s.Text, s.RichText, s.Target, s.TargetRichText,
				w.key, w.text, w.rich, w.target, w.targetRich)
		}
		if s.Position != i {
			t.Errorf("segment %s position = %d, want %d", s.Key, s.Position, i)
		}
		locked, confirmed := false, false
		if s.Meta != nil {
			locked, confirmed = s.Meta.Locked, s.Meta.Confirmed
		}
		if locked != w.locked || confirmed != w.confirmed {
			t.Errorf("segment %s locked=%v confirmed=%v, want %v %v", s.Key, locked, confirmed, w.locked, w.confirmed)
		}
	}
}

// A plain XLIFF 1.2 unit whose <source> is only tags is a segment too; one
// with an empty <source> is not.
func TestXLIFFPlainTagOnlySource(t *testing.T) {
	doc := `<?xml version="1.0"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2"><file source-language="en" target-language="de" datatype="plaintext" original="a"><body>
<trans-unit id="1"><source>Hello</source></trans-unit>
<trans-unit id="2"><source><ph id="1">{0}</ph></source><target><ph id="1">{0}</ph></target></trans-unit>
<trans-unit id="3"><source><x id="2"/></source></trans-unit>
<trans-unit id="4"><source>  </source></trans-unit>
</body></file></xliff>`
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var got []string
	for _, s := range segs {
		got = append(got, s.Key+"="+s.RichText+"|"+s.TargetRichText)
	}
	want := []string{"1=|", `2=<ph id="1">{0}</ph>|<ph id="1">{0}</ph>`, `3=<x id="2"></x>|`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("segments = %q, want %q", got, want)
	}
}

// A <seg-source> with no <mrk mtype="seg"> drops only tags, never text: a
// unit with text there still imports from its <source>.
func TestXLIFFSegSourceWithoutMrkKeepsText(t *testing.T) {
	doc := `<?xml version="1.0"?>
<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2"><file source-language="en" target-language="de" datatype="plaintext" original="a"><body>
<trans-unit id="1"><source>Hello <x id="1"/></source><seg-source>Hello <x id="1"/></seg-source></trans-unit>
<trans-unit id="2"><source><x id="2"/> <x id="3"/></source><seg-source><x id="2"/> <x id="3"/></seg-source></trans-unit>
</body></file></xliff>`
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	if len(segs) != 1 || segs[0].Key != "1" || segs[0].Text != "Hello" {
		t.Fatalf("segments = %+v, want only unit 1 with its text", segs)
	}
}

func TestTagOnly(t *testing.T) {
	for _, c := range []struct {
		text, rich string
		want       bool
	}{
		{"", `<x id="1"></x>`, true},
		{" ", `<g id="1"> </g>`, true},
		{"", "", false},
		{"Hi", `<x id="1"></x>Hi`, false},
		{"Hi", "", false},
		{"", "Hello", false},
		{"", "<b>bold</b>", false},
		{"", `</g>`, true},
	} {
		if got := TagOnly(c.text, c.rich); got != c.want {
			t.Errorf("TagOnly(%q, %q) = %v, want %v", c.text, c.rich, got, c.want)
		}
	}
}

// Every inline element a stored tags-only target can hold is written back as
// tags, never as escaped text.
func TestXLIFFTargetXMLKeepsBareTags(t *testing.T) {
	for _, rich := range []string{`<x></x>`, `<x id="1"></x>`, `<g><x id="1"></x></g>`, `<it pos="open">&lt;b&gt;</it>`, `<ph>{0}</ph>`, `<bpt id="1">&lt;b&gt;</bpt><ept id="1">&lt;/b&gt;</ept>`} {
		if got := xliffTargetXML(rich); strings.Contains(got, "&lt;x") || strings.Contains(got, "&lt;g") || strings.Contains(got, "&lt;it") || strings.Contains(got, "&lt;ph") || strings.Contains(got, "&lt;bpt") {
			t.Errorf("xliffTargetXML(%q) = %q: tags escaped", rich, got)
		}
	}
}

// untouchedImport is what an import of the fixture stores for each segment,
// keyed as the export reads it: the target's rich text, else its text; a
// tag-only segment with no target gets its source tags.
func untouchedImport(segs []Segment) (map[string]string, map[string]SegmentState) {
	tr := map[string]string{}
	st := map[string]SegmentState{}
	for _, s := range segs {
		switch {
		case s.TargetRichText != "":
			tr[s.Key] = s.TargetRichText
		case s.Target != "":
			tr[s.Key] = s.Target
		case TagOnly(s.Text, s.RichText):
			tr[s.Key] = s.RichText
		default:
			continue
		}
		if s.Meta != nil {
			st[s.Key] = SegmentState{Confirmed: s.Meta.Confirmed, Locked: s.Meta.Locked, MayClear: true}
		}
	}
	return tr, st
}

// An untouched file exports as it came in: a tag-only target keeps its bytes
// and its conf and lock. A tag-only segment that came with no target gets its
// source tags, and an empty conf becomes Draft as for any other segment.
func TestXLIFFTagOnlyUntouchedExport(t *testing.T) {
	doc := string(readFixture(t, "testdata/tag_only.sdlxliff"))
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	tr, st := untouchedImport(segs)
	out, err := XLIFF{}.ReconstructWithState([]byte(doc), tr, st)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	want := replaceAll(t, doc,
		[2]string{`<target><mrk mtype="seg" mid="3"/></target>
        <sdl:seg-defs><sdl:seg id="3"/>`, `<target><mrk mtype="seg" mid="3"><x id="13"/></mrk></target>
        <sdl:seg-defs><sdl:seg id="3" conf="Draft"/>`},
		[2]string{`<seg-source><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></seg-source>`,
			`<seg-source><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></seg-source><target><mrk mtype="seg" mid="6"><g id="20"><x id="21"/></g></mrk></target>`},
	)
	if string(out) != want {
		t.Fatalf("export:\n%s\nwant:\n%s", out, want)
	}
}

// An edited tag-only target is written as tags, and its new state lands on
// its sdl:seg.
func TestXLIFFTagOnlyEditedExport(t *testing.T) {
	doc := string(readFixture(t, "testdata/tag_only.sdlxliff"))
	out, err := XLIFF{}.ReconstructWithState([]byte(doc),
		map[string]string{"t4:5": `<x id="14"></x> `, "t2": `<x id="12"></x><x id="12"></x>`},
		map[string]SegmentState{"t4:5": {Confirmed: false, Locked: true, MayClear: true}, "t2": {Confirmed: true, Locked: false, MayClear: true}})
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	want := replaceAll(t, doc,
		[2]string{`<target><mrk mtype="seg" mid="2"><x id="12"/></mrk></target>
        <sdl:seg-defs><sdl:seg id="2" locked="true" conf="ApprovedSignOff"/>`, `<target><mrk mtype="seg" mid="2"><x id="12"/><x id="12"/></mrk></target>
        <sdl:seg-defs><sdl:seg id="2" conf="ApprovedSignOff"/>`},
		[2]string{`<mrk mtype="seg" mid="5"><x id="14"/></mrk></target>
        <sdl:seg-defs><sdl:seg id="4" conf="Translated"/><sdl:seg id="5" conf="Translated"/>`,
			`<mrk mtype="seg" mid="5"><x id="14"/> </mrk></target>
        <sdl:seg-defs><sdl:seg id="4" conf="Translated"/><sdl:seg id="5" conf="Draft" locked="true"/>`},
	)
	if string(out) != want {
		t.Fatalf("export:\n%s\nwant:\n%s", out, want)
	}
}

func TestRichVisibleText(t *testing.T) {
	for rich, want := range map[string]string{
		`<x id="1"></x>`:      "",
		`<x id="1"/>`:         "",
		`<ph id="1">{0}</ph>`: "",
		`<bpt id="1">&lt;b&gt;</bpt><ept id="1">&lt;/b&gt;</ept>`: "",
		`<g id="1">Seite</g>`:  "Seite",
		`Seite <x id="1"></x>`: "Seite ",
		`<x id="1"></x> 12`:    " 12",
	} {
		if got := RichVisibleText(rich); got != want {
			t.Errorf("RichVisibleText(%q) = %q, want %q", rich, got, want)
		}
	}
}

// A target whose tag-like text is not a well-formed run of inline tags (a
// translator typed "<x>") is text: written escaped, never as raw XML.
func TestXLIFFTargetXMLEscapesLiteralTagText(t *testing.T) {
	for in, want := range map[string]string{
		"a <x> b </g>":        "a &lt;x&gt; b &lt;/g&gt;",
		"</g> only":           "&lt;/g&gt; only",
		"<g>open":             "&lt;g&gt;open",
		`<x></x>`:             `<x/>`,
		`<x/>`:                `<x/>`,
		`a <x id="1"/> b`:     `a <x id="1"/> b`,
		`<g id="1">Seite</g>`: `<g id="1">Seite</g>`,
	} {
		if got := xliffTargetXML(in); got != want {
			t.Errorf("xliffTargetXML(%q) = %q, want %q", in, got, want)
		}
	}
}

// A segment holding only an XLIFF 1.2 begin or end marker (<bx/>, <ex/>) is
// tag-only like one holding <x/>, and an untouched export writes it back as it
// came in.
func TestXLIFFBxExOnlySegments(t *testing.T) {
	doc := `<?xml version="1.0" encoding="utf-8"?>
<xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" xmlns="urn:oasis:names:tc:xliff:document:1.2" version="1.2">
  <file original="a.docx" datatype="x-sdlfilterframework2" source-language="en-US" target-language="de-DE">
    <body>
      <trans-unit id="b1">
        <source><bx id="1" rid="1"/></source>
        <seg-source><mrk mtype="seg" mid="1"><bx id="1" rid="1"/></mrk></seg-source>
        <target><mrk mtype="seg" mid="1"><bx id="1" rid="1"/></mrk></target>
      </trans-unit>
      <trans-unit id="b2">
        <source><ex id="2" rid="1"/></source>
        <seg-source><mrk mtype="seg" mid="2"><ex id="2" rid="1"/></mrk></seg-source>
        <target><mrk mtype="seg" mid="2"><ex id="2" rid="1"/></mrk></target>
      </trans-unit>
    </body>
  </file>
</xliff>`
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	var got []string
	for _, s := range segs {
		got = append(got, s.Key+"="+s.RichText+"|"+s.TargetRichText)
	}
	want := []string{`b1=<bx id="1" rid="1"></bx>|<bx id="1" rid="1"></bx>`, `b2=<ex id="2" rid="1"></ex>|<ex id="2" rid="1"></ex>`}
	if strings.Join(got, " ") != strings.Join(want, " ") {
		t.Fatalf("segments = %q, want %q", got, want)
	}
	tr, st := untouchedImport(segs)
	out, err := XLIFF{}.ReconstructWithState([]byte(doc), tr, st)
	if err != nil {
		t.Fatalf("Reconstruct: %v", err)
	}
	if string(out) != doc {
		t.Fatalf("export:\n%s\nwant the file unchanged", out)
	}
}
