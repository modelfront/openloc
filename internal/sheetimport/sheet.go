// Package sheetimport reads the workbooks (.xlsx) and CSV files an import
// takes with a column mapping: the file's rows, a preview of its first rows,
// and a mapping guessed from its headings. The glossary and the translation
// memory imports build on it; what a column means is theirs to say.
package sheetimport

import (
	"bytes"
	"context"
	"encoding/csv"
	"errors"
	"fmt"
	"io"
	"iter"
	"path/filepath"
	"slices"
	"strings"

	"openloc/internal/langcode"
	"openloc/internal/parser"
)

// The formats a mapped import reads.
const (
	FormatXLSX = "xlsx"
	FormatCSV  = "csv"
)

// Format tells the format of a mapped import from the file name.
func Format(filename string) (format string, ok bool) {
	switch strings.ToLower(filepath.Ext(filename)) {
	case ".xlsx":
		return FormatXLSX, true
	case ".csv":
		return FormatCSV, true
	}
	return "", false
}

// Error is a file or mapping the user can fix; Msg says what to change.
type Error struct{ Msg string }

func (e Error) Error() string { return e.Msg }

// Errorf builds an Error.
func Errorf(format string, args ...any) error {
	return Error{Msg: fmt.Sprintf(format, args...)}
}

// ColumnMapping is one column of a mapping.
type ColumnMapping struct {
	// Column is the column letter: "A", "B", ... "AA".
	Column string `json:"column"`
	// Field is what the column holds, in the importing feature's own terms.
	Field string `json:"field"`
	// Language is the language of a text column.
	Language string `json:"language,omitempty"`
}

// ColumnIndex reads the letter of a mapped column into its 0-based index and
// its upper-case letter. seen holds the indexes mapped so far; a column
// mapped twice is an Error.
func ColumnIndex(column string, seen map[int]bool) (index int, letter string, err error) {
	letter = strings.ToUpper(strings.TrimSpace(column))
	n, ok := parser.XLSXColumnNumber(letter)
	if !ok {
		return 0, "", Errorf("%q is not a column letter such as A or AB.", column)
	}
	if seen[n-1] {
		return 0, "", Errorf("Column %s is mapped twice.", letter)
	}
	seen[n-1] = true
	return n - 1, letter, nil
}

// Letter is the column letter of a 0-based index.
func Letter(index int) string {
	letter, _ := parser.XLSXColumnLetter(index + 1)
	return letter
}

// Language normalizes the language of a text column; fallback stands in for
// an empty one. what names the column's text in a message ("term").
func Language(letter, lang, fallback, what string) (string, error) {
	lang = strings.TrimSpace(lang)
	if lang == "" {
		lang = fallback
	}
	if lang == "" {
		return "", Errorf("Column %s: choose the language of the %s.", letter, what)
	}
	if !langcode.Known(lang) {
		return "", Errorf("Column %s: %q is not a language code.", letter, lang)
	}
	return langcode.Normalize(lang), nil
}

// ErrUnreadableRow marks a row a source could not read; an import skips it
// and goes on. Any other error from a row source ends the import.
var ErrUnreadableRow = errors.New("unreadable row")

// CSVRows yields the records of a CSV. A UTF-8 byte order mark in front of
// the first one is dropped; a line the reader cannot parse is
// ErrUnreadableRow. A quote that is never closed takes in every line up to
// the end of the file, and each of those lines is an ErrUnreadableRow, so
// the count says how much of the file was not read.
func CSVRows(r io.Reader) iter.Seq2[[]string, error] {
	return func(yield func([]string, error) bool) {
		reader := csv.NewReader(r)
		reader.FieldsPerRecord = -1
		reader.TrimLeadingSpace = true
		first := true
		for {
			record, err := reader.Read()
			if err == io.EOF {
				return
			}
			if err != nil {
				for range unreadableLines(err) {
					if !yield(nil, ErrUnreadableRow) {
						return
					}
				}
				continue
			}
			if first && len(record) > 0 {
				record[0] = strings.TrimPrefix(record[0], "\ufeff")
			}
			first = false
			if !yield(record, nil) {
				return
			}
		}
	}
}

// unreadableLines is how many lines a CSV read error spans: one, or every
// line from an unclosed quote to the end of the file.
func unreadableLines(err error) int {
	var perr *csv.ParseError
	if errors.As(err, &perr) && errors.Is(perr.Err, csv.ErrQuote) && perr.Line > perr.StartLine {
		return perr.Line - perr.StartLine + 1
	}
	return 1
}

// WithRows runs fn on the rows of a mapped import's file, inside a
// request: a workbook first takes a request place, and a server too busy to
// give one in time answers parser.ErrBusy. sheet names a visible sheet of a
// workbook; empty is the first. op names the read in the parser's logs. A
// file the user can fix comes back as an Error.
func WithRows(ctx context.Context, format string, content []byte, sheet, op string, fn func(rows iter.Seq2[[]string, error]) error) error {
	return withRows(ctx, true, format, content, sheet, op, fn)
}

// WithImportRows is WithRows for an import that writes while it reads, and so
// would hold a request place too long: it takes none. Like the TMX and XLIFF
// imports, the TM sheet import runs in the background with no limit of its
// own; the glossary import runs inside its request on a file of at most
// 10 MB.
func WithImportRows(ctx context.Context, format string, content []byte, sheet, op string, fn func(rows iter.Seq2[[]string, error]) error) error {
	return withRows(ctx, false, format, content, sheet, op, fn)
}

func withRows(ctx context.Context, limited bool, format string, content []byte, sheet, op string, fn func(rows iter.Seq2[[]string, error]) error) error {
	if format == FormatCSV {
		return fn(CSVRows(bytes.NewReader(content)))
	}
	err := withBook(ctx, limited, content, op, func(b parser.XLSXBook) error {
		sheets, err := b.VisibleSheets()
		if err != nil {
			return err
		}
		if len(sheets) == 0 {
			return Errorf("The workbook has no visible sheet.")
		}
		if sheet == "" {
			sheet = sheets[0]
		} else if !slices.Contains(sheets, sheet) {
			return Errorf("The workbook has no sheet named %q.", sheet)
		}
		return fn(b.Rows(sheet))
	})
	return workbookError(err)
}

// workbookError turns a workbook the user can fix (encrypted, too large, not
// an .xlsx) into an Error with the upload's message for it.
func workbookError(err error) error {
	if err == nil {
		return nil
	}
	if msg, ok := parser.ImportMessage(err); ok {
		return Error{Msg: msg}
	}
	return err
}
