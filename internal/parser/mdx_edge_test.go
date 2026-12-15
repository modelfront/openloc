package parser

import (
	"strings"
	"testing"
)

func mdxTexts(t *testing.T, src string) []string {
	t.Helper()
	segs, err := MDX{}.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, s := range segs {
		out = append(out, s.Text)
	}
	return out
}

// mdxTranslate writes each translation by source text and checks the
// unchanged file writes back byte for byte.
func mdxTranslate(t *testing.T, src string, byText map[string]string) string {
	t.Helper()
	segs, err := MDX{}.Parse([]byte(src))
	if err != nil {
		t.Fatal(err)
	}
	same, tr := map[string]string{}, map[string]string{}
	for _, s := range segs {
		same[s.Key] = s.Text
		if v, ok := byText[s.Text]; ok {
			tr[s.Key] = v
		}
	}
	if out, _ := (MDX{}).Reconstruct([]byte(src), same); string(out) != src {
		t.Errorf("unchanged write-back differs:\n%s", out)
	}
	out, err := MDX{}.Reconstruct([]byte(src), tr)
	if err != nil {
		t.Fatal(err)
	}
	return string(out)
}

func TestMDXEdgeCases(t *testing.T) {
	for _, tc := range []struct {
		name, src string
		want      []string
	}{
		{"an export with a blank line inside stays code",
			"export const meta = {\n  a: 1,\n\n  title: 'Hidden'\n}\n\nReal text.\n",
			[]string{"Real text."}},
		{"a line that starts with an expression keeps its text",
			"{props.product} is the plan for you.\n\n{props.alone}\n",
			[]string{"{props.product} is the plan for you."}},
		{"an inline tag's attribute stays inside its text run",
			`<p>See <abbr title="Hyper Text">HTML</abbr> docs.</p>` + "\n",
			[]string{`See <abbr title="Hyper Text">HTML</abbr> docs.`}},
		{"an expression inside JSX text stays inside the sentence",
			"<p>Hello {name}, welcome.</p>\n<p>{count}</p>\n",
			[]string{"Hello {name}, welcome."}},
		{"a table cell reads an escaped pipe as a pipe",
			"| a \\| b | c |\n| --- | --- |\n",
			[]string{"a | b", "c"}},
		{"a table without outer pipes is still a table",
			"Name | Kind\n--- | ---\nQE | Product\n",
			[]string{"Name", "Kind", "QE", "Product"}},
		{"a front matter value with a YAML escape is left as it is",
			"---\ntitle: \"Line\\none\"\ndescription: \"Say \\\"hi\\\"\"\n---\n",
			[]string{`Say "hi"`}},
		{"an opening --- with no closing one is not front matter",
			"---\ntitle: Not front matter\nbody\n",
			[]string{"title: Not front matter\nbody"}},
		{"an apostrophe in JSX inside an expression does not hide the rest",
			"{open && <p>Don't stop</p>}\n\n# Heading\n",
			[]string{"Heading"}},
		{"an admonition keeps its marker and translates its title",
			":::note Good to know\nBody text.\n:::\n",
			[]string{"Good to know", "Body text."}},
		{"a code fence inside a quote is code",
			"> ```js\n> const a = 'b'\n> ```\n> After.\n",
			[]string{"After."}},
		{"a JSX tag over several quote lines is code",
			"> <Card\n>   title=\"X\"\n> />\n> Text.\n",
			[]string{"Text."}},
		{"a paragraph line that starts with an inline tag is paragraph text",
			"Intro text\n<strong>Note:</strong> run it.\n\n<kbd>Ctrl</kbd> + S saves.\n",
			[]string{"Intro text\n<strong>Note:</strong> run it.", "<kbd>Ctrl</kbd> + S saves."}},
		{"an export with unindented object lines after a blank line stays code",
			"export const meta = {\ntitle: 'Alpha one',\n\nauthor: 'Bob Smith'\n}\n\nHello world.\n",
			[]string{"Hello world."}},
		{"an export with unindented JSX after a blank line stays code",
			"export const Note = () => (\n<div>\n\n{children}\n</div>\n)\n\nHello world.\n",
			[]string{"Hello world."}},
		{"an export function with an unindented return after a blank line stays code",
			"export function Foo() {\nconst a = 1\n\nreturn <div>Some words</div>\n}\n\nHello world.\n",
			[]string{"Hello world."}},
		{"a line of inline tags alone is JSX",
			"<a href=\"/x\" aria-label=\"Visit\">\n  <img src=\"/l.png\" alt=\"Logo\" />\n</a>\n",
			[]string{"Visit", "Logo"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := mdxTexts(t, tc.src)
			if strings.Join(got, "\n---\n") != strings.Join(tc.want, "\n---\n") {
				t.Errorf("segments = %q, want %q", got, tc.want)
			}
			same := map[string]string{}
			segs, _ := MDX{}.Parse([]byte(tc.src))
			for _, s := range segs {
				same[s.Key] = s.Text
			}
			if out, _ := (MDX{}).Reconstruct([]byte(tc.src), same); string(out) != tc.src {
				t.Errorf("unchanged write-back differs:\n%s", out)
			}
		})
	}
}

// A translation is written so the page still compiles: a "<" that is not one
// of the source's tags, and braces that are not the source's own
// expressions, are escaped; a table cell escapes its pipes once.
func TestMDXReconstructEscapesTranslations(t *testing.T) {
	src := "Plans start at {props.price} today.\n\nUnder five minutes.\n\n| a \\| b | c |\n| --- | --- |\n"
	out := mdxTranslate(t, src, map[string]string{
		"Plans start at {props.price} today.": "Pläne ab {props.price} {heute}.",
		"Under five minutes.":                 "Weniger als < 5 Minuten, <b>schnell</b>.",
		"a | b":                               "x | y",
	})
	for _, want := range []string{
		`Pläne ab {props.price} \{heute\}.`,
		"Weniger als &lt; 5 Minuten, &lt;b>schnell&lt;/b>.",
		`| x \| y | c |`,
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// Escaping leaves the source's own expressions, nested braces included, the
// tags in the text and code spans as they are.
func TestMDXReconstructEscapeKeepsCode(t *testing.T) {
	src := "See <span style={{color: 'red'}}>red</span> at {format({a: 1})} with `a < b {x}` today.\n"
	out := mdxTranslate(t, src, map[string]string{
		"See <span style={{color: 'red'}}>red</span> at {format({a: 1})} with `a < b {x}` today.": "Sieh <span style={{color: 'red'}}>rot</span> bei {format({a: 1})} mit `a < b {x}` heute.",
	})
	if want := "Sieh <span style={{color: 'red'}}>rot</span> bei {format({a: 1})} mit `a < b {x}` heute.\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

// A translation cannot add code or break the build: a tag that is not one of
// the source's, an unclosed tag, a tag whose pair is not kept and an unclosed
// brace are written as text.
func TestMDXReconstructEscapesAddedCode(t *testing.T) {
	for _, tc := range []struct{ src, tr, want string }{
		{"Click here.\n", `Click <img src="x" onError={() => evil()}/> here.`, `Click &lt;img src="x" onError=\{() => evil()\}/> here.` + "\n"},
		{"If a is less than b.\n", "wenn a <b gilt, {x}", `wenn a &lt;b gilt, \{x\}` + "\n"},
		{"Hello {name} there.\n", "Hallo {name", `Hallo \{name` + "\n"},
		{"Run `a` now.\n", "Lauf ``a`b`` und `{x}` jetzt.", "Lauf ``a`b`` und `{x}` jetzt.\n"},
		{"Click <a href=\"/en\">here</a> now.\n", `Klick <a href="/de">hier</a> jetzt.`, `Klick &lt;a href="/de">hier&lt;/a> jetzt.` + "\n"},
		{"Use <b>bold</b> here.\n", "Nutze <b>fett hier.", "Nutze &lt;b>fett hier.\n"},
		{"Use <b>bold</b> here.\n", "Nutze <b>fett</b> hier.", "Nutze <b>fett</b> hier.\n"},
		{"Use <b>bold</b> here.\n", `Nutze \<b>fett</b> hier.`, `Nutze \<b>fett&lt;/b> hier.` + "\n"},
	} {
		segs, _ := MDX{}.Parse([]byte(tc.src))
		out, err := MDX{}.Reconstruct([]byte(tc.src), map[string]string{segs[0].Key: tc.tr})
		if err != nil {
			t.Fatal(err)
		}
		if string(out) != tc.want {
			t.Errorf("%q: output = %q, want %q", tc.tr, out, tc.want)
		}
	}
}

// A tag whose pair is in another segment of the source stays a tag.
func TestMDXReconstructKeepsTagPairedAcrossSegments(t *testing.T) {
	out := mdxTranslate(t, "<Card>Hello\nworld</Card>\n", map[string]string{"world</Card>": "Welt</Card> X"})
	if want := "<Card>Hello\nWelt</Card> X\n"; out != want {
		t.Errorf("output = %q, want %q", out, want)
	}
}

// A tag whose pair is in another segment stays code whatever the
// translation does with it: a pair the translation wraps around it, or a pair
// half the translation adds, is written as text instead.
func TestMDXEscapeKeepsCrossSegmentTags(t *testing.T) {
	for _, tc := range []struct{ tr, source, want string }{
		{"<b>Welt</Card> und x</b>", "world</Card> and <b>x</b>", "&lt;b>Welt</Card> und x&lt;/b>"},
		{"<b>Hallo <Card>x</b>", "<Card>Hello <b>x</b>", "&lt;b>Hallo <Card>x&lt;/b>"},
		{"<Card>Hallo</Card>", "<Card>Hello", "<Card>Hallo&lt;/Card>"},
		{"<Card>Welt</Card>", "world</Card>", "&lt;Card>Welt</Card>"},
		{"<b>y <Card>x</b>", "x</b> y <b>z <Card>", "<b>y <Card>x</b>"},
		{"<Card>Hallo <Card>x</Card></Card>", "<Card>Hello <Card>x</Card>", "<Card>Hallo &lt;Card>x&lt;/Card>&lt;/Card>"},
		{"<Card><Card>Welt</Card> x</Card>", "world</Card> and <Card>x</Card>", "&lt;Card>&lt;Card>Welt</Card> x&lt;/Card>"},
		{"Hallo <b>Welt</b> und <Card>", "Hello <b>world</b> and <Card>", "Hallo <b>Welt</b> und <Card>"},
	} {
		if got := mdxEscapeText(tc.tr, tc.source); got != tc.want {
			t.Errorf("%q: got %q, want %q", tc.tr, got, tc.want)
		}
	}
}

// An admonition title is replaced after its marker.
func TestMDXReconstructAdmonitionTitle(t *testing.T) {
	out := mdxTranslate(t, ":::tip Good to know\nBody.\n:::\n", map[string]string{"Good to know": "Gut zu wissen"})
	if !strings.HasPrefix(out, ":::tip Gut zu wissen\n") {
		t.Errorf("output = %q", out)
	}
}
