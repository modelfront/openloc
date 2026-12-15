package qa

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"openloc/internal/httputil"
)

// runWhitespace returns the messages of the whitespace findings for one
// segment. rich holds the source and target rich text, when the segment has
// tags.
func runWhitespace(source, target, config string, rich ...string) []string {
	p := CheckAllParams{
		Source: source, Target: target,
		Rules: map[string]string{WhitespaceCheckType: "warning"},
	}
	if len(rich) == 2 {
		p.SourceRichText, p.TargetRichText = rich[0], rich[1]
	}
	if config != "" {
		p.RuleConfigs = map[string][]byte{WhitespaceCheckType: []byte(config)}
	}
	var out []string
	for _, i := range CheckAllWithParams(context.Background(), p) {
		if i.CheckType == WhitespaceCheckType {
			if i.Severity != "warning" {
				panic("whitespace finding has severity " + i.Severity)
			}
			out = append(out, i.Message)
		}
	}
	return out
}

func TestCheckWhitespace(t *testing.T) {
	cases := []struct {
		name, source, target, config string
		want                         []string
	}{
		{"clean", "The trail is 5 miles long.", "El sendero mide 8 km.", "", nil},
		{"double space", "The trail is 5 miles long.", "El sendero mide  8 km.", "",
			[]string{`Multiple spaces after "mide"`}},
		{"double space before a number", "The race covers 10 miles.", "La carrera cubre 10  miles.", "",
			[]string{`Multiple spaces after "10"`}},
		{"flagged when the source has the same run", "a  b", "x  y", "",
			[]string{`Multiple spaces after "x"`}},
		{"a no-break space counts as a space", "a b", "x\u00a0 y", "",
			[]string{`Multiple spaces after "x"`}},
		{"tabs and line breaks are not spaces", "a\tb\nc", "x\t\ty\n\nz", "", nil},
		{"several runs in one finding", "a b c", "x  y   z", "",
			[]string{`Multiple spaces after "x", "y"`}},
		{"a long list is cut", "a", "a  b  c  d  e  f  g  h", "",
			[]string{`Multiple spaces after "a", "b", "c", "d", "e" and 2 more`}},
		{"space before a comma", "101, 102", "101 , 102", "",
			[]string{`Space before "," after "101"`}},
		{"space before the final period", "Hello.", "Hola .", "",
			[]string{`Space before "." after "Hola"`}},
		{"space before a closing bracket", "(see page 4)", "(ver página 4 )", "",
			[]string{`Space before ")" after "4"`}},
		{"a period that starts a word or number is fine", "Install .NET for .5 USD", "Instale .NET por .5 USD", "", nil},
		{"French spacing before ; : ! ? is fine", "Hello!", "Bonjour !", "", nil},
		{"a space before punctuation at the start", ", then", " , luego", `{"leading_trailing":false}`,
			[]string{`Space before ","`}},
		{"target starts with a space", "Hello", " Hola", "",
			[]string{"Target starts with a space; the source does not"}},
		{"target ends with a space", "Hello", "Hola ", "",
			[]string{"Target ends with a space; the source does not"}},
		{"source starts with a space", " Hello", "Hola", "",
			[]string{"Source starts with a space; the target does not"}},
		{"source ends with a space", "Hello ", "Hola", "",
			[]string{"Source ends with a space; the target does not"}},
		{"both start and end with spaces", " Hello ", " Hola ", "", nil},
		{"multiple spaces at the start", " Hello", "  Hola", "",
			[]string{"Multiple spaces at the start"}},
		{"multiple spaces at the end, the source ending in one", "Hello ", "Hola   ", "",
			[]string{`Multiple spaces after "Hola"`}},
		{"multiple spaces at the end, leading and trailing off", "Hello", "mide   8 km   ", `{"leading_trailing":false}`,
			[]string{`Multiple spaces after "mide", "km"`}},
		{"multiple spaces at the start and inside", "a b", "  x  y", `{"leading_trailing":false}`,
			[]string{`Multiple spaces at the start and after "x"`}},
		{"multiple spaces after a line break", "Hello\nworld", "Hola\n  mundo", "",
			[]string{"Multiple spaces"}},
		{"multiple spaces after a tab", "a\tb", "x\t  y", "",
			[]string{"Multiple spaces"}},
		{"every sub-check in one finding", "Hi, you", " Hola ,  tú", "",
			[]string{`Multiple spaces after ","; Space before "," after "Hola"; Target starts with a space; the source does not`}},
		{"multiple spaces off", "a b", "x  y", `{"multiple_spaces":false}`, nil},
		{"space before punctuation off", "a, b", "x , y", `{"before_punctuation":false}`, nil},
		{"leading and trailing off", "Hello", " Hola ", `{"leading_trailing":false}`, nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := runWhitespace(c.source, c.target, c.config)
			if !equalStrings(got, c.want) {
				t.Errorf("got %q, want %q", got, c.want)
			}
		})
	}
}

// A tag between two spaces is not a double space: the plain text drops the
// tag, so the check reads the text as the editor shows it.
func TestCheckWhitespace_TagsAreNotSpaces(t *testing.T) {
	got := runWhitespace("Click here", "Klicken  hier", "",
		`Click <x id="1"/> here`, `Klicken <x id="1"/> hier`)
	if len(got) != 0 {
		t.Errorf("tag between spaces: got %q, want no finding", got)
	}
	got = runWhitespace("Click here", "Klicken   hier", "",
		`Click <x id="1"/> here`, `Klicken  <x id="1"/> hier`)
	if want := []string{`Multiple spaces after "Klicken"`}; !equalStrings(got, want) {
		t.Errorf("double space before a tag: got %q, want %q", got, want)
	}
	got = runWhitespace("Click here", "Klicken  hier", "",
		`Click <x id="1"/> here`, `Klicken <x id="1"/>  hier`)
	if want := []string{`Multiple spaces after "{1}"`}; !equalStrings(got, want) {
		t.Errorf("double space after a tag: got %q, want %q", got, want)
	}
}

// A placeholder shows its own content, which may hold spaces and
// punctuation. The translator cannot edit it, so the check never reads it.
func TestCheckWhitespace_PlaceholderContentIsNotText(t *testing.T) {
	got := runWhitespace("Hello {{ name }}.", "Hola {{ name }}.", "",
		`Hello <ph id="1">{{ name }}</ph>.`, `Hola <ph id="1">{{ name }}</ph>.`)
	if len(got) != 0 {
		t.Errorf("placeholder {{ name }}: got %q, want no finding", got)
	}
	got = runWhitespace("Hello {{ name }}.", "Hola {{ name }} .", "",
		`Hello <ph id="1">{{ name }}</ph>.`, `Hola <ph id="1">{{ name }}</ph> .`)
	if want := []string{`Space before "." after "{{ name }}"`}; !equalStrings(got, want) {
		t.Errorf("space after a placeholder: got %q, want %q", got, want)
	}
}

func TestCheckWhitespace_EmptyTargetIsSkipped(t *testing.T) {
	if got := runWhitespace("Hello", "   ", ""); len(got) != 0 {
		t.Errorf("empty target: got %q, want no finding", got)
	}
}

func TestValidateWhitespaceConfig(t *testing.T) {
	for raw, want := range map[string]WhitespaceConfig{
		``:                           DefaultWhitespaceConfig(),
		`{}`:                         DefaultWhitespaceConfig(),
		`{"multiple_spaces":false}`:  {MultipleSpaces: false, LeadingTrailing: true, BeforePunctuation: true},
		`{"leading_trailing":false}`: {MultipleSpaces: true, LeadingTrailing: false, BeforePunctuation: true},
	} {
		out, err := ValidateWhitespaceConfig([]byte(raw))
		if err != nil {
			t.Fatalf("%s: %v", raw, err)
		}
		var got WhitespaceConfig
		if err := json.Unmarshal(out, &got); err != nil || got != want {
			t.Errorf("%s: saved %s, want %+v", raw, out, want)
		}
	}
	for _, raw := range []string{`{"tabs":true}`, `{"multiple_spaces":"yes"}`, `[`} {
		_, err := ValidateWhitespaceConfig([]byte(raw))
		var ce *httputil.ClientError
		if !errors.As(err, &ce) {
			t.Errorf("%s: got %v, want a client error", raw, err)
		}
	}
}

// A stored config that does not parse runs every sub-check.
func TestCheckWhitespace_MalformedStoredConfig(t *testing.T) {
	got := runWhitespace("a b", "x  y", `{"multiple_spaces":`)
	if want := []string{`Multiple spaces after "x"`}; !equalStrings(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
