package parser

import (
	"errors"
	"strings"
	"testing"
)

const (
	svgIllustratorPath = "testdata/svg/illustrator.svg"
	svgInkscapePath    = "testdata/svg/inkscape.svg"
	svgOutlinesPath    = "testdata/svg/outlines.svg"
)

func parseSVG(t *testing.T, path string) []Segment {
	t.Helper()
	segs, err := SVG{}.Parse(readFixture(t, path))
	if err != nil {
		t.Fatalf("Parse(%s): %v", path, err)
	}
	return segs
}

func svgKeysAndTexts(segs []Segment) (keys, texts []string) {
	for _, s := range segs {
		keys = append(keys, s.Key)
		texts = append(texts, s.Text)
	}
	return keys, texts
}

func TestSVG_IllustratorSegments(t *testing.T) {
	segs := parseSVG(t, svgIllustratorPath)
	keys, texts := svgKeysAndTexts(segs)

	wantTexts := []string{
		"Window sticker",
		"Energy saving window",
		"The frame keeps the warmth inside the house.",
		"Safe & sound",
	}
	if strings.Join(texts, "|") != strings.Join(wantTexts, "|") {
		t.Fatalf("texts = %q, want %q", texts, wantTexts)
	}
	wantKeys := []string{
		"/svg/switch/g/title",
		"/svg/switch/g/text[1]",
		"/svg/switch/g/text[2]",
		"/svg/switch/g/text[3]",
	}
	if strings.Join(keys, "|") != strings.Join(wantKeys, "|") {
		t.Fatalf("keys = %q, want %q", keys, wantKeys)
	}
	// The group's title names where the text sits.
	if segs[1].Context != "Window sticker" {
		t.Errorf("context = %q, want the group title", segs[1].Context)
	}
	// One <tspan> per line: tags inside one segment, not one segment a line.
	if !strings.Contains(segs[2].RichText, `<g id="1" ctype="x-xml-tspan"`) ||
		!strings.Contains(segs[2].RichText, `<g id="2" ctype="x-xml-tspan"`) {
		t.Errorf("rich = %q, want a tag per line", segs[2].RichText)
	}
}

// Illustrator writes a hard return as a new <tspan> with its own y and often
// no space at the end of the line before; the words must not run together.
// Kerned letters are <tspan>s on the same y and stay one word.
func TestSVG_LinesWithoutTrailingSpaceStaySeparateWords(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg">` +
		`<text transform="matrix(1 0 0 1 20 40)"><tspan x="0" y="0">ENERGY SAVING</tspan><tspan x="0" y="24">WINDOW</tspan></text>` +
		`<text x="10" y="80"><tspan x="10" y="80">First line</tspan><tspan x="10" y="100">second line</tspan></text>` +
		`<text>S<tspan x="8.6" y="0">a</tspan>fe</text>` +
		`<text y="24">Ke<tspan x="9" y="24.0">rn</tspan></text>` +
		// Japanese has no spaces between words: a line break adds none.
		`<text><tspan x="0" y="0">省エネ</tspan><tspan x="0" y="16.8">窓</tspan></text>` +
		// Nor next to Japanese punctuation, or a line whose text sits in a
		// nested tag or is written as a character reference.
		`<text><tspan x="0" y="0">省エネ。</tspan><tspan x="0" y="16.8">「窓」</tspan></text>` +
		`<text><tspan x="0" y="0">ABC</tspan><tspan x="0" y="16.8"><tspan>窓</tspan></tspan></text>` +
		`<text><tspan x="0" y="0">ABC</tspan><tspan x="0" y="16.8">&#x7A93;</tspan></text>` +
		`</svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	_, texts := svgKeysAndTexts(segs)
	// "24" and "24.0" are the same line.
	want := []string{"ENERGY SAVING WINDOW", "First line second line", "Safe", "Kern", "省エネ窓", "省エネ。「窓」", "ABC窓", "ABC窓"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("texts = %q, want %q", texts, want)
	}
	// The tagged text reads the same, so the editor can split the segment.
	for _, seg := range segs {
		if seg.RichText == "" {
			t.Fatalf("%q has no tagged text", seg.Text)
		}
		if got := RichPlainText(seg.RichText); got != seg.Text {
			t.Errorf("rich %q reads %q, text is %q", seg.RichText, got, seg.Text)
		}
	}
	pieces, err := SplitSourceAt(segs[0].Text, segs[0].RichText, len("ENERGY SAVING "))
	if err != nil {
		t.Fatalf("a two-line segment cannot be split between its lines: %v", err)
	}
	if pieces[0].Text != "ENERGY SAVING" || pieces[1].Text != "WINDOW" || pieces[1].Gap != " " {
		t.Errorf("pieces = %q | %q, gap %q", pieces[0].Text, pieces[1].Text, pieces[1].Gap)
	}
	for i, line := range []string{"ENERGY SAVING", "WINDOW"} {
		if want := `<g id="1" ctype="x-xml-tspan"`; !strings.HasPrefix(pieces[i].Rich, want) || !strings.HasSuffix(pieces[i].Rich, ">"+line+"</g>") {
			t.Errorf("piece %d rich = %q, want %s line in its own tag", i, pieces[i].Rich, line)
		}
	}
	// The space is the parser's, not the file's: a translation that keeps it
	// between the line tags writes none, so centered or right-aligned lines
	// do not shift; each line keeps its place.
	spaced := strings.Replace(segs[0].RichText, "ENERGY SAVING", "ENERGIESPAR", 1)
	spaced = strings.Replace(spaced, "WINDOW", "FENSTER", 1)
	out, err := SVG{}.Reconstruct(src, map[string]string{segs[0].Key: spaced})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `<text transform="matrix(1 0 0 1 20 40)"><tspan x="0" y="0">ENERGIESPAR</tspan><tspan x="0" y="24">FENSTER</tspan></text>`) {
		t.Errorf("lines not written back:\n%s", out)
	}
}

// A raised or lowered character moves only up or down, not back to the start
// of a line: no word break. A line that starts with a space gets no second one.
func TestSVG_SuperscriptsAndLeadingSpacesAddNoBreak(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg">` +
		`<text>ACME<tspan x="51.2" y="-5">®</tspan><tspan x="58" y="0"> GmbH</tspan></text>` +
		`<text>CO<tspan x="20" y="3">2</tspan></text>` +
		`<text><tspan x="0" y="0">Line one</tspan><tspan x="0" y="20"> line two</tspan></text>` +
		`</svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	_, texts := svgKeysAndTexts(segs)
	want := []string{"ACME® GmbH", "CO2", "Line one line two"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("texts = %q, want %q", texts, want)
	}
}

// Illustrator places each line of centered or right-aligned text at its own
// x, so a shorter line starts further right; a step down of more than half
// the font size is still a new line, while a subscript moves less.
func TestSVG_CenteredLinesAndSubscriptsWithAFontSize(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><style type="text/css">.st0{font-family:'Helvetica';font-size:14px;}</style>` +
		`<text class="st0"><tspan x="-40" y="0" class="st0">ENERGY SAVING</tspan><tspan x="-22" y="16.8" class="st0">WINDOW</tspan></text>` +
		`<text class="st0">CO<tspan x="20" y="3" style="font-size:9px">2</tspan></text>` +
		`<text style="font-size:14px">CO<tspan x="20" y="3">2</tspan> emissions</text>` +
		// Illustrator's default subscript: 58.33% of the size, 33.3% down.
		`<text style="font-size:14px">H<tspan x="10" y="4.662" style="font-size:8.1663px">2</tspan><tspan x="15" y="0">O</tspan></text>` +
		// em and % sizes are not read: the x rule decides.
		`<text style="font-size:1.2em">CO<tspan x="20" y="3">2</tspan></text>` +
		`<text style="font-size:120%"><tspan x="0" y="0">ONE</tspan><tspan x="0" y="30">TWO</tspan></text>` +
		`<text style="font-size:10.5pt"><tspan x="-40" y="0">ENERGY</tspan><tspan x="-20" y="16.8">WINDOW</tspan></text>` +
		`</svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	_, texts := svgKeysAndTexts(segs)
	want := []string{"ENERGY SAVING WINDOW", "CO2", "CO2 emissions", "H2O", "CO2", "ONE TWO", "ENERGY WINDOW"}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("texts = %q, want %q", texts, want)
	}
}

// Older Illustrator exports wrap the style sheet in CDATA; a comment may come
// first. The first rule's font size is still read.
func TestSVG_FontSizeFromAWrappedStyleSheet(t *testing.T) {
	src := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"><style type=\"text/css\"><![CDATA[\n\t/* Illustrator */ .st0{font-size:14px;}\n]]></style>" +
		`<text class="st0"><tspan x="-40" y="0">ENERGY SAVING</tspan><tspan x="-22" y="16.8">WINDOW</tspan></text></svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if segs[0].Text != "ENERGY SAVING WINDOW" {
		t.Errorf("text = %q", segs[0].Text)
	}
}

// Centered text gets no space written between its lines, which would move the
// first line left.
func TestSVG_AnchoredTextGetsNoSpaceBetweenLines(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text text-anchor="middle" x="100" y="20">` +
		`<tspan x="100" y="20">Energy saving</tspan><tspan x="100" y="40">window</tspan></text></svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if segs[0].Text != "Energy saving window" {
		t.Fatalf("text = %q", segs[0].Text)
	}
	translated := strings.Replace(strings.Replace(segs[0].RichText, "Energy saving", "Energiesparendes", 1), "window", "Fenster", 1)
	out, err := SVG{}.Reconstruct(src, map[string]string{segs[0].Key: translated})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `<tspan x="100" y="20">Energiesparendes</tspan><tspan x="100" y="40">Fenster</tspan>`) {
		t.Errorf("export:\n%s", out)
	}
}

// Whitespace the file itself has between two lines stays in the export.
func TestSVG_SourceWhitespaceBetweenLinesIsKept(t *testing.T) {
	src := []byte("<svg xmlns=\"http://www.w3.org/2000/svg\"><text text-anchor=\"middle\">" +
		"<tspan x=\"100\" y=\"20\">Energy saving</tspan>\n<tspan x=\"100\" y=\"40\">window</tspan></text></svg>")
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	translated := strings.Replace(strings.Replace(segs[0].RichText, "Energy saving", "Energiesparendes", 1), "window", "Fenster", 1)
	out, err := SVG{}.Reconstruct(src, map[string]string{segs[0].Key: translated})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), "Energiesparendes</tspan>\n<tspan x=\"100\" y=\"40\">Fenster") {
		t.Errorf("export:\n%s", out)
	}
}

// An empty line (a blank line in Inkscape) gets no space written before it.
func TestSVG_AnchoredTextWithAnEmptyLine(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text text-anchor="middle">` +
		`<tspan x="100" y="20">Energy saving</tspan><tspan x="100" y="40"/><tspan x="100" y="60">window</tspan></text></svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	if segs[0].Text != "Energy saving window" {
		t.Fatalf("text = %q", segs[0].Text)
	}
	translated := strings.Replace(strings.Replace(segs[0].RichText, "Energy saving", "Energiesparendes", 1), "window", "Fenster", 1)
	out, err := SVG{}.Reconstruct(src, map[string]string{segs[0].Key: translated})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(out), `Energiesparendes</tspan><tspan x="100" y="40"/><tspan x="100" y="60">Fenster`) {
		t.Errorf("export:\n%s", out)
	}
}

// A run of sentences reads the same word breaks as its sentences do.
func TestSVG_JoinedSentencesKeepLineBreaks(t *testing.T) {
	src := []byte(`<svg xmlns="http://www.w3.org/2000/svg"><text>Intro. <tspan x="0" y="24">Line A.</tspan> Rest<tspan x="0" y="48">B</tspan></text></svg>`)
	segs, err := SVG{}.Parse(src)
	if err != nil {
		t.Fatal(err)
	}
	_, texts := svgKeysAndTexts(segs)
	if strings.Join(texts, "|") != "Intro.|Line A. Rest B" {
		t.Fatalf("texts = %q", texts)
	}
	blocks, err := SVG{}.SentenceBlocks(src)
	if err != nil || len(blocks) != 1 {
		t.Fatalf("blocks = %v, %v", blocks, err)
	}
	run, err := blocks[0].run(0, 1)
	if err != nil {
		t.Fatal(err)
	}
	if run.Text != "Intro. Line A. Rest B" {
		t.Errorf("joined text = %q", run.Text)
	}
}

func TestSVG_NeverReadsStyleMetadataOrIllustratorData(t *testing.T) {
	for _, s := range parseSVG(t, svgIllustratorPath) {
		for _, banned := range []string{"font-family", "Metadata title", "eJzs", "slices"} {
			if strings.Contains(s.Text, banned) {
				t.Errorf("segment %q holds %q", s.Text, banned)
			}
		}
	}
}

func TestSVG_InkscapeSegments(t *testing.T) {
	_, texts := svgKeysAndTexts(parseSVG(t, svgInkscapePath))
	want := []string{
		"Price tag",
		"A tag with a price and a link.",
		"Only today.",
		"Buy two and save.",
		"Along the curve",
	}
	if strings.Join(texts, "|") != strings.Join(want, "|") {
		t.Fatalf("texts = %q, want %q (no script, no translate=no)", texts, want)
	}
}

func TestSVG_ReconstructWithoutTranslationsDropsOnlyIllustratorData(t *testing.T) {
	src := readFixture(t, svgIllustratorPath)
	out, err := SVG{}.Reconstruct(src, nil)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, gone := range []string{"<i:pgf", "eJzs", "i:pgfRef", "<foreignObject"} {
		if strings.Contains(got, gone) {
			t.Errorf("translated file still holds %q", gone)
		}
	}
	// Everything else is the source, byte for byte.
	want := string(src)
	want = cutBetween(t, want, "<foreignObject", "</foreignObject>")
	want = cutBetween(t, want, "<i:pgf ", "</i:pgf>")
	if got != want {
		t.Errorf("output differs from the source outside the removed data:\n%s", got)
	}
}

// cutBetween removes s[from:end of to], the first occurrence.
func cutBetween(t *testing.T, s, from, to string) string {
	t.Helper()
	i := strings.Index(s, from)
	j := strings.Index(s, to)
	if i < 0 || j < i {
		t.Fatalf("%q … %q not found", from, to)
	}
	return s[:i] + s[j+len(to):]
}

func TestSVG_RoundTripKeepsLinePositions(t *testing.T) {
	src := readFixture(t, svgIllustratorPath)
	segs := parseSVG(t, svgIllustratorPath)
	translations := map[string]string{
		segs[1].Key: "Energiesparfenster",
		// Lines swapped by the translator: each tag keeps its own x and y.
		segs[2].Key: `<g id="2" ctype="x-xml-tspan">Der Rahmen hält </g><g id="1" ctype="x-xml-tspan">die Wärme im Haus.</g>`,
		segs[3].Key: "Sicher & fest",
	}
	out, err := SVG{}.Reconstruct(src, translations)
	if err != nil {
		t.Fatal(err)
	}
	got := string(out)
	for _, want := range []string{
		`class="st0 st1">Energiesparfenster</text>`,
		`<tspan x="0" y="16.8" class="st0 st1">Der Rahmen hält </tspan><tspan x="0" y="0" class="st0 st1">die Wärme im Haus.</tspan>`,
		`>Sicher &amp; fest</text>`,
		`<!ENTITY ns_ai "http://ns.adobe.com/AdobeIllustrator/10.0/">`,
		`.st1{font-size:14px;}`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("output lacks %q", want)
		}
	}
	again, err := SVG{}.Parse(out)
	if err != nil {
		t.Fatalf("translated file does not parse: %v", err)
	}
	if again[1].Text != "Energiesparfenster" {
		t.Errorf("re-parsed text = %q", again[1].Text)
	}
}

func TestSVG_NoTextIsEmpty(t *testing.T) {
	_, err := SVG{}.Parse(readFixture(t, svgOutlinesPath))
	if !errors.Is(err, ErrSVGEmpty) {
		t.Fatalf("err = %v, want ErrSVGEmpty", err)
	}
	if msg, ok := ImportMessage(err); !ok || !strings.Contains(msg, "outlines") {
		t.Errorf("message = %q, %v", msg, ok)
	}
}

func TestSVG_MalformedFile(t *testing.T) {
	_, err := SVG{}.Parse([]byte(`<svg><text>open`))
	if !errors.Is(err, ErrSVGMalformed) {
		t.Fatalf("err = %v, want ErrSVGMalformed", err)
	}
	if _, ok := ImportMessage(err); !ok {
		t.Error("no message for a broken file")
	}
}

func TestSVG_DeclaredEntities(t *testing.T) {
	doc := func(subset, body string) []byte {
		return []byte(`<?xml version="1.0"?><!DOCTYPE svg [` + subset + `]><svg xmlns="http://www.w3.org/2000/svg">` + body + `</svg>`)
	}
	t.Run("used in an attribute", func(t *testing.T) {
		segs, err := SVG{}.Parse(doc(`<!ENTITY ns "http://example.com/ns">`, `<text class="&ns;">Hello</text>`))
		if err != nil || len(segs) != 1 || segs[0].Text != "Hello" {
			t.Fatalf("segs = %v, err = %v", segs, err)
		}
	})
	t.Run("an external entity is never loaded", func(t *testing.T) {
		_, err := SVG{}.Parse(doc(`<!ENTITY ext SYSTEM "file:///etc/passwd">`, `<text>&ext;</text>`))
		if !errors.Is(err, ErrSVGMalformed) {
			t.Fatalf("err = %v, want ErrSVGMalformed", err)
		}
	})
	t.Run("a value with markup is not declared", func(t *testing.T) {
		_, err := SVG{}.Parse(doc(`<!ENTITY m "<b>x</b>">`, `<text>&m;</text>`))
		if !errors.Is(err, ErrSVGMalformed) {
			t.Fatalf("err = %v, want ErrSVGMalformed", err)
		}
	})
	t.Run("too much expansion is refused", func(t *testing.T) {
		big := strings.Repeat("a", 512)
		uses := strings.Repeat(`<text class="&e;">x</text>`, 3000)
		_, err := SVG{}.Parse(doc(`<!ENTITY e "`+big+`">`, uses))
		if !errors.Is(err, errXMLEntities) {
			t.Fatalf("err = %v, want errXMLEntities", err)
		}
		if _, ok := ImportMessage(err); !ok {
			t.Error("no message for too many entity uses")
		}
	})
	t.Run("generic XML still refuses declared entities", func(t *testing.T) {
		_, err := XML{}.Parse(doc(`<!ENTITY ns "x">`, `<text class="&ns;">Hello</text>`))
		if err == nil {
			t.Fatal("generic XML parsed a declared entity")
		}
	})
}

func TestSVG_Format(t *testing.T) {
	if got := FormatFromFilename("Window-Sticker.SVG"); got != "svg" {
		t.Errorf("FormatFromFilename(.svg) = %q, want svg", got)
	}
	p, err := GetParserWith("svg", ParseOptions{Segmenter: segmenterOr(nil)})
	if err != nil {
		t.Fatal(err)
	}
	if v, ok := p.(SVG); !ok || v.Segmenter == nil {
		t.Errorf("GetParserWith(svg) = %#v, want SVG with the file's segmenter", p)
	}
	if !CanExportOriginal("svg") {
		t.Error("an SVG file cannot be exported")
	}
	if !buildsTree(SVG{}) {
		t.Error("SVG reads a whole-file tree and must count against the parse budget")
	}
}

func TestSVG_IllustratorFormatsAreRefusedWithAdvice(t *testing.T) {
	for _, name := range []string{"logo.ai", "logo.AIT", "logo.eps"} {
		if f := FormatFromFilename(name); f != "" {
			t.Errorf("FormatFromFilename(%s) = %q, want unsupported", name, f)
		}
		msg, ok := UnsupportedFormatMessage(name)
		if !ok || !strings.Contains(msg, "SVG") {
			t.Errorf("%s: message = %q, %v", name, msg, ok)
		}
	}
	msg, ok := UnsupportedFormatMessage("logo.svgz")
	if !ok || !strings.Contains(msg, "SVG Compressed") {
		t.Errorf(".svgz: message = %q, %v", msg, ok)
	}
}

func TestSVG_SentenceBlocksMatchParse(t *testing.T) {
	src := readFixture(t, svgInkscapePath)
	blocks, err := SVG{}.SentenceBlocks(src)
	if err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 1 || strings.Join(blocks[0].Keys, "|") != "/svg/text[2]#1|/svg/text[2]#2" {
		t.Fatalf("blocks = %+v", blocks)
	}
}

func FuzzSVGParse(f *testing.F) {
	f.Add(readFixture(f, svgIllustratorPath))
	f.Add(readFixture(f, svgInkscapePath))
	f.Add([]byte(`<!DOCTYPE svg [<!ENTITY a "b">]><svg><text>&a;</text></svg>`))
	f.Fuzz(func(t *testing.T, content []byte) {
		segs, err := SVG{}.Parse(content)
		if err != nil {
			return
		}
		translations := map[string]string{}
		for _, s := range segs {
			translations[s.Key] = s.Text + "x"
		}
		if _, err := (SVG{}).Reconstruct(content, translations); err != nil {
			t.Fatalf("a file that parses must export: %v", err)
		}
	})
}
