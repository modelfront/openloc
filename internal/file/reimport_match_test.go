package file

import (
	"errors"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/parser"
)

func sourceRows(keySource ...string) []db.ListTranslationsByFileForReimportRow {
	rows := make([]db.ListTranslationsByFileForReimportRow, 0, len(keySource)/2)
	for i := 0; i < len(keySource); i += 2 {
		key := keySource[i]
		rows = append(rows, db.ListTranslationsByFileForReimportRow{SegmentKey: &key, SourceText: keySource[i+1]})
	}
	return rows
}

func sourceSegments(keySource ...string) []parser.Segment {
	segs := make([]parser.Segment, 0, len(keySource)/2)
	for i := 0; i < len(keySource); i += 2 {
		segs = append(segs, parser.Segment{Key: keySource[i], Text: keySource[i+1]})
	}
	return segs
}

func TestCheckReimportMatchesFile(t *testing.T) {
	rows := sourceRows("a", "One", "b", "Two", "c", "Three", "d", "Four")
	cases := []struct {
		name     string
		incoming []parser.Segment
		want     *FileMismatchError // nil: the file passes
	}{
		{"every source matches", sourceSegments("a", "One", "b", "Two", "c", "Three", "d", "Four"), nil},
		{"whitespace is no difference", sourceSegments("a", " One ", "b", "Two\n", "c", "Three", "d", "Four"), nil},
		{"half differ: a few edited sources pass", sourceSegments("a", "1", "b", "2", "c", "Three", "d", "Four"), nil},
		{"most differ: another file", sourceSegments("a", "1", "b", "2", "c", "3", "d", "Four"), &FileMismatchError{Matched: 4, SourceDiffers: 3}},
		{"only the matched units count", sourceSegments("a", "One", "x", "Other", "y", "Other"), nil},
		{"no unit matches", sourceSegments("x", "One", "y", "Two"), &FileMismatchError{Matched: 0}},
		{"an empty file matches nothing", nil, &FileMismatchError{Matched: 0}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			err := checkReimportMatchesFile(rows, c.incoming)
			if c.want == nil {
				if err != nil {
					t.Fatalf("want no error, got %v", err)
				}
				return
			}
			var got *FileMismatchError
			if !errors.As(err, &got) {
				t.Fatalf("want *FileMismatchError, got %v", err)
			}
			if *got != *c.want {
				t.Errorf("got %+v, want %+v", *got, *c.want)
			}
		})
	}
}

// A stored line break ("\n") is an empty <x ctype="lb"/> in the export, so
// the file's source joins the words around it.
func TestCheckReimportMatchesFile_LineBreakComesBackAsNothing(t *testing.T) {
	rows := sourceRows("a", "Quarterly\nResults", "b", "One\ntwo\nthree.")
	incoming := sourceSegments("a", "QuarterlyResults", "b", "Onetwothree.")
	if err := checkReimportMatchesFile(rows, incoming); err != nil {
		t.Fatalf("a task's own export was refused: %v", err)
	}
}
