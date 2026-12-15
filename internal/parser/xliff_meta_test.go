package parser

import (
	"os"
	"testing"
)

// wantMeta is the expected import metadata of one segment; nil Meta means the
// file says nothing about it.
type wantMeta struct {
	none      bool
	confirmed bool
	locked    bool
	origin    string
	percent   int // -1: no percent
	edited    bool
}

func parseMetaFixture(t *testing.T, name string) map[string]Segment {
	t.Helper()
	content, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := XLIFF{}.Parse(content)
	if err != nil {
		t.Fatalf("parse %s: %v", name, err)
	}
	byKey := make(map[string]Segment, len(segs))
	for _, s := range segs {
		byKey[s.Key] = s
	}
	return byKey
}

func checkMeta(t *testing.T, segs map[string]Segment, want map[string]wantMeta) {
	t.Helper()
	if len(segs) != len(want) {
		t.Errorf("got %d segments, want %d", len(segs), len(want))
	}
	for key, w := range want {
		s, ok := segs[key]
		if !ok {
			t.Errorf("%s: segment missing", key)
			continue
		}
		m := s.Meta
		if w.none {
			if m != nil {
				t.Errorf("%s: meta = %+v, want none", key, *m)
			}
			continue
		}
		if m == nil {
			t.Errorf("%s: meta missing", key)
			continue
		}
		if m.Confirmed != w.confirmed || m.Locked != w.locked || m.Origin != w.origin || m.Edited != w.edited {
			t.Errorf("%s: confirmed=%v locked=%v origin=%q edited=%v, want %v %v %q %v", key, m.Confirmed, m.Locked, m.Origin, m.Edited, w.confirmed, w.locked, w.origin, w.edited)
		}
		got := -1
		if m.MatchPercent != nil {
			got = int(*m.MatchPercent)
		}
		if got != w.percent {
			t.Errorf("%s: percent=%d, want %d", key, got, w.percent)
		}
		if len(m.Raw) == 0 {
			t.Errorf("%s: raw attributes missing", key)
		}
	}
}

func TestXLIFFMeta_SDLXLIFF(t *testing.T) {
	segs := parseMetaFixture(t, "meta.sdlxliff")
	checkMeta(t, segs, map[string]wantMeta{
		// Locked TM match left at Draft: locked but not confirmed.
		"u1": {locked: true, origin: MetaOriginTM, percent: 100},
		// Translator edit of an 85% match: the prev-origin gives the match.
		"u2:2": {confirmed: true, origin: MetaOriginTM, percent: 85, edited: true},
		"u2:3": {origin: MetaOriginTM, percent: 99},
		"u3":   {confirmed: true, origin: MetaOriginMT, percent: -1},
		// A document (perfect) match is a context match.
		"u4": {locked: true, origin: MetaOriginTM, percent: 101},
		// An auto-propagated repetition keeps the match Trados recorded.
		"u5": {confirmed: true, origin: MetaOriginTM, percent: 100},
		"u6": {none: true},
	})
	if m := segs["u1"].Meta; m == nil || m.Raw["origin-system"] != "Example TM" || m.Raw["dialect"] != "sdlxliff" {
		t.Errorf("u1 raw attributes = %+v", m)
	}
}

// sdlUnit is one SDLXLIFF trans-unit whose sdl:seg carries segAttrs and, when
// prev is not empty, an sdl:prev-origin with the attributes prev.
func sdlUnit(id, segAttrs, prev string) string {
	inner := ""
	if prev != "" {
		inner = `<sdl:prev-origin ` + prev + `/>`
	}
	return `<trans-unit id="` + id + `"><source>A.</source>` +
		`<seg-source><mrk mtype="seg" mid="` + id + `">A.</mrk></seg-source>` +
		`<target><mrk mtype="seg" mid="` + id + `">B.</mrk></target>` +
		`<sdl:seg-defs><sdl:seg id="` + id + `" conf="Draft" ` + segAttrs + `>` + inner +
		`</sdl:seg></sdl:seg-defs></trans-unit>`
}

// sdlDoc is an SDLXLIFF file holding units.
func sdlDoc(units ...string) string {
	doc := `<?xml version="1.0" encoding="utf-8"?><xliff xmlns:sdl="http://sdl.com/FileTypes/SdlXliff/1.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">` +
		`<file original="a" source-language="en" target-language="de" datatype="x-sdlfilterframework2"><body>`
	for _, u := range units {
		doc += u
	}
	return doc + `</body></file></xliff>`
}

func parseSDLUnits(t *testing.T, units ...string) map[string]Segment {
	t.Helper()
	return parseSDLDoc(t, sdlDoc(units...))
}

func parseSDLDoc(t *testing.T, doc string) map[string]Segment {
	t.Helper()
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	return byKey
}

// Only a translator's edit (interactive) keeps the earlier fill's match:
// propagated or copied-source text did not come from that fill.
func TestXLIFFMeta_SDLPrevOriginOnlyForInteractive(t *testing.T) {
	prev := `origin="tm" percent="90"`
	segs := parseSDLUnits(t,
		sdlUnit("1", `origin="interactive"`, prev),
		sdlUnit("2", `origin="auto-propagated"`, prev),
		sdlUnit("3", `origin="source"`, prev))
	checkMeta(t, segs, map[string]wantMeta{
		"1": {origin: MetaOriginTM, percent: 90, edited: true},
		"2": {origin: MetaOriginHuman, percent: -1},
		"3": {origin: MetaOriginHuman, percent: -1},
	})
}

// Trados records the match an auto-propagated fill carries; it is read as a
// TM match, on the segment or as the fill a translator then edited. Without a
// percent the fill is a person's text.
func TestXLIFFMeta_SDLAutoPropagatedPercent(t *testing.T) {
	segs := parseSDLUnits(t,
		sdlUnit("1", `origin="interactive"`, `origin="auto-propagated" percent="78"`),
		sdlUnit("2", `origin="interactive"`, `origin="auto-propagated"`),
		sdlUnit("3", `origin="auto-propagated" percent="100"`, ""),
		sdlUnit("4", `origin="auto-propagated"`, ""))
	checkMeta(t, segs, map[string]wantMeta{
		"1": {origin: MetaOriginTM, percent: 78, edited: true},
		"2": {origin: MetaOriginHuman, percent: -1},
		"3": {origin: MetaOriginTM, percent: 100},
		"4": {origin: MetaOriginHuman, percent: -1},
	})
}

func TestXLIFFMeta_XLIFF12(t *testing.T) {
	checkMeta(t, parseMetaFixture(t, "meta.xlf"), map[string]wantMeta{
		"k1":  {confirmed: true, origin: MetaOriginTM, percent: 100},
		"k2":  {origin: MetaOriginTM, percent: 83},
		"k3":  {confirmed: true, origin: MetaOriginMT, percent: -1},
		"k4":  {origin: MetaOriginTM, percent: 101},
		"k5":  {confirmed: true, percent: -1},
		"k6":  {confirmed: true, percent: -1},
		"k7":  {origin: MetaOriginTM, percent: 91},
		"k8":  {none: true},
		"k9":  {percent: -1},
		"k10": {locked: true, origin: MetaOriginTM, percent: 100},
	})
}

func TestXLIFFMeta_MemoQ(t *testing.T) {
	checkMeta(t, parseMetaFixture(t, "meta.mqxliff"), map[string]wantMeta{
		"1": {confirmed: true, locked: true, origin: MetaOriginTM, percent: 100},
		"2": {origin: MetaOriginTM, percent: 87},
		"3": {confirmed: true, percent: -1},
		"4": {origin: MetaOriginMT, percent: -1},
		// memoQ's double context match counts as a context match.
		"5": {origin: MetaOriginTM, percent: 101},
	})
}

func TestXLIFFMeta_Phrase(t *testing.T) {
	checkMeta(t, parseMetaFixture(t, "meta.mxliff"), map[string]wantMeta{
		"a:1": {confirmed: true, locked: true, origin: MetaOriginTM, percent: 101},
		"a:2": {origin: MetaOriginTM, percent: 86},
		"a:3": {origin: MetaOriginMT, percent: -1},
	})
}

// OpenLoc's own bilingual export reads back with the status, lock, origin and
// score it was written with.
func TestXLIFFMeta_BilingualExportRoundTrip(t *testing.T) {
	p100, p83 := 100, 83
	out, err := SerializeBilingualXLIFF("guide.docx", "en", "es", []BilingualSegment{
		{Key: "a", SourceText: "One", TargetText: "Uno", Status: "approved", Origin: "tm", MatchPercent: &p100},
		{Key: "b", SourceText: "Two", TargetText: "Dos", Status: "needs_review", Origin: "tm", MatchPercent: &p83},
		{Key: "c", SourceText: "Three", TargetText: "Tres", Status: "needs_review", Locked: true, Origin: "mt"},
		{Key: "d", SourceText: "Four", TargetText: "Cuatro", Status: "approved", Locked: true},
		{Key: "e", SourceText: "Five", TargetText: "Cinco", Status: "auto_approved", Origin: "ape"},
	})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := XLIFF{}.Parse(out)
	if err != nil {
		t.Fatal(err)
	}
	byKey := map[string]Segment{}
	for _, s := range segs {
		byKey[s.Key] = s
	}
	checkMeta(t, byKey, map[string]wantMeta{
		"a": {confirmed: true, origin: MetaOriginTM, percent: 100},
		"b": {origin: MetaOriginTM, percent: 83},
		// Locked but unconfirmed stays unconfirmed: not signed-off.
		"c": {locked: true, origin: MetaOriginMT, percent: -1},
		"d": {confirmed: true, locked: true, percent: -1},
		"e": {confirmed: true, origin: MetaOriginMT, percent: -1},
	})
}

// Trados writes a context match as a 100% TM match on source and target
// text; it reads as 101, on the segment and as the fill a translator edited.
// A 100% match on the source text only stays 100.
func TestXLIFFMeta_SDLContextMatch(t *testing.T) {
	cm := `origin="tm" percent="100" text-match="SourceAndTarget"`
	segs := parseSDLUnits(t,
		sdlUnit("1", cm, ""),
		sdlUnit("2", `origin="interactive"`, cm),
		sdlUnit("3", `origin="tm" percent="100" text-match="Source"`, ""),
		sdlUnit("4", `origin="tm" percent="90" text-match="SourceAndTarget"`, ""))
	checkMeta(t, segs, map[string]wantMeta{
		"1": {origin: MetaOriginTM, percent: 101},
		"2": {origin: MetaOriginTM, percent: 101, edited: true},
		"3": {origin: MetaOriginTM, percent: 100},
		"4": {origin: MetaOriginTM, percent: 90},
	})
}
