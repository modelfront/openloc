package parser

import (
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"regexp"
	"strings"
	"testing"
	"time"
)

func sdlFile() SDLXLIFFFile {
	return SDLXLIFFFile{
		Original: "manual.docx", SourceLang: "en-US", TargetLang: "de-DE",
		FileID: "7091fa49-0000-4000-8000-000000000001", Created: time.Date(2026, 12, 1, 9, 30, 0, 0, time.UTC),
	}
}

func intPtr(n int) *int { return &n }

func mustSerializeSDLXLIFF(t *testing.T, segs []BilingualSegment) []byte {
	t.Helper()
	out, err := SerializeBilingualSDLXLIFF(sdlFile(), segs)
	if err != nil {
		t.Fatalf("serialize: %v", err)
	}
	// The whole document is well-formed XML.
	dec := xml.NewDecoder(bytes.NewReader(out))
	for {
		if _, err := dec.Token(); errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			t.Fatalf("generated SDLXLIFF is not well-formed: %v\n%s", err, out)
		}
	}
	return out
}

func parseByKey(t *testing.T, doc []byte) map[string]Segment {
	t.Helper()
	segs, err := XLIFF{}.Parse(doc)
	if err != nil {
		t.Fatalf("parse back: %v", err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	return byKey
}

// The header carries what Trados needs to open the file as an SDLXLIFF:
// the sdl namespace and version, the framework datatype, the file id and a
// file type id.
func TestSerializeBilingualSDLXLIFF_Header(t *testing.T) {
	out := string(mustSerializeSDLXLIFF(t, []BilingualSegment{{Key: "p:1", SourceText: "Hello"}}))
	for _, want := range []string{
		`xmlns="urn:oasis:names:tc:xliff:document:1.2"`,
		`xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0"`,
		`sdl:version="1.0"`,
		`<file original="manual.docx" datatype="x-sdlfilterframework2" source-language="en-US" target-language="de-DE">`,
		`<value key="SDL:FileId">7091fa49-0000-4000-8000-000000000001</value>`,
		`<value key="SDL:CreationDate">12/01/2026 09:30:00</value>`,
		`<value key="SDL:OriginalFilePath">manual.docx</value>`,
		`<sdl:filetype-id>` + sdlxliffFileTypeID + `</sdl:filetype-id>`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("missing %s in\n%s", want, out)
		}
	}
}

// Every segment comes back under its segment_key, with its source and
// target text, whatever characters the key holds (split and joined rows).
func TestSerializeBilingualSDLXLIFF_ParsesBackByKey(t *testing.T) {
	segs := []BilingualSegment{
		{Key: "p:1", SourceText: "Press Start & wait.", TargetText: "Drücken Sie Start & warten Sie.", Status: "approved"},
		{Key: "p:2@123", SourceText: "Second piece.", TargetText: "Zweites Stück.", Status: "needs_review"},
		{Key: "a..b", SourceText: "Joined <block>.", TargetText: "Verbunden.", Status: "approved"},
		{Key: "p:4", SourceText: "Untranslated."},
	}
	byKey := parseByKey(t, mustSerializeSDLXLIFF(t, segs))
	if len(byKey) != len(segs) {
		t.Fatalf("got %d segments back, want %d: %v", len(byKey), len(segs), byKey)
	}
	for _, s := range segs {
		got, ok := byKey[s.Key]
		if !ok {
			t.Fatalf("key %q not read back", s.Key)
		}
		if got.Text != s.SourceText || got.Target != s.TargetText {
			t.Errorf("%s: got source %q target %q, want %q / %q", s.Key, got.Text, got.Target, s.SourceText, s.TargetText)
		}
	}
}

// Each segment's mrk mid and sdl:seg id agree and are unique in the file,
// as Trados numbers them.
func TestSerializeBilingualSDLXLIFF_MidsUniqueAndPaired(t *testing.T) {
	out := string(mustSerializeSDLXLIFF(t, []BilingualSegment{
		{Key: "a", SourceText: "One", TargetText: "Eins", Status: "approved"},
		{Key: "b", SourceText: "Two"},
		{Key: "c", SourceText: "Three", TargetText: "Drei", Status: "needs_review"},
	}))
	segSource := regexp.MustCompile(`<seg-source><mrk mtype="seg" mid="(\d+)">`).FindAllStringSubmatch(out, -1)
	sdlSegs := regexp.MustCompile(`<sdl:seg id="(\d+)"`).FindAllStringSubmatch(out, -1)
	if len(segSource) != 3 || len(sdlSegs) != 3 {
		t.Fatalf("want 3 seg-source mrks and 3 sdl:seg, got %d and %d\n%s", len(segSource), len(sdlSegs), out)
	}
	seen := map[string]bool{}
	for i := range segSource {
		mid := segSource[i][1]
		if seen[mid] {
			t.Errorf("mid %s used twice", mid)
		}
		seen[mid] = true
		if sdlSegs[i][1] != mid {
			t.Errorf("unit %d: sdl:seg id %s, mrk mid %s", i, sdlSegs[i][1], mid)
		}
	}
}

// Status, lock and match are written into sdl:seg as Trados records them,
// and the importer reads them back as the same state.
func TestSerializeBilingualSDLXLIFF_SegStateRoundTrips(t *testing.T) {
	segs := []BilingualSegment{
		{Key: "approved-tm", SourceText: "A", TargetText: "A1", Status: "approved", Origin: "tm", MatchPercent: intPtr(87)},
		{Key: "draft-mt", SourceText: "B", TargetText: "B1", Status: "needs_review", Origin: "mt"},
		{Key: "locked-human", SourceText: "C", TargetText: "C1", Status: "approved", Locked: true},
		{Key: "edited-tm", SourceText: "D", TargetText: "D1", Status: "needs_review", Origin: "tm", MatchPercent: intPtr(90), OriginEdited: true},
		{Key: "auto", SourceText: "E", TargetText: "E1", Status: "auto_approved", Origin: "tm", MatchPercent: intPtr(100)},
		{Key: "empty", SourceText: "F"},
	}
	out := mustSerializeSDLXLIFF(t, segs)
	byKey := parseByKey(t, out)

	pct := func(m *SegmentMeta) int {
		if m.MatchPercent == nil {
			return -1
		}
		return int(*m.MatchPercent)
	}
	cases := []struct {
		key                       string
		confirmed, locked, edited bool
		origin                    string
		percent                   int
		approval                  string
	}{
		{"approved-tm", true, false, false, MetaOriginTM, 87, "human"},
		{"draft-mt", false, false, false, MetaOriginMT, -1, ""},
		{"locked-human", true, true, false, MetaOriginHuman, -1, "human"},
		{"edited-tm", false, false, true, MetaOriginTM, 90, ""},
		{"auto", true, false, false, MetaOriginTM, 100, "auto"},
		{"empty", false, false, false, "", -1, ""},
	}
	for _, c := range cases {
		m := byKey[c.key].Meta
		if m == nil {
			t.Fatalf("%s: no meta read back", c.key)
		}
		if !m.StatusKnown || m.Confirmed != c.confirmed || m.Locked != c.locked || m.Edited != c.edited ||
			m.Origin != c.origin || pct(m) != c.percent || m.Approval != c.approval {
			t.Errorf("%s: got confirmed=%v locked=%v edited=%v origin=%q percent=%d approval=%q, want %+v",
				c.key, m.Confirmed, m.Locked, m.Edited, m.Origin, pct(m), m.Approval, c)
		}
	}
	// Approved is Translated (editable in Trados), never a sign-off.
	if s := string(out); strings.Contains(s, "ApprovedSignOff") || strings.Contains(s, "ApprovedTranslation") {
		t.Errorf("an approval must be written as Translated:\n%s", s)
	}
	// Who approved it is an sdl:value of the segment: Trados validates the
	// file against its schema and flags any attribute it does not declare.
	if s := string(out); strings.Contains(s, "openloc") {
		t.Errorf("a generated SDLXLIFF must not carry openloc attributes or namespaces:\n%s", s)
	}
	if s := string(out); !strings.Contains(s, `percent="100"><sdl:value key="OpenLocApproval">auto</sdl:value></sdl:seg>`) {
		t.Errorf("the auto approval is not an sdl:value of its sdl:seg:\n%s", s)
	}
}

// A context match (101) is Trados' CM: a 100% TM match whose text context
// matches.
func TestSerializeBilingualSDLXLIFF_ContextMatch(t *testing.T) {
	doc := mustSerializeSDLXLIFF(t, []BilingualSegment{
		{Key: "cm", SourceText: "A", TargetText: "A1", Status: "approved", Origin: "tm", MatchPercent: intPtr(101)},
	})
	seg := regexp.MustCompile(`<sdl:seg [^>]*>`).FindString(string(doc))
	for _, want := range []string{`origin="tm"`, `percent="100"`, `text-match="SourceAndTarget"`} {
		if !strings.Contains(seg, want) {
			t.Errorf("context match sdl:seg %s lacks %s", seg, want)
		}
	}
	// Read back, it is a context match again.
	if m := parseByKey(t, doc)["cm"].Meta; m == nil || m.MatchPercent == nil || *m.MatchPercent != 101 {
		t.Errorf("a CM reads back as %+v, want 101", m)
	}
}

// Inline tags become SDLXLIFF tags that reference a tag-def in the header,
// the target's tags reference the same defs as the source's, and the text
// reads back unchanged.
func TestSerializeBilingualSDLXLIFF_InlineTags(t *testing.T) {
	segs := []BilingualSegment{{
		Key:            "p:1",
		SourceText:     "Press Start now.",
		SourceRichText: `Press <g id="1" ctype="bold">Start</g> now.<x id="2" ctype="lb" original_tag="br"/>`,
		TargetText:     "Drücken Sie jetzt Start.",
		TargetRichText: `Drücken Sie jetzt <g id="1" ctype="bold">Start</g>.<x id="2" ctype="lb" original_tag="br"/>`,
		Status:         "approved",
	}, {
		Key:            "p:2",
		SourceText:     "Click here.",
		SourceRichText: `Click <bpt id="1">&lt;a href="x"&gt;</bpt>here<ept id="1">&lt;/a&gt;</ept>.<ph id="2">&lt;img/&gt;</ph>`,
	}}
	out := mustSerializeSDLXLIFF(t, segs)
	s := string(out)

	defs := regexp.MustCompile(`<tag id="([^"]+)">`).FindAllStringSubmatch(s, -1)
	if len(defs) != 5 {
		t.Fatalf("want 5 tag-defs (g, x, bpt, ept, ph), got %d\n%s", len(defs), s)
	}
	defined := map[string]bool{}
	for _, d := range defs {
		if defined[d[1]] {
			t.Errorf("tag-def id %s defined twice", d[1])
		}
		defined[d[1]] = true
	}
	body := s[strings.Index(s, "<body>"):]
	for _, ref := range regexp.MustCompile(`<(?:g|x) id="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		if !defined[ref[1]] {
			t.Errorf("body tag id %s has no tag-def", ref[1])
		}
	}
	if strings.Contains(body, `ctype=`) || strings.Contains(body, `<bpt`) || strings.Contains(body, `<ph`) {
		t.Errorf("body must hold only SDL g/x tags:\n%s", body)
	}
	// The original markup is kept in the tag-defs, for Trados to show.
	if !strings.Contains(s, `&lt;a href=&quot;x&quot;&gt;`) && !strings.Contains(s, `&lt;a href="x"&gt;`) {
		t.Errorf("tag-def lost the original markup:\n%s", s)
	}
	// The target's g references the same def as the source's.
	unit := s[strings.Index(s, `<trans-unit id="p:1"`):strings.Index(s, `<trans-unit id="p:2"`)]
	src := regexp.MustCompile(`<g id="([^"]+)">Start</g>`).FindAllStringSubmatch(unit, -1)
	if len(src) != 3 || src[0][1] != src[1][1] || src[1][1] != src[2][1] {
		t.Errorf("source, seg-source and target g must share one tag-def: %v", src)
	}

	byKey := parseByKey(t, out)
	if got := byKey["p:1"]; got.Text != "Press Start now." || got.Target != "Drücken Sie jetzt Start." {
		t.Errorf("p:1 read back as %q / %q", got.Text, got.Target)
	}
	if got := byKey["p:2"]; got.Text != "Click here." {
		t.Errorf("p:2 source read back as %q", got.Text)
	}
}

// Unbalanced stored tags cannot be nested safely: the plain text is written.
func TestSerializeBilingualSDLXLIFF_UnbalancedRichFallsBackToPlain(t *testing.T) {
	out := mustSerializeSDLXLIFF(t, []BilingualSegment{{
		Key: "p:1", SourceText: "Broken bold", SourceRichText: `<g id="1">Broken bold`,
	}})
	if got := parseByKey(t, out)["p:1"].Text; got != "Broken bold" {
		t.Errorf("got %q", got)
	}
}

func TestSerializeBilingualSDLXLIFF_RequiredFields(t *testing.T) {
	seg := []BilingualSegment{{Key: "k", SourceText: "x"}}
	for name, f := range map[string]SDLXLIFFFile{
		"original": {SourceLang: "en", TargetLang: "de", FileID: "id"},
		"source":   {Original: "a", TargetLang: "de", FileID: "id"},
		"target":   {Original: "a", SourceLang: "en", FileID: "id"},
		"file id":  {Original: "a", SourceLang: "en", TargetLang: "de"},
	} {
		if _, err := SerializeBilingualSDLXLIFF(f, seg); err == nil {
			t.Errorf("missing %s: want an error", name)
		}
	}
	if _, err := SerializeBilingualSDLXLIFF(sdlFile(), []BilingualSegment{{SourceText: "x"}}); err == nil {
		t.Error("empty key: want an error")
	}
}
