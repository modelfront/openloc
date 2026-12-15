package terminology

import (
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

func testGuesser(base db.TermBasis) headingGuesser {
	return newHeadingGuesser(base, []db.Language{
		{Code: "en", Name: "English"}, {Code: "en-us", Name: "English (US)"},
		{Code: "es", Name: "Spanish"}, {Code: "es-es", Name: "Spanish (Spain)"},
		{Code: "es-mx", Name: "Spanish (Mexico)"}, {Code: "fr-fr", Name: "French (France)"},
		{Code: "pt-br", Name: "Portuguese (Brazil)"}, {Code: "id", Name: "Indonesian"},
		{Code: "de", Name: "German"},
	})
}

// guessed renders a suggested mapping as "A=source_term:en-us B=definition".
func guessed(m SheetMapping) string {
	parts := make([]string, len(m.Columns))
	for i, c := range m.Columns {
		parts[i] = c.Column + "=" + c.Field
		if c.Language != "" {
			parts[i] += ":" + c.Language
		}
	}
	return strings.Join(parts, " ")
}

func TestHeadingGuesser_Mapping(t *testing.T) {
	cases := []struct {
		name   string
		titles []string
		want   string
	}{
		{
			"language names and attribute words",
			[]string{"English", "Part of speech", "Definition", "Example", "Spanish (Spain)", "French (France)"},
			"A=source_term:en-us B=part_of_speech C=definition D=example E=target_term:es-es F=target_term:fr-fr",
		},
		{
			"language codes, in any case and with an underscore",
			[]string{"EN", "es-MX", "pt_BR", "Notes", "Status"},
			"A=source_term:en-us B=target_term:es-mx C=target_term:pt-br D=notes E=status",
		},
		{
			"a code in brackets and words around a language name",
			[]string{"Source term (en-US)", "Spanish translation", "Term [de]", "Subject"},
			"A=source_term:en-us B=target_term:es C=target_term:de D=domain",
		},
		{
			"source and target words without a language",
			[]string{"Source", "Target", "Comment"},
			"A=source_term:en-us B=target_term:es-es C=notes",
		},
		{
			"an attribute word wins over a language in the same heading",
			[]string{"English", "English definition", "German"},
			"A=source_term:en-us B=definition C=target_term:de",
		},
		{
			"ID next to no language code is a row id, not Indonesian",
			[]string{"ID", "English", "Spanish"},
			"B=source_term:en-us C=target_term:es",
		},
		{
			"ID next to language codes is Indonesian",
			[]string{"en", "id", "de"},
			"A=source_term:en-us B=target_term:id C=target_term:de",
		},
		{
			"a language the app does not offer falls back to its base, or is left out",
			[]string{"en", "es-419", "tlh"},
			"A=source_term:en-us B=target_term:es",
		},
		{
			"a second column of an attribute is left out",
			[]string{"en", "es", "Note", "Notes 2"},
			"A=source_term:en-us B=target_term:es C=notes",
		},
	}
	g := testGuesser(sheetBase)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := g.mapping("Sheet1", tc.titles, false)
			if got := guessed(m); got != tc.want {
				t.Fatalf("mapping = %s\nwant      %s", got, tc.want)
			}
			if !m.HeaderRow || m.Sheet != "Sheet1" {
				t.Fatalf("header_row %v, sheet %q; want a header row on Sheet1", m.HeaderRow, m.Sheet)
			}
		})
	}
}

func TestHeadingGuesser_NoReadableHeading(t *testing.T) {
	g := testGuesser(sheetBase)
	titles := []string{"doorbell", "timbre", "approved", "a note", "Hardware", "extra"}

	if m := g.mapping("Sheet1", titles, false); m.HeaderRow || len(m.Columns) != 0 {
		t.Fatalf("workbook: mapping = %+v, want no header row and no columns", m)
	}
	// A CSV without a header keeps the order the plain CSV import reads.
	m := g.mapping("", titles, true)
	if m.HeaderRow {
		t.Fatal("CSV without a header: header_row must be false")
	}
	if got, want := guessed(m), "A=source_term:en-us B=target_term:es-es C=status D=notes E=domain"; got != want {
		t.Fatalf("CSV mapping = %s, want %s", got, want)
	}
	if got := guessed(g.mapping("", titles[:2], true)); got != "A=source_term:en-us B=target_term:es-es" {
		t.Fatalf("two-column CSV mapping = %s", got)
	}
}

func TestHeadingGuesser_TargetWithoutLanguageWhenTheBaseHasSeveral(t *testing.T) {
	base := sheetBase
	base.TargetLanguages = []string{"es-es", "fr-fr"}
	m := testGuesser(base).mapping("", []string{"Source", "Target"}, false)
	if got := guessed(m); got != "A=source_term:en-us B=target_term" {
		t.Fatalf("mapping = %s, want the target's language left open", got)
	}
}

func TestHeadingGuesser_LanguageNamesWithoutAHeadingWord(t *testing.T) {
	if got := guessed(testGuesser(sheetBase).mapping("Glossary", []string{"English", "Spanish"}, false)); got != "A=source_term:en-us B=target_term:es" {
		t.Errorf("suggested = %s", got)
	}
}
