package parser

import (
	"context"
	"encoding/json"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

var liquidPatterns = []TagPattern{
	{Name: "Liquid tag", Pattern: `\{%[\s\S]*?%\}`},
	{Name: "Liquid output", Pattern: `\{\{[\s\S]*?\}\}`},
}

// tagPatternFormat is a one-string file of a format and how to read the
// exported string back.
type tagPatternFormat struct {
	format   string
	original func(t *testing.T, s string) []byte
	exported func(t *testing.T, out []byte) string
}

func patternTestFormats() []tagPatternFormat {
	return []tagPatternFormat{
		{"txt", func(_ *testing.T, s string) []byte { return []byte(s + "\n") }, func(_ *testing.T, out []byte) string {
			return strings.TrimSuffix(string(out), "\n")
		}},
		{"markdown", func(_ *testing.T, s string) []byte { return []byte(s + "\n") }, func(_ *testing.T, out []byte) string {
			return strings.TrimSuffix(string(out), "\n")
		}},
		{"json_i18n", func(t *testing.T, s string) []byte { return mustJSON(t, map[string]string{"k": s}) }, func(t *testing.T, out []byte) string {
			var got map[string]string
			if err := json.Unmarshal(out, &got); err != nil {
				t.Fatalf("decode export: %v\n%s", err, out)
			}
			return got["k"]
		}},
		{"po", func(_ *testing.T, s string) []byte {
			return []byte("msgid " + strconv.Quote(s) + "\nmsgstr \"\"\n")
		}, func(t *testing.T, out []byte) string {
			for _, line := range strings.Split(string(out), "\n") {
				if rest, ok := strings.CutPrefix(line, "msgstr "); ok {
					v, err := strconv.Unquote(rest)
					if err != nil {
						t.Fatalf("unquote msgstr %s: %v", rest, err)
					}
					return v
				}
			}
			t.Fatalf("no msgstr in export:\n%s", out)
			return ""
		}},
		{"xlsx", func(t *testing.T, s string) []byte { return buildXLSX(t, []string{"en", "fr"}, [][]string{{s, ""}}) }, func(t *testing.T, out []byte) string {
			return readCells(t, out, "B2")["B2"]
		}},
	}
}

func reconstructFor(t *testing.T, p Parser, original []byte, tr map[string]string) []byte {
	t.Helper()
	var out []byte
	var err error
	if lp, ok := p.(LangAwareReconstructor); ok {
		out, err = lp.ReconstructForLang(context.Background(), original, tr, ExportLangs{Target: "fr"})
	} else {
		out, err = p.Reconstruct(original, tr)
	}
	if err != nil {
		t.Fatalf("reconstruct: %v", err)
	}
	return out
}

var patternChipRE = regexp.MustCompile(`<x id="(\d+)" ctype="x-pattern"[^>]*/>`)

// Text a pattern matches becomes a chip that holds the code; the plain text
// leaves it out, and the export writes the source's code where the
// translation has the chip.
func TestTagPatternsChipAndRestoreEveryFormat(t *testing.T) {
	const source = "Hello {% if x %}world{% endif %}"
	for _, f := range patternTestFormats() {
		for _, inlineHTML := range []bool{false, true} {
			if f.format == "markdown" && inlineHTML {
				continue
			}
			name := f.format + map[bool]string{false: "/plain", true: "/html"}[inlineHTML]
			t.Run(name, func(t *testing.T) {
				p, err := GetParserWith(f.format, ParseOptions{InlineHTML: inlineHTML, TagPatterns: liquidPatterns})
				if err != nil {
					t.Fatalf("GetParserWith: %v", err)
				}
				original := f.original(t, source)
				segs, err := p.Parse(original)
				if err != nil || len(segs) != 1 {
					t.Fatalf("parse: %+v (%v)", segs, err)
				}
				seg := segs[0]
				chips := patternChipRE.FindAllStringSubmatch(seg.RichText, -1)
				if len(chips) != 2 {
					t.Fatalf("rich = %q, want two pattern chips", seg.RichText)
				}
				if !strings.Contains(seg.RichText, `original_markup="{% if x %}"`) {
					t.Errorf("rich = %q, want the code in original_markup", seg.RichText)
				}
				if seg.Text != "Hello world" {
					t.Errorf("text = %q, want the code left out", seg.Text)
				}
				// The translator keeps the chips, moved and with new words.
				tr := "Bonjour " + chips[0][0] + "monde" + chips[1][0]
				got := f.exported(t, reconstructFor(t, p, original, map[string]string{seg.Key: tr}))
				if got != "Bonjour {% if x %}monde{% endif %}" {
					t.Errorf("exported %q", got)
				}
			})
		}
	}
}

// A file read without patterns is read exactly as before.
func TestTagPatternsNoneLeavesTheParserAlone(t *testing.T) {
	for _, format := range []string{"txt", "markdown", "json_i18n", "po", "xlsx"} {
		a, errA := GetParserWith(format, ParseOptions{InlineHTML: true})
		b, errB := GetParserFor(format, true)
		if errA != nil || errB != nil || a != b {
			t.Errorf("%s: with no patterns = %#v, want %#v", format, a, b)
		}
	}
}

// The export takes each chip's code from the source by id: a translation
// cannot write other code by forging a chip's attribute, and a chip the
// source does not have is dropped.
func TestTagPatternsRestoreFromSourceOnly(t *testing.T) {
	p, err := GetParserWith("txt", ParseOptions{TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("Hi {{ name }}\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	id := patternChipRE.FindStringSubmatch(segs[0].RichText)[1]
	tr := `Salut <x id="` + id + `" ctype="x-pattern" original_markup="{{ evil }}"/><x id="99" ctype="x-pattern" original_markup="{{ more }}"/>`
	out := string(reconstructFor(t, p, original, map[string]string{segs[0].Key: tr}))
	if out != "Salut {{ name }}\n" {
		t.Errorf("exported %q, want the source's code once", out)
	}
}

// With HTML strings, pattern chips are numbered after the HTML chips and
// both come back.
func TestTagPatternsWithHTMLChips(t *testing.T) {
	p, err := GetParserWith("json_i18n", ParseOptions{InlineHTML: true, TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := mustJSON(t, map[string]string{"k": "<b>Hi</b> {{ name }}"})
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	rich := segs[0].RichText
	if !strings.Contains(rich, `<g id="1" ctype="bold">Hi</g>`) || !strings.Contains(rich, `<x id="2" ctype="x-pattern"`) {
		t.Fatalf("rich = %q, want the bold chip 1 and pattern chip 2", rich)
	}
	tr := strings.Replace(rich, ">Hi<", ">Salut<", 1)
	out := reconstructFor(t, p, original, map[string]string{segs[0].Key: tr})
	var got map[string]string
	if err := json.Unmarshal(out, &got); err != nil {
		t.Fatal(err)
	}
	if got["k"] != "<b>Salut</b> {{ name }}" {
		t.Errorf("exported %q", got["k"])
	}
}

// Rich text holds text as written, as every format's does: "&" and "<"
// stay as they are around the chip, the editor shows them so, and the export
// writes a translation's text exactly as typed, entity-like text included.
func TestTagPatternsRawText(t *testing.T) {
	p, err := GetParserWith("txt", ParseOptions{TagPatterns: []TagPattern{{Pattern: `<%=[^%]*%>`}}})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("a & <%= x %> b\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	rich := segs[0].RichText
	if !strings.HasPrefix(rich, "a & <x ") || !strings.Contains(rich, `original_markup="&lt;%= x %&gt;"`) {
		t.Fatalf("rich = %q, want the text as written and the code in the chip", rich)
	}
	if segs[0].Text != "a &  b" {
		t.Errorf("text = %q", segs[0].Text)
	}
	chip := patternChipRE.FindString(rich)
	out := string(reconstructFor(t, p, original, map[string]string{segs[0].Key: "R&amp;D & " + chip + " <y>"}))
	if out != "R&amp;D & <%= x %> <y>\n" {
		t.Errorf("exported %q, want the typed text as is", out)
	}
}

// Overlapping patterns: the longest match at a position wins, whatever the
// order of the patterns.
func TestTagPatternsLongestMatch(t *testing.T) {
	p, err := GetParserWith("txt", ParseOptions{TagPatterns: []TagPattern{{Pattern: `\{[^}]*\}`}, {Pattern: `\{\{[^}]*\}\}`}}})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte("Hi {{a}}\n"))
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	if chips := patternChipRE.FindAllString(segs[0].RichText, -1); len(chips) != 1 || !strings.Contains(chips[0], `original_markup="{{a}}"`) {
		t.Errorf("rich = %q, want one chip for {{a}}", segs[0].RichText)
	}
}

// A paragraph split into sentences: a chip between two sentences stays in the
// gap, and the export keeps it.
func TestTagPatternsAcrossSentences(t *testing.T) {
	p, err := GetParserWith("txt", ParseOptions{TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("First one. {% br %} Second {{ x }} one.\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) < 2 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	tr := map[string]string{}
	for _, s := range segs {
		r := s.RichText
		if r == "" {
			r = s.Text
		}
		tr[s.Key] = strings.ReplaceAll(strings.ReplaceAll(r, "First", "Premier"), "Second", "Deuxième")
	}
	out := string(reconstructFor(t, p, original, tr))
	if out != "Premier one. {% br %} Deuxième {{ x }} one.\n" {
		t.Errorf("exported %q", out)
	}
}

// A PO entry's existing msgstr gets chips for its code too, so the
// translator sees the same tags on both sides.
func TestTagPatternsPOTarget(t *testing.T) {
	p, err := GetParserWith("po", ParseOptions{TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse([]byte("msgid \"Hi {{ n }}\"\nmsgstr \"Salut {{ n }}\"\n"))
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	if segs[0].Target != "Salut " || !patternChipRE.MatchString(segs[0].TargetRichText) {
		t.Errorf("target = %q / %q, want a chip", segs[0].Target, segs[0].TargetRichText)
	}
}

func TestCompileTagPatterns(t *testing.T) {
	if _, err := CompileTagPatterns([]TagPattern{{Pattern: `(`}}); err == nil {
		t.Error("a bad regex compiled")
	}
	if _, err := CompileTagPatterns([]TagPattern{{Pattern: `x*`}}); err == nil {
		t.Error("a pattern that matches empty text compiled")
	}
	tp, err := CompileTagPatterns(nil)
	if err != nil || tp != nil {
		t.Errorf("no patterns = %v, %v; want nil", tp, err)
	}
}

func TestHasPatternChips(t *testing.T) {
	if !HasPatternChips(`a <x id="1" ctype="x-pattern" original_markup="{{a}}"/>`) {
		t.Error("missed a pattern chip")
	}
	if HasPatternChips(`a <x id="1" ctype="lb"/>`) || HasPatternChips("x-pattern") {
		t.Error("found a pattern chip in text without one")
	}
}

// A plain-text paragraph with "&" and code splits into sentences like any
// other, and an untranslated sentence is written back as it was.
func TestTagPatternsRawSentences(t *testing.T) {
	p, err := GetParserWith("txt", ParseOptions{TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("Tom & Jerry run. They <3 {{ cheese }} a lot.\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 2 {
		t.Fatalf("parse: %+v (%v), want two sentences", segs, err)
	}
	if segs[0].Text != "Tom & Jerry run." || segs[0].RichText != "" {
		t.Errorf("sentence 1 = %q / %q, want plain text and no rich text", segs[0].Text, segs[0].RichText)
	}
	if !strings.HasPrefix(segs[1].RichText, "They <3 <x ") {
		t.Errorf("sentence 2 rich = %q", segs[1].RichText)
	}
	chip := patternChipRE.FindString(segs[1].RichText)
	out := string(reconstructFor(t, p, original, map[string]string{segs[1].Key: "Ils <3 " + chip + " beaucoup."}))
	if out != "Tom & Jerry run. Ils <3 {{ cheese }} beaucoup.\n" {
		t.Errorf("exported %q", out)
	}
}

// A PO msgstr with its placeholders in another order than the msgid: each
// target chip takes the id of the source chip with the same code, so the
// export writes every placeholder where the translation has it.
func TestTagPatternsPOTargetReordered(t *testing.T) {
	printf := []TagPattern{{Pattern: `%(?:\d+\$)?[sd]`}}
	for _, inlineHTML := range []bool{false, true} {
		p, err := GetParserWith("po", ParseOptions{InlineHTML: inlineHTML, TagPatterns: printf})
		if err != nil {
			t.Fatal(err)
		}
		original := []byte("msgid \"Hi %1$s, you have %2$d\"\nmsgstr \"%2$d pour %1$s\"\n")
		segs, err := p.Parse(original)
		if err != nil || len(segs) != 1 {
			t.Fatalf("parse: %+v (%v)", segs, err)
		}
		out := reconstructFor(t, p, original, map[string]string{segs[0].Key: segs[0].TargetRichText})
		if !strings.Contains(string(out), `msgstr "%2$d pour %1$s"`) {
			t.Errorf("inlineHTML=%v: export of the imported target =\n%s\nwant the placeholders where the msgstr has them", inlineHTML, out)
		}
	}
}

// A code in the target the source does not have keeps a chip of its own,
// numbered after the source's, and the export drops it (only the source's
// code is ever written).
func TestTagPatternsTargetCodeNotInSource(t *testing.T) {
	p, err := GetParserWith("po", ParseOptions{TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("msgid \"Hi {{ a }}\"\nmsgstr \"Salut {{ b }} {{ a }}\"\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	ids := patternChipRE.FindAllStringSubmatch(segs[0].TargetRichText, -1)
	if len(ids) != 2 || ids[0][1] != "2" || ids[1][1] != "1" {
		t.Errorf("target rich = %q, want {{ b }} as chip 2 and {{ a }} as chip 1", segs[0].TargetRichText)
	}
	out := string(reconstructFor(t, p, original, map[string]string{segs[0].Key: segs[0].TargetRichText}))
	if !strings.Contains(out, `msgstr "Salut  {{ a }}"`) {
		t.Errorf("export =\n%s\nwant {{ a }} kept and {{ b }} dropped", out)
	}
}

// With HTML strings too, overlapping patterns leave out of the plain text
// exactly the code the chips hold, whatever the order of the patterns.
func TestTagPatternsOverlapPlainTextHTMLMode(t *testing.T) {
	p, err := GetParserWith("json_i18n", ParseOptions{InlineHTML: true, TagPatterns: []TagPattern{{Pattern: `\{[^{}\s]+\}`}, {Pattern: `\{\{[\s\S]*?\}\}`}}})
	if err != nil {
		t.Fatal(err)
	}
	segs, err := p.Parse(mustJSON(t, map[string]string{"k": "<b>Hi</b> {{name}}"}))
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	if segs[0].Text != "Hi " {
		t.Errorf("text = %q, want the whole {{name}} left out", segs[0].Text)
	}
	if chips := patternChipRE.FindAllString(segs[0].RichText, -1); len(chips) != 1 || !strings.Contains(chips[0], `original_markup="{{name}}"`) {
		t.Errorf("rich = %q, want one chip for {{name}}", segs[0].RichText)
	}
}

// With HTML strings, a msgstr may have a tag its msgid lacks. Its own chips
// and the pattern chips never share an id, and the export still writes the
// source's code.
func TestTagPatternsTargetHTMLChipIDsUnique(t *testing.T) {
	p, err := GetParserWith("po", ParseOptions{InlineHTML: true, TagPatterns: liquidPatterns})
	if err != nil {
		t.Fatal(err)
	}
	original := []byte("msgid \"Hi {{ a }}\"\nmsgstr \"<b>Salut</b> {{ a }}\"\n")
	segs, err := p.Parse(original)
	if err != nil || len(segs) != 1 {
		t.Fatalf("parse: %+v (%v)", segs, err)
	}
	seen := map[string]bool{}
	for _, tag := range richToken.FindAllString(segs[0].TargetRichText, -1) {
		if m := chipID.FindStringSubmatch(tag); m != nil {
			if seen[m[1]] {
				t.Fatalf("target rich = %q: id %s used twice", segs[0].TargetRichText, m[1])
			}
			seen[m[1]] = true
		}
	}
	out := string(reconstructFor(t, p, original, map[string]string{segs[0].Key: segs[0].TargetRichText}))
	// The <b> the msgid lacks is written as text, as any tag the source
	// lacks is; the code comes back where the msgstr has it.
	if !strings.Contains(out, `msgstr "&lt;b&gt;Salut&lt;/b&gt; {{ a }}"`) {
		t.Errorf("export =\n%s\nwant the msgstr's {{ a }} kept after the escaped <b>", out)
	}
}

// A plain-format export writes each pattern chip as its code, a self-closing
// line-break chip as "\n", and leaves every other chip out (lineBreakText).
func TestTagPatternsPlainRestoreLineBreaks(t *testing.T) {
	source := `Hi ` + patternChip(1, "{{ name }}") + `!`
	translation := `Salut ` + patternChip(1, "{{ name }}") + `<x id="2" ctype="lb"/>ça va<x id="3" ctype="lb"></x><g id="4">?</g>`
	got := patternTagger{plain: true}.restoreOne(translation, source)
	if want := "Salut {{ name }}\nça va?"; got != want {
		t.Errorf("restoreOne = %q, want %q", got, want)
	}
}
