package parser

import (
	"errors"
	"os"
	"reflect"
	"strings"
	"testing"
)

func readXLIFF2Fixture(t *testing.T) []byte {
	t.Helper()
	doc, err := os.ReadFile("testdata/xliff2.xlf")
	if err != nil {
		t.Fatal(err)
	}
	return doc
}

func parseXLIFF2Fixture(t *testing.T) map[string]Segment {
	t.Helper()
	segs, err := XLIFF{}.Parse(readXLIFF2Fixture(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	out := map[string]Segment{}
	for i, s := range segs {
		if s.Position != i {
			t.Errorf("segment %q at index %d has position %d", s.Key, i, s.Position)
		}
		if _, dup := out[s.Key]; dup {
			t.Errorf("duplicate key %q", s.Key)
		}
		out[s.Key] = s
	}
	return out
}

func TestXLIFF2Parse_KeysTextAndTargets(t *testing.T) {
	segs, err := XLIFF{}.Parse(readXLIFF2Fixture(t))
	if err != nil {
		t.Fatalf("Parse: %v", err)
	}
	type row struct{ key, text, target string }
	var got []row
	for _, s := range segs {
		got = append(got, row{s.Key, s.Text, s.Target})
	}
	want := []row{
		{"greeting", "Hello", "Bonjour"},
		{"login.title", "Sign in", ""},
		{"intro:a", "First sentence.", ""},
		{"intro:b", "Second sentence.", "Deuxième phrase."},
		{"intro:3", "Third sentence.", "Troisième phrase."},
		{"codes", "Click here now and bold ACME.x", ""},
		{"f2/greeting", "Hello again", ""},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("segments:\n got %q\nwant %q", got, want)
	}
}

func TestXLIFF2Parse_ContextNotesAndLength(t *testing.T) {
	segs := parseXLIFF2Fixture(t)
	type ctx struct {
		stringID  string
		fileNotes []string
		notes     []string
		max       int
	}
	fileWide := []string{"File-wide note"}
	want := map[string]ctx{
		"greeting":    {"home.greeting", fileWide, []string{"Shown on the home page"}, 20},
		"login.title": {"login.title", fileWide, []string{"Sign-in screen"}, 0},
		"intro:a":     {"intro", fileWide, nil, 0},
		"f2/greeting": {"greeting", nil, nil, 0},
	}
	for key, w := range want {
		s := segs[key]
		if g := (ctx{s.StringID, s.FileNotes, s.Notes, s.MaxLength}); !reflect.DeepEqual(g, w) {
			t.Errorf("%s: got %+v, want %+v", key, g, w)
		}
	}
}

func TestXLIFF2Parse_InlineCodesMapOntoTheTagModel(t *testing.T) {
	s := parseXLIFF2Fixture(t)["codes"]
	want := `Click <g id="1" dataRefStart="d1" dataRefEnd="d2" fs:fs="b">here</g> now` +
		`<x id="2" dataRef="d3"></x> and <bx id="3" dataRef="d1" rid="3"></bx>bold` +
		`<ex startRef="3" dataRef="d2" rid="3"></ex> ` +
		`<bpt id="m1">&lt;mrk id="m1" translate="no"&gt;</bpt>ACME<ept id="m1">&lt;/mrk&gt;</ept>.` +
		`<x id="m2" type="comment" value="check" ctype="x-xliff2-sm"></x>x<x startRef="m2" ctype="x-xliff2-em"></x>`
	if s.RichText != want {
		t.Errorf("rich text:\n got %s\nwant %s", s.RichText, want)
	}
	if got := RichVisibleText(s.RichText); got != s.Text {
		t.Errorf("visible text of the rich text %q differs from the text %q", got, s.Text)
	}
}

func TestXLIFF2Parse_Status(t *testing.T) {
	segs := parseXLIFF2Fixture(t)
	want := map[string]*SegmentMeta{
		"greeting": {Confirmed: true, StatusKnown: true,
			Raw: map[string]string{"dialect": "xliff2", "state": "translated", "subState": "acme:checked"}},
		"login.title": nil,
		"intro:a":     {StatusKnown: true, Raw: map[string]string{"dialect": "xliff2", "state": "initial"}},
		"intro:b":     {Confirmed: true, StatusKnown: true, Raw: map[string]string{"dialect": "xliff2", "state": "reviewed"}},
		"intro:3":     {Confirmed: true, StatusKnown: true, Raw: map[string]string{"dialect": "xliff2", "state": "final"}},
	}
	for key, w := range want {
		if got := segs[key].Meta; !reflect.DeepEqual(got, w) {
			t.Errorf("%s: meta %+v, want %+v", key, got, w)
		}
	}
}

func TestXLIFF2TargetLanguage(t *testing.T) {
	lang, err := XLIFFTargetLanguage(readXLIFF2Fixture(t))
	if err != nil || lang != "fr" {
		t.Errorf("got %q, %v; want fr", lang, err)
	}
	lang, err = XLIFFTargetLanguage([]byte(`<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.1" srcLang="en"><file id="f"/></xliff>`))
	if err != nil || lang != "" {
		t.Errorf("no trgLang: got %q, %v; want empty", lang, err)
	}
}

func TestXLIFF2Parse_VersionsTwoOneAndTwoTwo(t *testing.T) {
	for _, v := range []string{"2.1", "2.2"} {
		doc := strings.Replace(string(readXLIFF2Fixture(t)), `version="2.0"`, `version="`+v+`"`, 1)
		segs, err := XLIFF{}.Parse([]byte(doc))
		if err != nil || len(segs) != 7 {
			t.Errorf("version %s: %d segments, %v", v, len(segs), err)
		}
	}
}

func TestXLIFF2Parse_NothingTranslatable(t *testing.T) {
	_, err := XLIFF{}.Parse([]byte(`<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en"><file id="f"><unit id="u" translate="no"><segment><source>x</source></segment></unit></file></xliff>`))
	if err == nil || !strings.Contains(err.Error(), "no translatable segments") {
		t.Errorf("got %v, want no translatable segments", err)
	}
}

// Groups nested deeper than any real file are refused instead of recursing
// without end, and inherited notes are capped while the file is read.
func TestXLIFF2Parse_RefusesDeepNestingAndCapsNotes(t *testing.T) {
	deep := maxXMLDepth + 5
	doc := `<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en"><file id="f">` +
		strings.Repeat(`<group>`, deep) + `<unit id="u"><segment><source>One</source></segment></unit>` + strings.Repeat(`</group>`, deep) + `</file></xliff>`
	if _, err := (XLIFF{}).Parse([]byte(doc)); !errors.Is(err, ErrXMLTooDeep) {
		t.Errorf("deep nesting: err = %v, want ErrXMLTooDeep", err)
	}

	notes := `<notes>` + strings.Repeat(`<note>n</note>`, MaxNotes*3) + `</notes>`
	doc = `<xliff xmlns="urn:oasis:names:tc:xliff:document:2.0" version="2.0" srcLang="en"><file id="f">` + notes +
		`<group id="g">` + notes + `<unit id="u"><notes>` + strings.Repeat(`<note>own</note>`, MaxNotes*3) + `</notes><segment><source>One</source></segment></unit></group></file></xliff>`
	segs, err := XLIFF{}.Parse([]byte(doc))
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || len(segs[0].FileNotes) != MaxNotes || len(segs[0].Notes) != MaxNotes {
		t.Fatalf("got %d segments; file notes %d, notes %d; want %d each", len(segs), len(segs[0].FileNotes), len(segs[0].Notes), MaxNotes)
	}
	// Group notes take at most half the cap: the unit's own notes fill the rest.
	for i, n := range segs[0].Notes {
		if want := map[bool]string{true: "n", false: "own"}[i < MaxNotes/2]; n != want {
			t.Fatalf("note %d is %q, want %q: the group's notes, then the unit's own", i, n, want)
		}
	}
}

// Only the root's own version attribute picks XLIFF 2: a 1.2 root carrying
// a tool's prefixed version (Trados writes sdl:version) stays a 1.2 file.
func TestXLIFFVersion_PrefixedVersionIsNotTheFilesVersion(t *testing.T) {
	for _, root := range []string{
		`<xliff version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2" xmlns:m="urn:example:tool" m:version="2.0">`,
		`<xliff xmlns:sdl="urn:example:sdl" sdl:version="2.0" version="1.2" xmlns="urn:oasis:names:tc:xliff:document:1.2">`,
	} {
		doc := root + `<file original="a" source-language="en" target-language="fr" datatype="plaintext"><body><trans-unit id="1"><source>One</source></trans-unit></body></file></xliff>`
		if isXLIFF2([]byte(doc)) {
			t.Errorf("%s: read as XLIFF 2", root)
		}
		segs, err := XLIFF{}.Parse([]byte(doc))
		if err != nil || len(segs) != 1 {
			t.Errorf("%s: %d segments, err %v; want the 1.2 unit", root, len(segs), err)
		}
	}
}
