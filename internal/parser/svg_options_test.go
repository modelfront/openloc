package parser

import (
	"errors"
	"slices"
	"strings"
	"testing"
)

const svgOptionsSource = `<svg xmlns="http://www.w3.org/2000/svg">` +
	`<title>Window brochure</title><desc>Front page artwork</desc>` +
	`<text x="0" y="10">Energy saving</text>` +
	`<g id="legal"><text x="0" y="20">Legal small print</text></g>` +
	`<text x="0" y="30" class="brand">ACME</text>` +
	`<text x="0" y="40" translate="no">Keep me</text>` +
	`<text x="0" y="50">Order AB-1234 today</text>` +
	`</svg>`

func svgTextsWith(t *testing.T, o ParseOptions) []string {
	t.Helper()
	p, err := GetParserWith("svg", o)
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte(svgOptionsSource))
	if err != nil {
		t.Fatal(err)
	}
	_, texts := svgKeysAndTexts(segs)
	return texts
}

// No options and the default options read alike: every text, the title and
// the description, and translate="no" leaves a text out.
func TestSVGOptions_DefaultsMatchNoOptions(t *testing.T) {
	want := []string{"Window brochure", "Front page artwork", "Energy saving", "Legal small print", "ACME", "Order AB-1234 today"}
	defaults := DefaultSVGOptions()
	for name, o := range map[string]ParseOptions{
		"none":     {},
		"defaults": {SVG: &defaults},
	} {
		if got := svgTextsWith(t, o); !slices.Equal(got, want) {
			t.Errorf("%s: texts = %q, want %q", name, got, want)
		}
	}
}

// Skip elements, do-not-translate markers and the title-and-description
// switch decide what is read; the fixed skips (style, metadata, Illustrator
// data) stay whatever the options say.
func TestSVGOptions_DecideWhatIsRead(t *testing.T) {
	o := &SVGOptions{
		SkipElements: []string{"g"},
		NoTranslate:  []XMLAttrValue{{Name: "class", Value: "brand"}},
		TitleAndDesc: false,
	}
	got := svgTextsWith(t, ParseOptions{SVG: o})
	want := []string{"Keep me", "Energy saving", "Order AB-1234 today"}
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Fatalf("texts = %q, want %q", got, want)
	}

	// A file read with options writes back only what it read: the skipped
	// text stays as it is in the source.
	p, err := GetParserWith("svg", ParseOptions{SVG: o})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte(svgOptionsSource))
	if err != nil {
		t.Fatal(err)
	}
	tr := map[string]string{}
	for _, s := range segs {
		tr[s.Key] = strings.ToUpper(s.Text)
	}
	out, err := p.Reconstruct([]byte(svgOptionsSource), tr)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range []string{"<title>Window brochure</title>", "Legal small print", ">ACME<", "ENERGY SAVING", "KEEP ME"} {
		if !strings.Contains(string(out), s) {
			t.Errorf("export lacks %q:\n%s", s, out)
		}
	}
}

// A drawing whose every text the options leave out says so, not that its
// text was turned into outlines; one with no text at all still does.
func TestSVGOptions_EverythingSkipped(t *testing.T) {
	p, err := GetParserWith("svg", ParseOptions{SVG: &SVGOptions{SkipElements: []string{"g"}}})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><g><text>Hi</text></g></svg>`)); !errors.Is(err, ErrSVGAllSkipped) {
		t.Fatalf("err = %v, want ErrSVGAllSkipped", err)
	}
	if _, err := p.Parse([]byte(`<svg xmlns="http://www.w3.org/2000/svg"><path d="M0 0"/></svg>`)); !errors.Is(err, ErrSVGEmpty) {
		t.Fatalf("err = %v, want ErrSVGEmpty", err)
	}
	if msg, ok := ImportMessage(ErrSVGAllSkipped); !ok || !strings.Contains(msg, "file configuration") {
		t.Errorf("message = %q, %v", msg, ok)
	}
}

// Tag patterns turn the code they match into protected tags inside the
// drawing's text, next to its own line tags, and the export writes the code
// back.
func TestSVGOptions_TagPatterns(t *testing.T) {
	o := ParseOptions{TagPatterns: []TagPattern{{Name: "Code", Pattern: `[A-Z]{2}-[0-9]{4}`}}}
	p, err := GetParserWith("svg", o)
	if err != nil {
		t.Fatal(err)
	}
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text><tspan x="0" y="0">Order AB-1234</tspan><tspan x="0" y="20">today</tspan></text></svg>`)
	segs, err := p.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(segs) != 1 || segs[0].Text != "Order  today" || !strings.Contains(segs[0].RichText, `ctype="x-pattern"`) ||
		!strings.Contains(segs[0].RichText, `ctype="x-xml-tspan"`) {
		t.Fatalf("segments = %+v, want one with a pattern tag and its line tags", segs)
	}
	rich := strings.Replace(segs[0].RichText, "Order", "Bestellen", 1)
	rich = strings.Replace(rich, "today", "heute", 1)
	out, err := p.Reconstruct(src, map[string]string{segs[0].Key: rich})
	if err != nil {
		t.Fatal(err)
	}
	want := `<tspan x="0" y="0">Bestellen AB-1234</tspan><tspan x="0" y="20">heute</tspan>`
	if !strings.Contains(string(out), want) {
		t.Fatalf("export = %s, want %s", out, want)
	}
	if !TagPatternFormat("svg") {
		t.Error("svg is not a tag pattern format")
	}
}

// A stored file is read again with the SVG options of its filter snapshot.
func TestFileOptionsReadsSVGOptions(t *testing.T) {
	snap := []byte(`{"format":"svg","options":{"svg":{"skip_elements":["g"],"no_translate":[],"title_and_desc":false}}}`)
	o, err := FileOptions(StoredFile{InlineHTML: true, FilterProfile: snap})
	if err != nil {
		t.Fatal(err)
	}
	if o.SVG == nil || !slices.Equal(o.SVG.SkipElements, []string{"g"}) || o.SVG.TitleAndDesc {
		t.Fatalf("svg options = %+v", o.SVG)
	}
}

// An SVG read with tag patterns still builds a whole-file tree, so it waits
// for room in the parse budget like any SVG.
func TestSVGOptions_TagPatternsKeepTheParseBudget(t *testing.T) {
	p, err := GetParserWith("svg", ParseOptions{TagPatterns: []TagPattern{{Pattern: `[A-Z]{2}`}}})
	if err != nil {
		t.Fatal(err)
	}
	if !buildsTree(p) {
		t.Errorf("%T skips the parse budget", p)
	}
}
