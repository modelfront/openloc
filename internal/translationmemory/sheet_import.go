package translationmemory

import (
	"context"
	"errors"
	"fmt"
	"iter"
	"log/slog"
	"os"
	"strconv"
	"strings"

	"openloc/internal/sheetimport"
	"openloc/internal/tmx"
)

// MaxSheetImportSize caps an Excel (.xlsx) or CSV import, on every surface:
// the file is read whole into memory, twice (to count its units, then to
// import them). A variable so a test can lower it.
var MaxSheetImportSize int64 = 50 << 20

// maxSheetTargets caps the target columns of a mapping: the units of a row
// are built at once, and the preview shows no more columns than this.
const maxSheetTargets = sheetimport.PreviewColumns

// What a column of a sheet holds.
const (
	SheetFieldSource = "source"
	SheetFieldTarget = "target"
)

// SheetMapping says how to read a workbook or CSV into a TM: one row per
// source text, one column per language. Columns it does not name are not
// read.
type SheetMapping struct {
	// Sheet is the workbook sheet to read; empty for the first visible one.
	// A CSV has no sheets.
	Sheet string `json:"sheet,omitempty"`
	// HeaderRow: the first row names the columns and is not imported.
	HeaderRow bool `json:"header_row"`
	// Columns: exactly one SheetFieldSource and one or more SheetFieldTarget,
	// each with its language.
	Columns []sheetimport.ColumnMapping `json:"columns"`
}

// sheetColumn is a text column of a sheetPlan.
type sheetColumn struct {
	index  int
	letter string
	lang   string
}

// sheetPlan is a validated SheetMapping.
type sheetPlan struct {
	sheet   string
	header  bool
	source  sheetColumn
	targets []sheetColumn
}

// fromSheetError turns a file or mapping the user can fix, as the shared
// sheet reader reports it, into a ValidationError.
func fromSheetError(err error) error {
	var serr sheetimport.Error
	if errors.As(err, &serr) {
		return ValidationError{Msg: serr.Msg}
	}
	return err
}

// plan validates m. Every refusal is a ValidationError that names what to
// change; it quotes the mapping, never the file. As in a TMX or XLIFF
// import, the TM does not have to declare the language pair; a target in the
// source language is refused.
func (m SheetMapping) plan() (sheetPlan, error) {
	p := sheetPlan{sheet: m.Sheet, header: m.HeaderRow, source: sheetColumn{index: -1}}
	if len(m.Columns) == 0 {
		return p, invalid("The mapping has no columns. Map one column as the source and at least one as a target.")
	}
	seen := map[int]bool{}
	for _, c := range m.Columns {
		index, letter, err := sheetimport.ColumnIndex(c.Column, seen)
		if err != nil {
			return p, fromSheetError(err)
		}
		if c.Field != SheetFieldSource && c.Field != SheetFieldTarget {
			return p, invalid("Column %s: %q is not a field. Use %s or %s.", letter, c.Field, SheetFieldSource, SheetFieldTarget)
		}
		lang, err := sheetimport.Language(letter, c.Language, "", "text")
		if err != nil {
			return p, fromSheetError(err)
		}
		col := sheetColumn{index: index, letter: letter, lang: lang}
		if c.Field == SheetFieldTarget {
			p.targets = append(p.targets, col)
			continue
		}
		if p.source.index >= 0 {
			return p, invalid("Map exactly one column as the source.")
		}
		p.source = col
	}
	if p.source.index < 0 {
		return p, invalid("Map exactly one column as the source.")
	}
	if len(p.targets) == 0 {
		return p, invalid("Map at least one column as a target.")
	}
	if len(p.targets) > maxSheetTargets {
		return p, invalid("Map at most %d columns as targets.", maxSheetTargets)
	}
	for _, t := range p.targets {
		if t.lang == p.source.lang {
			return p, invalid("Column %s: the target language is the same as the source language.", t.letter)
		}
	}
	return p, nil
}

// sheetRow is one row of a sheet as the import reads it: its number in the
// file, from 1, and its cells; unreadable marks a row the source could not
// read.
type sheetRow struct {
	num        int
	cells      []string
	unreadable bool
}

// rows yields the rows to import: every row but a header row and the rows
// with no text in any mapped column. A row source that fails ends it with
// the error.
func (p sheetPlan) rows(src iter.Seq2[[]string, error]) iter.Seq2[sheetRow, error] {
	return func(yield func(sheetRow, error) bool) {
		num, readable := 0, 0
		for cells, err := range src {
			num++
			if errors.Is(err, sheetimport.ErrUnreadableRow) {
				if !yield(sheetRow{num: num, unreadable: true}, nil) {
					return
				}
				continue
			}
			if err != nil {
				yield(sheetRow{}, err)
				return
			}
			readable++
			if readable == 1 && p.header || p.blank(cells) {
				continue
			}
			if !yield(sheetRow{num: num, cells: cells}, nil) {
				return
			}
		}
	}
}

func cellText(cells []string, i int) string {
	if i < 0 || i >= len(cells) {
		return ""
	}
	return strings.TrimSpace(cells[i])
}

// blank reports a row with nothing in any mapped column.
func (p sheetPlan) blank(cells []string) bool {
	if cellText(cells, p.source.index) != "" {
		return false
	}
	for _, t := range p.targets {
		if cellText(cells, t.index) != "" {
			return false
		}
	}
	return true
}

// units are the units of a row, one per target column, each named by its
// target cell ("C12"). A unit without a source text, or without a target
// text, is ruled out for that reason; an unreadable row is one unit ruled
// out as unreadable.
func (p sheetPlan) units(row sheetRow, author string) []importUnit {
	pos := int32(row.num)
	if row.unreadable {
		return []importUnit{{id: "row " + strconv.Itoa(row.num), pos: pos, skip: SkipUnreadable}}
	}
	source := cellText(row.cells, p.source.index)
	out := make([]importUnit, len(p.targets))
	for i, t := range p.targets {
		u := importUnit{
			Entry: tmx.Entry{
				SourceLang: p.source.lang, TargetLang: t.lang,
				SourceText: source, TargetText: cellText(row.cells, t.index),
				Creator: author, ChangeUser: author,
			},
			id:  t.letter + strconv.Itoa(row.num),
			pos: pos,
		}
		switch {
		case source == "":
			u.skip = SkipNoSource
		case u.TargetText == "":
			u.skip = SkipNoTranslation
		}
		out[i] = u
	}
	return out
}

// sheetFile reads a spooled workbook or CSV by its plan. Each batch touches
// the file, so the spool sweep leaves a running import's file alone. Its
// entries carry author as creator and editor, and the import time as dates.
type sheetFile struct {
	path, format string
	plan         sheetPlan
	author       string
}

// rowReader reads a file's rows: sheetimport.WithRows inside a request,
// sheetimport.WithImportRows in the background import.
type rowReader func(ctx context.Context, format string, content []byte, sheet, op string, fn func(iter.Seq2[[]string, error]) error) error

// read runs fn on the rows to import, read by withRows.
func (f sheetFile) read(ctx context.Context, withRows rowReader, fn func(iter.Seq2[sheetRow, error]) error) error {
	content, err := os.ReadFile(f.path)
	if err != nil {
		return errors.Join(errSourceUnreadable, err)
	}
	return withRows(ctx, f.format, content, f.plan.sheet, "TM import",
		func(rows iter.Seq2[[]string, error]) error { return fn(f.plan.rows(rows)) })
}

func (f sheetFile) count(ctx context.Context) (int, error) {
	n := 0
	err := f.read(ctx, sheetimport.WithImportRows, func(rows iter.Seq2[sheetRow, error]) error {
		for row, err := range rows {
			if err != nil {
				return err
			}
			if row.unreadable {
				n++
			} else {
				n += len(f.plan.targets)
			}
		}
		return nil
	})
	return n, err
}

func (sheetFile) left() []skippedUnit { return nil }

func (f sheetFile) units(ctx context.Context, size int, emit func([]importUnit) error, attrs []slog.Attr) error {
	return f.read(ctx, sheetimport.WithImportRows, func(rows iter.Seq2[sheetRow, error]) error {
		batch := make([]importUnit, 0, size)
		flush := func() error {
			if len(batch) == 0 {
				return nil
			}
			if err := emit(batch); err != nil {
				return err
			}
			touchSpool(f.path, attrs)
			batch = make([]importUnit, 0, size)
			return nil
		}
		for row, err := range rows {
			if err != nil {
				return err
			}
			batch = append(batch, f.plan.units(row, f.author)...)
			if len(batch) >= size {
				if err := flush(); err != nil {
					return err
				}
			}
		}
		return flush()
	})
}

func (f sheetFile) release(ctx context.Context, s *Service) { s.removeSpool(ctx, f.path) }

// openSheetImport checks a spooled workbook or CSV against its mapping
// before the import starts: the size, the mapping, and that the sheet can be
// read. The entries name userID's label as their author. A file or mapping
// the user can fix is a ValidationError.
func (s *Service) openSheetImport(ctx context.Context, path, fileName string, m SheetMapping, author string) (sheetFile, error) {
	format, ok := sheetimport.Format(fileName)
	if !ok {
		return sheetFile{}, invalid("Only .xlsx and .csv files can be imported with a column mapping.")
	}
	info, err := os.Stat(path)
	if err != nil {
		return sheetFile{}, fmt.Errorf("stat spool file: %w", err)
	}
	if info.Size() > MaxSheetImportSize {
		return sheetFile{}, invalid("Excel and CSV files can be up to %d MB.", MaxSheetImportSize>>20)
	}
	plan, err := m.plan()
	if err != nil {
		return sheetFile{}, err
	}
	f := sheetFile{path: path, format: format, plan: plan, author: author}
	// Reads up to the first row to import; the import reads the rest.
	err = f.read(ctx, sheetimport.WithRows, func(rows iter.Seq2[sheetRow, error]) error {
		for _, err := range rows {
			if err != nil {
				return err
			}
			return errFirstEntry
		}
		return nil
	})
	switch {
	case errors.Is(err, errFirstEntry):
		return f, nil
	case err != nil:
		return sheetFile{}, fromSheetError(err)
	}
	return sheetFile{}, invalid("The file has no rows to import.")
}
