package translationmemory

import (
	"context"
	"fmt"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/langcode"
	"openloc/internal/ptr"
	"openloc/internal/sheetimport"
)

// SheetPreview is the start of a workbook or CSV, for the step where the
// user says which column is the source and which are targets.
type SheetPreview struct {
	Format string              `json:"format"`
	Sheets []SheetPreviewSheet `json:"sheets"`
}

// SheetPreviewSheet is one visible sheet with rows and the mapping guessed
// from its first row; a CSV is one sheet without a name.
type SheetPreviewSheet struct {
	sheetimport.Sheet
	Suggested SheetMapping `json:"suggested"`
}

// PreviewSheet reads the start of an .xlsx or .csv upload and suggests a
// mapping per sheet for tm. Nothing is stored. A file the user can fix is a
// ValidationError.
func (s *Service) PreviewSheet(ctx context.Context, tm db.TmCollection, fileName string, content []byte) (SheetPreview, error) {
	format, ok := sheetimport.Format(fileName)
	if !ok {
		return SheetPreview{}, invalid("Only .xlsx and .csv files have columns to map.")
	}
	if int64(len(content)) > MaxSheetImportSize {
		return SheetPreview{}, invalid("Excel and CSV files can be up to %d MB.", MaxSheetImportSize>>20)
	}
	languages, err := s.queries.ListLanguages(ctx)
	if err != nil {
		return SheetPreview{}, fmt.Errorf("list languages: %w", err)
	}
	heads, err := sheetimport.ReadHeads(ctx, format, content, "TM import preview")
	if err != nil {
		return SheetPreview{}, fromSheetError(err)
	}
	g := newSheetGuesser(tm, languages)
	out := SheetPreview{Format: format, Sheets: make([]SheetPreviewSheet, 0, len(heads))}
	for _, h := range heads {
		out.Sheets = append(out.Sheets, SheetPreviewSheet{Sheet: h.Sheet(), Suggested: g.mapping(h.Name, h.Titles())})
	}
	return out, nil
}

// sheetGuesser guesses a mapping from a sheet's headings, then from the TM's
// own languages.
type sheetGuesser struct {
	sheetimport.Guesser
	targets []string
}

func newSheetGuesser(tm db.TmCollection, languages []db.Language) sheetGuesser {
	g := sheetGuesser{Guesser: sheetimport.NewGuesser(languages), targets: tm.TargetLanguages}
	g.SourceLanguage = ptr.Deref(tm.SourceLanguage)
	if len(tm.TargetLanguages) == 1 {
		g.SoleTarget = tm.TargetLanguages[0]
	}
	return g
}

// mapping suggests a SheetMapping from the headings of a first row. A row
// whose headings name no source or target column is data: column A is then
// the source and column B the target, in the TM's languages.
func (g sheetGuesser) mapping(sheet string, titles []string) SheetMapping {
	m := SheetMapping{Sheet: sheet, Columns: []sheetimport.ColumnMapping{}}
	cols, hasText := g.Columns(titles)
	if !hasText {
		if len(titles) >= 2 {
			m.Columns = []sheetimport.ColumnMapping{
				{Column: "A", Field: SheetFieldSource, Language: g.SourceLanguage},
				{Column: "B", Field: SheetFieldTarget, Language: g.SoleTarget},
			}
		}
		return m
	}
	m.HeaderRow = true
	for i, c := range cols {
		switch c.Role {
		case sheetimport.RoleSource:
			lang := c.Lang
			if g.SourceLanguage != "" && lang == langcode.BaseLang(g.SourceLanguage) {
				lang = g.SourceLanguage
			}
			m.Columns = append(m.Columns, sheetimport.ColumnMapping{Column: sheetimport.Letter(i), Field: SheetFieldSource, Language: lang})
		case sheetimport.RoleTarget:
			m.Columns = append(m.Columns, sheetimport.ColumnMapping{Column: sheetimport.Letter(i), Field: SheetFieldTarget, Language: g.declared(c.Lang)})
		}
	}
	return m
}

// declared is the TM's own target language for a heading that names only a
// base language ("Spanish" for a TM with es-ES), when the TM has exactly one
// such language; otherwise lang itself.
func (g sheetGuesser) declared(lang string) string {
	if lang == "" || lang != langcode.BaseLang(lang) {
		return lang
	}
	match := ""
	for _, t := range g.targets {
		if langcode.BaseLang(t) == lang {
			if match != "" {
				return lang
			}
			match = t
		}
	}
	if match == "" {
		return lang
	}
	return match
}
