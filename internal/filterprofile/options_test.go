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
