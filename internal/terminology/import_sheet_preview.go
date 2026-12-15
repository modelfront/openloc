package terminology

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/sheetimport"
)

// SheetPreview is the start of a workbook or CSV, for the step where the
// user says what each column holds.
type SheetPreview struct {
	Format string `json:"format"`
	// Recognized: a CSV whose header the plain CSV import reads by name, so
	// it needs no mapping.
	Recognized bool                `json:"recognized"`
	Sheets     []SheetPreviewSheet `json:"sheets"`
}

// SheetPreviewSheet is one visible sheet with rows and the mapping guessed
// from its first row; a CSV is one sheet without a name.
type SheetPreviewSheet struct {
	sheetimport.Sheet
	Suggested SheetMapping `json:"suggested"`
}

// PreviewSheet reads the start of a mapped import's file and suggests a
// mapping per sheet. A file the user can fix is an ImportError.
func (s *Service) PreviewSheet(ctx context.Context, base db.TermBasis, format string, content []byte) (SheetPreview, error) {
	languages, err := s.queries.ListLanguages(ctx)
	if err != nil {
		return SheetPreview{}, fmt.Errorf("list languages: %w", err)
	}
	heads, err := sheetimport.ReadHeads(ctx, format, content, "term import preview")
	if err != nil {
		return SheetPreview{}, fromSheetError(err)
	}
	guess := newHeadingGuesser(base, languages)
	csv := format == sheetimport.FormatCSV
	out := SheetPreview{Format: format, Sheets: []SheetPreviewSheet{}}
	for _, h := range heads {
		if csv {
			header := parseCSVHeader(h.Rows[0])
			out.Recognized = header.source >= 0 && header.target >= 0
		}
		out.Sheets = append(out.Sheets, SheetPreviewSheet{Sheet: h.Sheet(), Suggested: guess.mapping(h.Name, h.Titles(), csv)})
	}
	return out, nil
}

// headingGuesser reads the headings of a first row for a term base: which
// column is a term in which language, and which holds an attribute.
type headingGuesser struct {
	base  db.TermBasis
	terms sheetimport.Guesser
}

func newHeadingGuesser(base db.TermBasis, languages []db.Language) headingGuesser {
	g := sheetimport.NewGuesser(languages)
	g.SourceLanguage = base.SourceLanguage
	if len(base.TargetLanguages) == 1 {
		g.SoleTarget = base.TargetLanguages[0]
	}
	g.Attribute = attributeField
	return headingGuesser{base: base, terms: g}
}

// attributeWords are the heading words that name an attribute column, in the
// order they are tried.
var attributeWords = []struct {
	field string
	words []string
}{
	{FieldDefinition, []string{"definition", "definitions", "def"}},
	{FieldPartOfSpeech, []string{"pos", "speech", "grammar"}},
	{FieldExample, []string{"example", "examples", "context", "usage", "sentence"}},
	{FieldDomain, []string{"domain", "subject", "category"}},
	{FieldStatus, []string{"status"}},
	{FieldNotes, []string{"note", "notes", "comment", "comments", "remark", "remarks"}},
}

// mapping suggests a SheetMapping from the headings of a first row. Without
// a heading it can read, a workbook gets no columns and no header row; a CSV
// gets the order the plain CSV import reads a file without a header in.
func (g headingGuesser) mapping(sheet string, titles []string, csv bool) SheetMapping {
	m := SheetMapping{Sheet: sheet, Columns: []ColumnMapping{}}
	cols, terms := g.terms.Columns(titles)
	// A header row names its term columns. A first row where only an
	// attribute word matched ("a note") is data.
	if terms {
		for i, c := range cols {
			field, lang := c.Role, c.Lang
			switch c.Role {
			case "":
				continue
			case sheetimport.RoleSource:
				field, lang = FieldSourceTerm, g.base.SourceLanguage
			case sheetimport.RoleTarget:
				field = FieldTargetTerm
			}
			m.Columns = append(m.Columns, ColumnMapping{Column: sheetimport.Letter(i), Field: field, Language: lang})
		}
		m.HeaderRow = true
		return m
	}
	if csv {
		legacy := []ColumnMapping{
			{Column: "A", Field: FieldSourceTerm, Language: g.base.SourceLanguage},
			{Column: "B", Field: FieldTargetTerm, Language: g.terms.SoleTarget},
			{Column: "C", Field: FieldStatus},
			{Column: "D", Field: FieldNotes},
			{Column: "E", Field: FieldDomain},
		}
		m.Columns = legacy[:min(len(legacy), len(titles))]
	}
	return m
}

func attributeField(words []string) string {
	for _, a := range attributeWords {
		if sheetimport.HasWord(words, a.words) {
			return a.field
		}
	}
	return ""
}
