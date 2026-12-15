package translationmemory

import (
	"errors"
	"slices"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/sheetimport"
)

func cols(spec ...string) []sheetimport.ColumnMapping {
	out := make([]sheetimport.ColumnMapping, len(spec))
	for i, s := range spec {
		parts := strings.Split(s, ":")
		out[i] = sheetimport.ColumnMapping{Column: parts[0], Field: parts[1]}
		if len(parts) > 2 {
			out[i].Language = parts[2]
		}
	}
	return out
}

func mustSheetPlan(t *testing.T, m SheetMapping) sheetPlan {
	t.Helper()
	p, err := m.plan()
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return p
}

func TestSheetMapping_PlanNormalizesLanguages(t *testing.T) {
	p := mustSheetPlan(t, SheetMapping{HeaderRow: true, Columns: cols("b:source:EN_us", "D:target:de-DE", "C:target:fr")})
	if p.source != (sheetColumn{index: 1, letter: "B", lang: "en-us"}) {
		t.Errorf("source = %+v", p.source)
	}
	want := []sheetColumn{{index: 3, letter: "D", lang: "de-de"}, {index: 2, letter: "C", lang: "fr"}}
	if !slices.Equal(p.targets, want) || !p.header {
		t.Errorf("targets = %+v, header %v", p.targets, p.header)
	}
}

// A mapping may hold as many target columns as the preview shows, and no more
// (the refusal is a case below).
func TestSheetMapping_PlanTakesUpToTheTargetCap(t *testing.T) {
	if p := mustSheetPlan(t, SheetMapping{Columns: manyTargets(maxSheetTargets)}); len(p.targets) != 100 {
		t.Errorf("targets = %d, want 100", len(p.targets))
	}
}

func TestSheetMapping_PlanRefusals(t *testing.T) {
	cases := map[string]struct {
		columns []sheetimport.ColumnMapping
		want    string
	}{
		"no columns":        {nil, "has no columns"},
		"no source":         {cols("A:target:de"), "exactly one column as the source"},
		"two sources":       {cols("A:source:en", "B:source:en", "C:target:de"), "exactly one column as the source"},
		"no target":         {cols("A:source:en"), "at least one column as a target"},
		"unknown field":     {cols("A:source:en", "B:notes"), `"notes" is not a field`},
		"no language":       {cols("A:source", "B:target:de"), "Column A: choose the language of the text."},
		"unknown language":  {cols("A:source:en", "B:target:klingon"), "not a language code"},
		"same language":     {cols("A:source:en", "B:target:EN"), "Column B: the target language is the same"},
		"column twice":      {cols("A:source:en", "a:target:de"), "Column A is mapped twice"},
		"not a column":      {cols("A1:source:en", "B:target:de"), "not a column letter"},
		"term field reused": {cols("A:source_term:en", "B:target:de"), "is not a field"},
		"too many targets":  {manyTargets(maxSheetTargets + 1), "at most 100 columns as targets"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := SheetMapping{Columns: tc.columns}.plan()
			var verr ValidationError
			if !errors.As(err, &verr) || !strings.Contains(verr.Msg, tc.want) {
				t.Fatalf("err = %v, want a ValidationError with %q", err, tc.want)
			}
		})
	}
}

// manyTargets maps column A as the English source and n columns after it as
// German targets.
func manyTargets(n int) []sheetimport.ColumnMapping {
	out := cols("A:source:en")
	for i := 1; i <= n; i++ {
		out = append(out, sheetimport.ColumnMapping{Column: sheetimport.Letter(i), Field: SheetFieldTarget, Language: "de"})
	}
	return out
}

// rowsOf feeds rows to the plan as a sheet would; nil is an unreadable row.
func rowsOf(rows ...[]string) func(func([]string, error) bool) {
	return func(yield func([]string, error) bool) {
		for _, r := range rows {
			var err error
			if r == nil {
				err = sheetimport.ErrUnreadableRow
			}
			if !yield(r, err) {
				return
			}
		}
	}
}

type unitLine struct {
	id   string
	pos  int32
	skip string
	src  string
	tgt  string
}

func planUnits(t *testing.T, p sheetPlan, rows ...[]string) []unitLine {
	t.Helper()
	var out []unitLine
	for row, err := range p.rows(rowsOf(rows...)) {
		if err != nil {
			t.Fatal(err)
		}
		for _, u := range p.units(row, "Ann <ann@test.com>") {
			if u.skip == "" && (u.Creator != "Ann <ann@test.com>" || u.ChangeUser != u.Creator) {
				t.Errorf("unit %s author = %q / %q", u.id, u.Creator, u.ChangeUser)
			}
			out = append(out, unitLine{u.id, u.pos, u.skip, u.SourceText, u.TargetText})
		}
	}
	return out
}

// Each row gives one unit per target column, named by its target cell and
// placed at its row; the header row and rows with nothing in a mapped column
// give none; a row without a source rules out each of its units, an empty
// target cell its own; an unreadable row is one unit.
func TestSheetPlan_RowsBecomeOneUnitPerTargetCell(t *testing.T) {
	p := mustSheetPlan(t, SheetMapping{HeaderRow: true, Columns: cols("A:source:en", "C:target:de", "D:target:fr")})
	got := planUnits(t, p,
		[]string{"English", "Notes", "German", "French"},
		[]string{" car ", "ignored", "Auto", "voiture"},
		[]string{"", "only a note"},
		[]string{"bus", "", "Bus"},
		nil,
		[]string{"", "", "Zug", ""},
	)
	want := []unitLine{
		{"C2", 2, "", "car", "Auto"},
		{"D2", 2, "", "car", "voiture"},
		{"C4", 4, "", "bus", "Bus"},
		{"D4", 4, SkipNoTranslation, "bus", ""},
		{"row 5", 5, SkipUnreadable, "", ""},
		{"C6", 6, SkipNoSource, "", "Zug"},
		{"D6", 6, SkipNoSource, "", ""},
	}
	if !slices.Equal(got, want) {
		t.Fatalf("units =\n%v\nwant\n%v", got, want)
	}
}

// Without a header row the first row is data; the header is the first row
// the source could read.
func TestSheetPlan_HeaderIsTheFirstReadableRow(t *testing.T) {
	p := mustSheetPlan(t, SheetMapping{Columns: cols("A:source:en", "B:target:de")})
	if got := planUnits(t, p, []string{"car", "Auto"}); len(got) != 1 || got[0].id != "B1" {
		t.Fatalf("no header: units = %v, want B1", got)
	}
	p.header = true
	got := planUnits(t, p, nil, []string{"English", "German"}, []string{"car", "Auto"})
	if len(got) != 2 || got[0].skip != SkipUnreadable || got[1].id != "B3" {
		t.Fatalf("header after an unreadable row: units = %v", got)
	}
}

func TestSheetGuesser_Mapping(t *testing.T) {
	languages := []db.Language{
		{Code: "en", Name: "English"}, {Code: "en-us", Name: "English (US)"}, {Code: "de", Name: "German"},
		{Code: "de-de", Name: "German (Germany)"}, {Code: "fr", Name: "French"}, {Code: "es", Name: "Spanish"},
		{Code: "en-gb", Name: "English (UK)"}, {Code: "de-at", Name: "German (Austria)"},
	}
	src := "en-us"
	tm := db.TmCollection{SourceLanguage: &src, TargetLanguages: []string{"de-de", "fr"}}
	guessed := func(m SheetMapping) string {
		parts := make([]string, len(m.Columns))
		for i, c := range m.Columns {
			parts[i] = c.Column + "=" + c.Field + ":" + c.Language
		}
		return strings.Join(parts, " ")
	}
	g := newSheetGuesser(tm, languages)
	cases := []struct {
		name   string
		titles []string
		header bool
		want   string
	}{
		{"names take the TM's own languages", []string{"ID", "German", "English", "French"}, true,
			"B=target:de-de C=source:en-us D=target:fr"},
		{"a heading's region is kept", []string{"en-GB", "Spanish", "de-AT"}, true,
			"A=source:en-gb B=target:es C=target:de-at"},
		{"source and target words", []string{"Source", "Translation", "Comment"}, true,
			"A=source:en-us B=target:"},
		{"no heading: A is the source, B the target", []string{"car", "Auto", "x"}, false,
			"A=source:en-us B=target:"},
		{"a single column guesses nothing", []string{"car"}, false, ""},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := g.mapping("Sheet1", tc.titles)
			if got := guessed(m); got != tc.want || m.HeaderRow != tc.header || m.Sheet != "Sheet1" {
				t.Fatalf("mapping = %s (header %v)\nwant      %s (header %v)", got, m.HeaderRow, tc.want, tc.header)
			}
		})
	}
	// A TM with one target language fills it in for a target without one.
	tm.TargetLanguages = []string{"de-de"}
	if got := guessed(newSheetGuesser(tm, languages).mapping("", []string{"car", "Auto"})); got != "A=source:en-us B=target:de-de" {
		t.Fatalf("sole target: mapping = %s", got)
	}
}
