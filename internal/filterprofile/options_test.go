package filterprofile

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"openloc/internal/httputil"
	"openloc/internal/parser"
)

func TestNormalized_XLSXTargetColumns(t *testing.T) {
	got := normalized(FormatXLSX, Options{XLSX: &XLSXRules{
		Columns:       []string{" b "},
		TargetColumns: []parser.XLSXTargetColumn{{Language: " FR ", Column: "c"}, {Language: "pt_BR", Column: "d"}, {}},
	}}).XLSX
	want := []parser.XLSXTargetColumn{{Language: "fr", Column: "C"}, {Language: "pt-br", Column: "D"}}
	if !reflect.DeepEqual(got.TargetColumns, want) || !reflect.DeepEqual(got.Columns, []string{"B"}) {
		t.Errorf("rules = %+v, want source [B] and targets %v", got, want)
	}
	if empty := normalized(FormatXLSX, Options{}).XLSX.TargetColumns; empty == nil || len(empty) != 0 {
		t.Errorf("no rules: target_columns = %#v, want an empty list", empty)
	}
	if got.Empty() {
		t.Error("rules with target columns read as empty")
	}
	if (XLSXRules{TargetColumns: want}).Empty() {
		t.Error("target columns alone read as empty: the upload would ask instead of refusing them")
	}
}

func TestValidate_XLSXTargetColumns(t *testing.T) {
	rules := func(columns []string, targets ...parser.XLSXTargetColumn) Options {
		return normalized(FormatXLSX, Options{XLSX: &XLSXRules{Columns: columns, TargetColumns: targets}})
	}
	fr := parser.XLSXTargetColumn{Language: "fr", Column: "C"}
	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{"source B, fr in C", rules([]string{"B"}, fr), ""},
		{"no source column", rules(nil, fr), "exactly one source column"},
		{"over the source", rules([]string{"c"}, fr), "Column C holds the source text"},
		{"same column twice", rules([]string{"B"}, fr, parser.XLSXTargetColumn{Language: "de", Column: "c"}), "Column C is the target of both fr and de"},
		{"language twice", rules([]string{"B"}, fr, parser.XLSXTargetColumn{Language: "FR", Column: "D"}), "fr has two target columns"},
		{"not a language", rules([]string{"B"}, parser.XLSXTargetColumn{Language: "qty", Column: "D"}), `"qty" is not a language code`},
		{"not a column", rules([]string{"B"}, parser.XLSXTargetColumn{Language: "de", Column: "D9"}), `"D9" is not a column`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.opts)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
}

func TestCheckSizes_XLSXTargetColumns(t *testing.T) {
	o := Options{XLSX: &XLSXRules{TargetColumns: make([]parser.XLSXTargetColumn, parser.MaxXLSXTargetColumns+1)}}
	if err := checkSizes(o); err == nil || !strings.Contains(err.Error(), "At most 100 languages") {
		t.Errorf("checkSizes = %v, want the cap", err)
	}
}

func TestXLSXRules_ContextColumn(t *testing.T) {
	rules := func(r XLSXRules) Options { return normalized(FormatXLSX, Options{XLSX: &r}) }
	if got := rules(XLSXRules{Columns: []string{"B"}, ContextColumn: " d "}).XLSX.ContextColumn; got != "D" {
		t.Errorf("context column %q, want D", got)
	}
	if (XLSXRules{ContextColumn: "D"}).Empty() {
		t.Error("a context column alone reads as empty: the upload would ask instead of using it")
	}
	fr := parser.XLSXTargetColumn{Language: "fr", Column: "C"}
	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{"context in D", rules(XLSXRules{Columns: []string{"B"}, ContextColumn: "D"}), ""},
		{"also translated", rules(XLSXRules{Columns: []string{"B", "D"}, ContextColumn: "d"}), "Column D is both translated and context"},
		{"also a target", rules(XLSXRules{Columns: []string{"B"}, TargetColumns: []parser.XLSXTargetColumn{fr}, ContextColumn: "C"}), "Column C is both a target and context"},
		{"not a column", rules(XLSXRules{ContextColumn: "D9"}), `"D9" is not a column`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.opts)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
}

func TestXLSXRules_LimitColumn(t *testing.T) {
	rules := func(r XLSXRules) Options { return normalized(FormatXLSX, Options{XLSX: &r}) }
	if got := rules(XLSXRules{Columns: []string{"B"}, LimitColumn: " e "}).XLSX.LimitColumn; got != "E" {
		t.Errorf("limit column %q, want E", got)
	}
	if (XLSXRules{LimitColumn: "E"}).Empty() {
		t.Error("a limit column alone reads as empty: the upload would ask instead of using it")
	}
	fr := parser.XLSXTargetColumn{Language: "fr", Column: "C"}
	for _, tc := range []struct {
		name string
		opts Options
		want string
	}{
		{"limit in E", rules(XLSXRules{Columns: []string{"B"}, ContextColumn: "D", LimitColumn: "E"}), ""},
		{"also translated", rules(XLSXRules{Columns: []string{"B", "E"}, LimitColumn: "e"}), "Column E is both translated and the character limit"},
		{"also a target", rules(XLSXRules{Columns: []string{"B"}, TargetColumns: []parser.XLSXTargetColumn{fr}, LimitColumn: "C"}), "Column C is both a target and the character limit"},
		{"also the context", rules(XLSXRules{Columns: []string{"B"}, ContextColumn: "D", LimitColumn: "d"}), "Column D is both context and the character limit"},
		{"not a column", rules(XLSXRules{LimitColumn: "E9"}), `"E9" is not a column`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(tc.opts)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
}

// The rules give every chosen sheet the same layout, the context and limit
// columns included.
func TestXLSXRules_Layout(t *testing.T) {
	in := parser.XLSXInspection{Sheets: []parser.XLSXSheetInfo{{Name: "Products"}, {Name: "Notes"}}}
	l := XLSXRules{Sheets: []string{"Products"}, HeaderRow: true, Columns: []string{"B"}, ContextColumn: "C", LimitColumn: "D"}.Layout(in)
	want := &parser.XLSXLayout{Sheets: []parser.XLSXSheetLayout{{Name: "Products", HeaderRow: true, Columns: []string{"B"}, ContextColumn: "C", LimitColumn: "D"}}}
	if !reflect.DeepEqual(l, want) {
		t.Errorf("layout %+v, want %+v", l, want)
	}
}

func TestNormalized_TagPatterns(t *testing.T) {
	in := []parser.TagPattern{{Name: " Liquid ", Pattern: `\{%.*?%\}`}, {Pattern: ""}, {Name: "again", Pattern: `\{%.*?%\}`}, {Pattern: ` \{\{.*?\}\} `}}
	got := normalized(FormatMarkdown, Options{TagPatterns: in}).TagPatterns
	want := []parser.TagPattern{{Name: "Liquid", Pattern: `\{%.*?%\}`}, {Pattern: ` \{\{.*?\}\} `}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("patterns = %#v, want %#v (empties and repeats dropped, spaces in a pattern kept)", got, want)
	}
	for _, format := range []string{FormatJSON, FormatPO, FormatTXT, FormatXLSX, FormatMarkdown} {
		if got := normalized(format, Options{}).TagPatterns; got == nil || len(got) != 0 {
			t.Errorf("%s: no patterns = %#v, want an empty list", format, got)
		}
	}
	for _, format := range []string{FormatHTML, FormatXML} {
		if got := normalized(format, Options{TagPatterns: in}).TagPatterns; got != nil {
			t.Errorf("%s: patterns kept on a format they do not apply to: %#v", format, got)
		}
	}
}

func TestValidate_TagPatterns(t *testing.T) {
	many := make([]parser.TagPattern, maxTagPatterns+1)
	for i := range many {
		many[i] = parser.TagPattern{Pattern: `x` + strings.Repeat("y", i)}
	}
	for _, tc := range []struct {
		name     string
		patterns []parser.TagPattern
		want     string
	}{
		{"fine", []parser.TagPattern{{Name: "Liquid", Pattern: `\{%.*?%\}`}}, ""},
		{"bad regex", []parser.TagPattern{{Pattern: `ok`}, {Pattern: `(`}}, "Tag pattern 2 is not a valid regular expression"},
		{"empty match", []parser.TagPattern{{Pattern: `a*`}}, "Tag pattern 1 matches empty text"},
		{"too long", []parser.TagPattern{{Pattern: strings.Repeat("a", maxTagPatternLen+1)}}, "Tag pattern 1 is too long"},
		{"long name", []parser.TagPattern{{Name: strings.Repeat("n", maxTagPatternName+1), Pattern: "a"}}, "name of tag pattern 1 is too long"},
		{"too many", many, "at most 20 tag patterns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			opts := normalized(FormatTXT, Options{TagPatterns: tc.patterns})
			err := validate(opts)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
	if err := checkSizes(Options{TagPatterns: many}); err == nil {
		t.Error("checkSizes let too many patterns through")
	}
}

func TestFormatOf_Markdown(t *testing.T) {
	if f, ok := FormatOf("markdown"); !ok || f != FormatMarkdown {
		t.Errorf("FormatOf(markdown) = %q, %v", f, ok)
	}
}

func TestFormatOf_SVG(t *testing.T) {
	if f, ok := FormatOf("svg"); !ok || f != FormatSVG {
		t.Errorf("FormatOf(svg) = %q, %v", f, ok)
	}
}

// A MadCap Flare profile stores XML options: Flare's defaults when left out,
// trimmed and de-duplicated like an XML profile's, and checked like them.
func TestNormalized_Flare(t *testing.T) {
	if f, ok := FormatOf("flare"); !ok || f != FormatFlare {
		t.Errorf("FormatOf(flare) = %q, %v", f, ok)
	}
	if got, want := normalized(FormatFlare, Options{}).XML, parser.DefaultFlareOptions(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("no options = %#v, want Flare's defaults %#v", got, want)
	}
	if got, want := normalized(FormatXML, Options{}).XML, parser.DefaultXMLOptions(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("an XML profile's defaults = %#v, want %#v", got, want)
	}
	in := &parser.XMLOptions{
		InlineElements: []string{" b ", "b", "variable"},
		SkipElements:   []string{"pre", "", "pre"},
		Attributes:     map[string][]string{" TocEntry ": {"Title", " Title "}, "img": {}},
	}
	got := normalized(FormatFlare, Options{XML: in, SVG: &parser.SVGOptions{}, TagPatterns: []parser.TagPattern{{Pattern: `x+`}}})
	want := parser.XMLOptions{
		InlineElements: []string{"b", "variable"},
		NoTranslate:    []parser.XMLAttrValue{},
		RefElements:    []string{},
		RefAttributes:  []string{},
		SkipElements:   []string{"pre"},
		Attributes:     map[string][]string{"TocEntry": {"Title"}},
	}
	if got.XML == nil || !reflect.DeepEqual(*got.XML, want) {
		t.Errorf("xml = %#v\nwant %#v", got.XML, want)
	}
	if got.SVG != nil || got.HTML != nil || got.InlineHTML != nil || len(got.TagPatterns) != 0 {
		t.Errorf("a Flare profile kept another format's options: %#v", got)
	}
	bad := normalized(FormatFlare, Options{XML: &parser.XMLOptions{Attributes: map[string][]string{"a": {"href"}}}})
	var ce *httputil.ClientError
	if err := validate(bad); !errors.As(err, &ce) || !strings.Contains(err.Error(), `"href" cannot be translated`) {
		t.Errorf("validate = %v, want the never-text attribute refused", err)
	}
}

// An SVG profile stores its own options, defaults filled in, lists trimmed
// and de-duplicated; another format never keeps them.
func TestNormalized_SVG(t *testing.T) {
	if got, want := normalized(FormatSVG, Options{}).SVG, parser.DefaultSVGOptions(); got == nil || !reflect.DeepEqual(*got, want) {
		t.Errorf("no options = %#v, want the defaults %#v", got, want)
	}
	in := &parser.SVGOptions{
		SkipElements: []string{" g ", "g", "", "clipPath"},
		NoTranslate:  []parser.XMLAttrValue{{Name: " class ", Value: "brand"}, {Name: "class", Value: "brand"}, {Name: "", Value: "x"}},
		TitleAndDesc: false,
	}
	got := normalized(FormatSVG, Options{SVG: in, TagPatterns: []parser.TagPattern{{Pattern: `[A-Z]{2}`}}})
	want := parser.SVGOptions{
		SkipElements: []string{"g", "clipPath"},
		NoTranslate:  []parser.XMLAttrValue{{Name: "class", Value: "brand"}},
		TitleAndDesc: false,
	}
	if got.SVG == nil || !reflect.DeepEqual(*got.SVG, want) {
		t.Errorf("svg = %#v, want %#v", got.SVG, want)
	}
	if len(got.TagPatterns) != 1 {
		t.Errorf("tag patterns = %#v, want the one pattern kept", got.TagPatterns)
	}
	if other := normalized(FormatXML, Options{SVG: in}); other.SVG != nil {
		t.Errorf("an XML profile kept SVG options: %#v", other.SVG)
	}
}

func TestValidate_SVG(t *testing.T) {
	many := make([]string, maxNames+1)
	for i := range many {
		many[i] = "e" + strings.Repeat("x", i%50)
	}
	for _, tc := range []struct {
		name string
		svg  parser.SVGOptions
		want string
	}{
		{"bad element", parser.SVGOptions{SkipElements: []string{"1g"}}, `"1g" is not an element name`},
		{"bad attribute", parser.SVGOptions{NoTranslate: []parser.XMLAttrValue{{Name: "a b", Value: "x"}}}, `"a b" is not an attribute name`},
		{"marker without value", parser.SVGOptions{NoTranslate: []parser.XMLAttrValue{{Name: "class"}}}, "needs a value"},
		// A line or link inside a text is a tag of its segment, never a
		// segment of its own, so it cannot be left out.
		{"line element", parser.SVGOptions{SkipElements: []string{"g", "tspan"}}, "tspan is a line or a link inside a text"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(Options{SVG: &tc.svg})
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a client error with %q", err, tc.want)
			}
		})
	}
	if err := validate(normalized(FormatSVG, Options{})); err != nil {
		t.Errorf("the defaults do not validate: %v", err)
	}
	if err := checkSizes(Options{SVG: &parser.SVGOptions{SkipElements: many}}); err == nil {
		t.Error("checkSizes let too many skip elements through")
	}
	if err := checkSizes(Options{SVG: &parser.SVGOptions{NoTranslate: make([]parser.XMLAttrValue, maxNames+1)}}); err == nil {
		t.Error("checkSizes let too many markers through")
	}
}

// An XML profile stores its translated attributes trimmed and merged, names
// kept in their case; a profile stored without any reads back as an empty
// map, never null.
func TestNormalized_XMLAttributes(t *testing.T) {
	for name, in := range map[string]Options{
		"no options":        {},
		"stored without it": {XML: &parser.XMLOptions{InlineElements: []string{"b"}}},
	} {
		got := normalized(FormatXML, in).XML
		if got == nil || got.Attributes == nil || len(got.Attributes) != 0 {
			t.Errorf("%s: attributes = %#v, want an empty map", name, got)
		}
	}

	x := parser.DefaultXMLOptions()
	x.Attributes = map[string][]string{
		" TocEntry ": {" Title ", "Title", ""},
		"img":        {"alt", "ALT"},
		"":           {"alt"},
		"empty":      {" "},
		"*":          {"title"},
	}
	got := normalized(FormatXML, Options{XML: &x}).XML.Attributes
	want := map[string][]string{"TocEntry": {"Title"}, "img": {"alt", "ALT"}, "*": {"title"}}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("attributes = %#v, want %#v", got, want)
	}
}

func TestValidate_XMLAttributes(t *testing.T) {
	for _, tc := range []struct {
		name  string
		attrs map[string][]string
		want  string
	}{
		{"bad element", map[string][]string{"1img": {"alt"}}, `"1img" is not an element name`},
		{"bad attribute", map[string][]string{"img": {"a b"}}, `"a b" is not an attribute name`},
		{"prefixed attribute", map[string][]string{"img": {"xlink:title"}}, `Write the name without it: "title"`},
		{"prefixed element", map[string][]string{"MadCap:keyword": {"term"}}, `Write the name without it: "keyword"`},
		{"link", map[string][]string{"a": {"href"}}, `The attribute "href" cannot be translated`},
		{"identifier on any element", map[string][]string{"*": {"id"}}, `The attribute "id" cannot be translated`},
		{"language", map[string][]string{"p": {"lang"}}, `The attribute "lang" cannot be translated`},
		// A browser that reads the file as HTML ignores the case of a name.
		{"link in capitals", map[string][]string{"a": {"HREF"}}, `The attribute "HREF" cannot be translated`},
		{"style with a capital", map[string][]string{"*": {"Style"}}, `The attribute "Style" cannot be translated`},
		// A browser runs an on… attribute of an exported page as script.
		{"event handler", map[string][]string{"*": {"onclick"}}, `The attribute "onclick" cannot be translated`},
		{"event handler in capitals", map[string][]string{"button": {"onLoad"}}, `The attribute "onLoad" cannot be translated`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			x := parser.DefaultXMLOptions()
			x.Attributes = tc.attrs
			err := validate(Options{XML: &x})
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("err = %v, want a client error with %q", err, tc.want)
			}
		})
	}

	x := parser.DefaultXMLOptions()
	// "on" alone, or with anything but letters after it, is no event handler.
	x.Attributes = map[string][]string{"*": {"alt", "title", "on", "on-label"}, "TocEntry": {"Title"}}
	if err := validate(normalized(FormatXML, Options{XML: &x})); err != nil {
		t.Errorf("valid attributes do not validate: %v", err)
	}

	many := map[string][]string{}
	for i := 0; i <= maxNames; i++ {
		many["e"+strings.Repeat("x", i)] = []string{"alt"}
	}
	if err := checkSizes(Options{XML: &parser.XMLOptions{Attributes: many}}); err == nil {
		t.Error("checkSizes let too many elements through")
	}
	if err := checkSizes(Options{XML: &parser.XMLOptions{Attributes: map[string][]string{"img": make([]string, maxNames+1)}}}); err == nil {
		t.Error("checkSizes let too many attributes of one element through")
	}
}

// An attribute that is never text is not translated even when a stored
// configuration names it.
func TestXMLNeverTextAttributeIsNotASegment(t *testing.T) {
	x := parser.DefaultXMLOptions()
	x.Attributes = map[string][]string{"a": {"href", "SRC", "title", "onclick"}}
	segments, err := parser.XML{Options: &x}.Parse([]byte(`<doc><a href="https://example.com" SRC="a.png" title="Tip" onclick="go()"/></doc>`))
	if err != nil {
		t.Fatal(err)
	}
	if len(segments) != 1 || segments[0].Key != "/doc/a/@title" {
		t.Errorf("segments = %+v, want only the title", segments)
	}
}

// An InDesign profile reads parent pages unless it says otherwise, and keeps
// no other format's options.
func TestNormalized_IDML(t *testing.T) {
	if f, ok := FormatOf("idml"); !ok || f != FormatIDML {
		t.Errorf("FormatOf(idml) = %q, %v", f, ok)
	}
	if got := normalized(FormatIDML, Options{}).IDML; got == nil || !got.ParentPages {
		t.Errorf("no options = %#v, want parent pages read", got)
	}
	got := normalized(FormatIDML, Options{IDML: &parser.IDMLOptions{ParentPages: false}, SVG: &parser.SVGOptions{}, TagPatterns: []parser.TagPattern{{Pattern: `x+`}}})
	if got.IDML == nil || got.IDML.ParentPages {
		t.Errorf("idml = %#v, want parent pages off", got.IDML)
	}
	if got.SVG != nil || got.XML != nil || got.HTML != nil || got.InlineHTML != nil || len(got.TagPatterns) != 0 {
		t.Errorf("an InDesign profile kept another format's options: %#v", got)
	}
	if got := normalized(FormatSVG, Options{IDML: &parser.IDMLOptions{}}).IDML; got != nil {
		t.Errorf("an SVG profile kept InDesign options: %#v", got)
	}
}

func TestNormalized_JSONExcludeKeys(t *testing.T) {
	got := normalized(FormatJSON, Options{JSON: &parser.JSONOptions{ExcludeKeys: []string{" ^@ ", "", "^@", `\.type$`}}}).JSON
	if got == nil || !reflect.DeepEqual(got.ExcludeKeys, []string{"^@", `\.type$`}) {
		t.Errorf("exclude_keys = %#v, want trimmed, without empties and repeats", got)
	}
	if got := normalized(FormatJSON, Options{}).JSON; got == nil || got.ExcludeKeys == nil || len(got.ExcludeKeys) != 0 {
		t.Errorf("no options = %#v, want an empty list", got)
	}
	if got := normalized(FormatPO, Options{JSON: &parser.JSONOptions{ExcludeKeys: []string{"^@"}}}).JSON; got != nil {
		t.Errorf("json options kept on po: %#v", got)
	}
}

func TestValidate_JSONExcludeKeys(t *testing.T) {
	many := make([]string, maxKeyPatterns+1)
	for i := range many {
		many[i] = "k" + strings.Repeat("x", i)
	}
	for _, tc := range []struct {
		name string
		keys []string
		want string
	}{
		{"fine", []string{"^@", `(^|\.)@`}, ""},
		{"bad regex", []string{"^@", "("}, "Key pattern 2 is not a valid regular expression"},
		{"every key", []string{".*"}, "Key pattern 1 matches every key"},
		{"too long", []string{strings.Repeat("a", maxKeyPatternLen+1)}, "Key pattern 1 is too long"},
		{"too many", many, "at most 20 key patterns"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(normalized(FormatJSON, Options{JSON: &parser.JSONOptions{ExcludeKeys: tc.keys}}))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
	if err := checkSizes(Options{JSON: &parser.JSONOptions{ExcludeKeys: many}}); err == nil {
		t.Error("checkSizes let too many key patterns through")
	}
}

func TestNormalized_Regex(t *testing.T) {
	got := normalized(FormatRegex, Options{Regex: &parser.RegexOptions{Rules: []parser.RegexRule{
		{Name: " Entry ", Pattern: `^(?P<source>.+)$`}, {Pattern: ""}, {Name: "Again", Pattern: `^(?P<source>.+)$`},
	}}}).Regex
	if got == nil || !reflect.DeepEqual(got.Rules, []parser.RegexRule{{Name: "Entry", Pattern: `^(?P<source>.+)$`}}) {
		t.Errorf("rules = %#v, want the name trimmed, without empty and repeated patterns", got)
	}
	if got := normalized(FormatRegex, Options{}).Regex; got == nil || got.Rules == nil || len(got.Rules) != 0 {
		t.Errorf("no options = %#v, want an empty list", got)
	}
	if got := normalized(FormatTXT, Options{Regex: &parser.RegexOptions{Rules: []parser.RegexRule{{Pattern: "(?P<source>x)"}}}}).Regex; got != nil {
		t.Errorf("regex options kept on txt: %#v", got)
	}
	if !parser.TagPatternFormat(FormatRegex) {
		t.Error("regex text takes no tag patterns")
	}
}

func TestValidate_Regex(t *testing.T) {
	many := make([]parser.RegexRule, maxRegexRules+1)
	for i := range many {
		many[i] = parser.RegexRule{Pattern: "(?P<source>a" + strings.Repeat("x", i) + ")"}
	}
	for _, tc := range []struct {
		name  string
		rules []parser.RegexRule
		want  string
	}{
		{"fine", []parser.RegexRule{{Pattern: `^(?P<key>\w+)=(?P<source>.+)$`}}, ""},
		{"none", nil, "at least one rule"},
		{"no source", []parser.RegexRule{{Pattern: `^(\w+)=(.+)$`}}, "Rule 1 needs a group named source"},
		{"bad regex", []parser.RegexRule{{Pattern: `(?P<source>a)`}, {Pattern: "("}}, "Rule 2 is not a valid regular expression"},
		{"too long", []parser.RegexRule{{Pattern: "(?P<source>" + strings.Repeat("a", maxRegexPatternLen) + ")"}}, "Rule 1 is too long"},
		{"too many", many, "at most 20 rules"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := validate(normalized(FormatRegex, Options{Regex: &parser.RegexOptions{Rules: tc.rules}}))
			if tc.want == "" {
				if err != nil {
					t.Fatalf("validate: %v", err)
				}
				return
			}
			var ce *httputil.ClientError
			if !errors.As(err, &ce) || !strings.Contains(err.Error(), tc.want) {
				t.Errorf("validate = %v, want a client error with %q", err, tc.want)
			}
		})
	}
	if err := checkSizes(Options{Regex: &parser.RegexOptions{Rules: many}}); err == nil {
		t.Error("checkSizes let too many rules through")
	}
	if Pickable(FormatRegex) || !Pickable(FormatTXT) || Pickable("pdf") {
		t.Error("Pickable: want every format but regex text")
	}
}
