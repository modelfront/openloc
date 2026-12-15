package terminology

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
)

var sheetBase = db.TermBasis{ID: 1, SourceLanguage: "en-us", TargetLanguages: []string{"es-es"}}

// glossaryMapping reads: A source, B part of speech, C definition, D example,
// E Spanish, F French, G notes, H status, I domain.
func glossaryMapping() SheetMapping {
	return SheetMapping{HeaderRow: true, Columns: []ColumnMapping{
		{Column: "A", Field: FieldSourceTerm},
		{Column: "B", Field: FieldPartOfSpeech},
		{Column: "C", Field: FieldDefinition},
		{Column: "D", Field: FieldExample},
		{Column: "E", Field: FieldTargetTerm, Language: "es-ES"},
		{Column: "F", Field: FieldTargetTerm, Language: "fr_FR"},
		{Column: "G", Field: FieldNotes},
		{Column: "H", Field: FieldStatus},
		{Column: "I", Field: FieldDomain},
	}}
}

func mustPlan(t *testing.T, m SheetMapping) sheetPlan {
	t.Helper()
	p, err := m.plan(sheetBase)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	return p
}

func TestSheetPlan_RowBecomesAConceptWithEveryField(t *testing.T) {
	p := mustPlan(t, glossaryMapping())
	ci, kind := p.concept([]string{
		" doorbell ", "noun", "A button at the door", "Ring the doorbell.",
		"timbre", "sonnette", "Never translate the brand", "Forbidden", "Hardware",
	})
	if kind != rowConcept {
		t.Fatalf("kind = %v, want a concept", kind)
	}
	notes := "Never translate the brand; Example: Ring the doorbell."
	want := ConceptInput{
		Definition: "A button at the door", Domain: "Hardware",
		Terms: []ConceptTermInput{
			{Language: "en-us", Text: "doorbell", Status: "approved", PartOfSpeech: "noun"},
			{Language: "es-es", Text: "timbre", Status: "forbidden", PartOfSpeech: "noun", Notes: notes},
			{Language: "fr-fr", Text: "sonnette", Status: "forbidden", PartOfSpeech: "noun", Notes: notes},
		},
	}
	if !reflect.DeepEqual(ci, want) {
		t.Fatalf("concept =\n%+v\nwant\n%+v", ci, want)
	}
}

func TestSheetPlan_EmptyTargetAddsNoTermAndUnknownStatusIsApproved(t *testing.T) {
	p := mustPlan(t, glossaryMapping())
	ci, kind := p.concept([]string{"camera", "", "", "", "", "caméra", "", "preferred"})
	if kind != rowConcept {
		t.Fatalf("kind = %v, want a concept", kind)
	}
	want := []ConceptTermInput{
		{Language: "en-us", Text: "camera", Status: "approved"},
		{Language: "fr-fr", Text: "caméra", Status: "approved"},
	}
	if !reflect.DeepEqual(ci.Terms, want) {
		t.Fatalf("terms = %+v, want %+v", ci.Terms, want)
	}
}

func TestSheetPlan_SourceWithoutTargetsIsStillAConcept(t *testing.T) {
	p := mustPlan(t, glossaryMapping())
	ci, kind := p.concept([]string{"chime", "", "The sound of the bell"})
	if kind != rowConcept || len(ci.Terms) != 1 || ci.Definition != "The sound of the bell" {
		t.Fatalf("kind %v, concept %+v; want one source term and the definition", kind, ci)
	}
}

func TestSheetPlan_BlankRowsAreNotCountedAndRowsWithoutSourceAre(t *testing.T) {
	p := mustPlan(t, glossaryMapping())
	for name, row := range map[string][]string{
		"no cells":         nil,
		"only spaces":      {" ", "", "  "},
		"unmapped columns": {"", "", "", "", "", "", "", "", "", "text in J"},
	} {
		if _, kind := p.concept(row); kind != rowBlank {
			t.Errorf("%s: kind = %v, want blank", name, kind)
		}
	}
	if _, kind := p.concept([]string{"", "", "", "", "timbre"}); kind != rowNoSource {
		t.Errorf("target without source: kind = %v, want no source", kind)
	}
}

func TestSheetPlan_SeparatorSplitsTermCellsOnly(t *testing.T) {
	m := glossaryMapping()
	m.TermSeparator = " ; "
	p := mustPlan(t, m)
	ci, _ := p.concept([]string{"car; automobile ;", "noun", "A vehicle; with wheels", "", "coche;auto; coche"})

	var got []string
	for _, term := range ci.Terms {
		got = append(got, term.Language+":"+term.Text)
	}
	// The repeated "coche" stays here: the insert drops repeats inside a concept.
	want := []string{"en-us:car", "en-us:automobile", "es-es:coche", "es-es:auto", "es-es:coche"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("terms = %v, want %v", got, want)
	}
	if ci.Definition != "A vehicle; with wheels" {
		t.Fatalf("definition = %q: the separator must not touch it", ci.Definition)
	}
}

func TestSheetMapping_PlanRefusals(t *testing.T) {
	col := func(letter, field, lang string) ColumnMapping {
		return ColumnMapping{Column: letter, Field: field, Language: lang}
	}
	src, tgt := col("A", FieldSourceTerm, ""), col("B", FieldTargetTerm, "es")
	cases := map[string]struct {
		m    SheetMapping
		want string
	}{
		"no columns":           {SheetMapping{}, "no columns"},
		"no source":            {SheetMapping{Columns: []ColumnMapping{tgt}}, "exactly one column as the source term"},
		"two sources":          {SheetMapping{Columns: []ColumnMapping{src, col("C", FieldSourceTerm, ""), tgt}}, "exactly one column as the source term"},
		"no target":            {SheetMapping{Columns: []ColumnMapping{src}}, "at least one column as a target term"},
		"bad letter":           {SheetMapping{Columns: []ColumnMapping{col("A1", FieldSourceTerm, ""), tgt}}, "not a column letter"},
		"column twice":         {SheetMapping{Columns: []ColumnMapping{src, col("a", FieldTargetTerm, "es")}}, "Column A is mapped twice"},
		"unknown field":        {SheetMapping{Columns: []ColumnMapping{src, tgt, col("C", "ignore", "")}}, "is not a field"},
		"definition twice":     {SheetMapping{Columns: []ColumnMapping{src, tgt, col("C", FieldDefinition, ""), col("D", FieldDefinition, "")}}, "Only one column can hold the definition"},
		"target no language":   {SheetMapping{Columns: []ColumnMapping{src, col("B", FieldTargetTerm, "")}}, "Column B: choose the language"},
		"unknown language":     {SheetMapping{Columns: []ColumnMapping{src, col("B", FieldTargetTerm, "qty")}}, "is not a language code"},
		"target equals source": {SheetMapping{Columns: []ColumnMapping{src, col("B", FieldTargetTerm, "en-US")}}, "Column B: the target language is the same"},
		"long separator":       {SheetMapping{TermSeparator: "----", Columns: []ColumnMapping{src, tgt}}, "at most 3 characters"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			_, err := tc.m.plan(sheetBase)
			var ierr ImportError
			if !errors.As(err, &ierr) {
				t.Fatalf("err = %v, want an ImportError", err)
			}
			if !strings.Contains(ierr.Msg, tc.want) {
				t.Fatalf("message = %q, want it to contain %q", ierr.Msg, tc.want)
			}
		})
	}
}

func TestSheetMapping_TwoColumnsOfOneTargetLanguageAreSynonyms(t *testing.T) {
	p := mustPlan(t, SheetMapping{Columns: []ColumnMapping{
		{Column: "A", Field: FieldSourceTerm},
		{Column: "B", Field: FieldTargetTerm, Language: "es"},
		{Column: "C", Field: FieldTargetTerm, Language: "es"},
	}})
	ci, _ := p.concept([]string{"car", "coche", "auto"})
	if len(ci.Terms) != 3 || ci.Terms[1].Text != "coche" || ci.Terms[2].Text != "auto" {
		t.Fatalf("terms = %+v, want car, coche, auto", ci.Terms)
	}
}

// A preview or import refused because the server is reading too many
// workbooks is a 503 the user can retry, not a logged 500.
func TestSheetError_BusyIsServiceUnavailable(t *testing.T) {
	w := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, "/", nil)
	sheetError(w, r, fmt.Errorf("read: %w", parser.ErrBusy), db.TermBasis{ID: 1}, "preview", "test")
	if w.Code != http.StatusServiceUnavailable || !strings.Contains(w.Body.String(), "Try again") {
		t.Fatalf("busy answer = %d %s, want 503 with the busy message", w.Code, w.Body.String())
	}
}
