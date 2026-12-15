package terminology

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"strings"
	"unicode/utf8"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/sheetimport"
)

// MaxSheetImportSize caps a workbook or CSV imported with a mapping (10 MB),
// on every surface.
const MaxSheetImportSize = MaxCSVImportSize

// What a column of the file holds.
const (
	FieldSourceTerm   = "source_term"
	FieldTargetTerm   = "target_term"
	FieldPartOfSpeech = "part_of_speech"
	FieldDefinition   = "definition"
	FieldExample      = "example"
	FieldDomain       = "domain"
	FieldNotes        = "notes"
	FieldStatus       = "status"
)

// maxSeparatorRunes caps SheetMapping.TermSeparator.
const maxSeparatorRunes = 3

// SheetMapping says how to read a table of terms: one row per concept, one
// column per language or attribute. Columns it does not name are not read.
type SheetMapping struct {
	// Sheet is the workbook sheet to read; empty for the first visible one.
	// A CSV has no sheets.
	Sheet string `json:"sheet,omitempty"`
	// HeaderRow: the first row names the columns and is not imported.
	HeaderRow bool `json:"header_row"`
	// TermSeparator, when set, splits a term cell that lists several terms
	// ("car; automobile") into one term each.
	TermSeparator string          `json:"term_separator,omitempty"`
	Columns       []ColumnMapping `json:"columns"`
}

// ColumnMapping is one column of a SheetMapping. Field is one of the Field
// constants; a source term column without a language uses the base's source
// language.
type ColumnMapping = sheetimport.ColumnMapping

// termColumn is a term column of a sheetPlan: its 0-based index and language.
type termColumn struct {
	index int
	lang  string
}

// sheetPlan is a validated SheetMapping. An attribute's index is -1 when no
// column holds it.
type sheetPlan struct {
	header  bool
	sep     string
	source  termColumn
	targets []termColumn

	partOfSpeech, definition, example, domain, notes, status int
}

// fieldLabels names the one-per-file fields in a message.
var fieldLabels = map[string]string{
	FieldPartOfSpeech: "part of speech",
	FieldDefinition:   "definition",
	FieldExample:      "example",
	FieldDomain:       "domain",
	FieldNotes:        "notes",
	FieldStatus:       "status",
}

func importErrorf(format string, args ...any) error {
	return ImportError{Msg: fmt.Sprintf(format, args...)}
}

// fromSheetError turns a file or mapping the user can fix, as the shared sheet
// reader reports it, into an ImportError.
func fromSheetError(err error) error {
	var serr sheetimport.Error
	if errors.As(err, &serr) {
		return ImportError{Msg: serr.Msg}
	}
	return err
}

// plan validates m for base. Every refusal is an ImportError whose message
// names what to change; it quotes the mapping, never the file.
func (m SheetMapping) plan(base db.TermBasis) (sheetPlan, error) {
	p := sheetPlan{
		header: m.HeaderRow, sep: strings.TrimSpace(m.TermSeparator),
		source:       termColumn{index: -1},
		partOfSpeech: -1, definition: -1, example: -1, domain: -1, notes: -1, status: -1,
	}
	if utf8.RuneCountInString(p.sep) > maxSeparatorRunes {
		return p, importErrorf("The separator between terms can be at most %d characters.", maxSeparatorRunes)
	}
	if len(m.Columns) == 0 {
		return p, importErrorf("The mapping has no columns. Map one column as the source term and at least one as a target term.")
	}
	attrs := map[string]*int{
		FieldPartOfSpeech: &p.partOfSpeech, FieldDefinition: &p.definition, FieldExample: &p.example,
		FieldDomain: &p.domain, FieldNotes: &p.notes, FieldStatus: &p.status,
	}
	seen := map[int]bool{}
	for _, c := range m.Columns {
		index, letter, err := sheetimport.ColumnIndex(c.Column, seen)
		if err != nil {
			return p, fromSheetError(err)
		}

		switch c.Field {
		case FieldSourceTerm:
			if p.source.index >= 0 {
				return p, importErrorf("Map exactly one column as the source term.")
			}
			lang, err := termLanguage(letter, c.Language, base.SourceLanguage)
			if err != nil {
				return p, err
			}
			p.source = termColumn{index: index, lang: lang}
		case FieldTargetTerm:
			lang, err := termLanguage(letter, c.Language, "")
			if err != nil {
				return p, err
			}
			p.targets = append(p.targets, termColumn{index: index, lang: lang})
		default:
			slot, ok := attrs[c.Field]
			if !ok {
				return p, importErrorf("Column %s: %q is not a field. Use source_term, target_term, part_of_speech, definition, example, domain, notes or status.", letter, c.Field)
			}
			if *slot >= 0 {
				return p, importErrorf("Only one column can hold the %s.", fieldLabels[c.Field])
			}
			*slot = index
		}
	}
	if p.source.index < 0 {
		return p, importErrorf("Map exactly one column as the source term.")
	}
	if len(p.targets) == 0 {
		return p, importErrorf("Map at least one column as a target term.")
	}
	for _, t := range p.targets {
		if t.lang == p.source.lang {
			return p, importErrorf("Column %s: the target language is the same as the source language.", sheetimport.Letter(t.index))
		}
	}
	return p, nil
}

// termLanguage normalizes the language of a term column; fallback stands in
// for an empty one.
func termLanguage(letter, lang, fallback string) (string, error) {
	lang, err := sheetimport.Language(letter, lang, fallback, "term")
	return lang, fromSheetError(err)
}

// rowKind is what a row of the file turned out to be.
type rowKind int

const (
	rowConcept  rowKind = iota
	rowBlank            // nothing in any mapped column: not counted
	rowNoSource         // text, but no source term: skipped and counted
)

// concept builds the concept of one row. The source term is approved; the
// status column applies to the target terms, whose notes hold the row's notes
// and example.
func (p sheetPlan) concept(cells []string) (ConceptInput, rowKind) {
	at := func(i int) string {
		if i < 0 || i >= len(cells) {
			return ""
		}
		return strings.TrimSpace(cells[i])
	}
	sources := p.split(at(p.source.index))
	if len(sources) == 0 {
		if p.blank(at) {
			return ConceptInput{}, rowBlank
		}
		return ConceptInput{}, rowNoSource
	}

	status := strings.ToLower(at(p.status))
	if !isValidStatus(status) {
		status = "approved"
	}
	pos := at(p.partOfSpeech)
	notes := at(p.notes)
	if example := at(p.example); example != "" {
		notes = joinNotes(notes, "Example: "+example)
	}

	ci := ConceptInput{Definition: at(p.definition), Domain: at(p.domain)}
	for _, text := range sources {
		ci.Terms = append(ci.Terms, ConceptTermInput{
			Language: p.source.lang, Text: text, Status: "approved", PartOfSpeech: pos,
		})
	}
	for _, t := range p.targets {
		for _, text := range p.split(at(t.index)) {
			ci.Terms = append(ci.Terms, ConceptTermInput{
				Language: t.lang, Text: text, Status: status, PartOfSpeech: pos, Notes: notes,
			})
		}
	}
	return ci, rowConcept
}

// blank reports a row with nothing in any mapped column.
func (p sheetPlan) blank(at func(int) string) bool {
	for _, i := range []int{p.partOfSpeech, p.definition, p.example, p.domain, p.notes, p.status} {
		if at(i) != "" {
			return false
		}
	}
	for _, t := range p.targets {
		if at(t.index) != "" {
			return false
		}
	}
	return true
}

// split returns the terms of a term cell: the cell itself, or its parts when
// the mapping has a separator. Empty parts are dropped.
func (p sheetPlan) split(cell string) []string {
	if cell == "" {
		return nil
	}
	if p.sep == "" {
		return []string{cell}
	}
	var out []string
	for part := range strings.SplitSeq(cell, p.sep) {
		if part = strings.TrimSpace(part); part != "" {
			out = append(out, part)
		}
	}
	return out
}

// joinNotes joins the parts of a term's notes the way TBX import does.
func joinNotes(parts ...string) string {
	var kept []string
	for _, part := range parts {
		if part != "" {
			kept = append(kept, part)
		}
	}
	return strings.Join(kept, "; ")
}

// withSheetRows runs fn on the rows of a mapped import's file. sheet names a
// visible sheet of a workbook; empty is the first. The import writes while it
// reads, so it takes no request place (see sheetimport.WithImportRows). A
// file the user can fix comes back as an ImportError.
func withSheetRows(ctx context.Context, format string, content []byte, sheet string, fn func(rows iter.Seq2[[]string, error]) error) error {
	return fromSheetError(sheetimport.WithImportRows(ctx, format, content, sheet, "term import", fn))
}

// ImportSheet imports a workbook or CSV into base by mapping: one concept per
// row, a term per filled term column. Rows are written in batches as they are
// read. A row without a source term is skipped and counted; an empty row is
// not. A mapping or file the user can fix is an ImportError. A file that
// turns unreadable after concepts were written is a result with a Warning.
func (s *Service) ImportSheet(ctx context.Context, base db.TermBasis, userID int64, format string, content []byte, m SheetMapping) (ImportResult, error) {
	plan, err := m.plan(base)
	if err != nil {
		return ImportResult{}, err
	}
	var res ImportResult
	err = withSheetRows(ctx, format, content, m.Sheet, func(rows iter.Seq2[[]string, error]) error {
		res, err = s.importRows(ctx, base, userID, plan, rows)
		return err
	})
	if err != nil {
		return ImportResult{}, err
	}
	if res.Imported == 0 && res.Skipped == 0 {
		return ImportResult{}, importErrorf("The file has no rows to import.")
	}
	return res, nil
}

// importRows writes the concepts of rows. The header row is the first row the
// source could read, as in the preview. A source that fails part way ends the
// import: with concepts written, the result counts them and says so in its
// Warning; with none, it is an ImportError.
func (s *Service) importRows(ctx context.Context, base db.TermBasis, userID int64, plan sheetPlan, rows iter.Seq2[[]string, error]) (ImportResult, error) {
	batch := s.newConceptBatcher(ctx, base, userID, "termbase-import-sheet-row-skipped")
	skipped, rowNum, readable := 0, 0, 0
	var failed error
	for cells, err := range rows {
		rowNum++
		if errors.Is(err, sheetimport.ErrUnreadableRow) {
			skipped++
			continue
		}
		if err == nil {
			err = ctx.Err()
		}
		if err != nil {
			failed = err
			break
		}
		readable++
		if readable == 1 && plan.header {
			continue
		}
		ci, kind := plan.concept(cells)
		switch kind {
		case rowBlank:
		case rowNoSource:
			skipped++
		default:
			batch.add(ci)
		}
	}
	// A caller that went away: writing the pending batch would fail concept
	// by concept, so stop here.
	if err := ctx.Err(); err != nil {
		return ImportResult{}, err
	}
	batch.flush()
	s.syncBaseLanguages(ctx, base.ID)

	res := ImportResult{Imported: batch.imported, Terms: batch.terms, Skipped: skipped + batch.skipped}
	if failed == nil {
		return res, nil
	}
	logging.Warn(ctx, failed, "term import stopped at an unreadable row", "termbase-import-sheet-read-failed",
		logging.TermbaseID(base.ID))
	if res.Imported == 0 {
		return ImportResult{}, importErrorf("The file could not be read.")
	}
	res.Warning = fmt.Sprintf("The file could not be read after row %d. The rows before it were imported.", rowNum-1)
	return res, nil
}
