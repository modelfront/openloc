package editor

import (
	"slices"
	"testing"

	db "openloc/internal/database/sqlcgen"
)

func indexOf(sources ...string) Index {
	return indexIn("en", sources...)
}

func TestBuildIndex_MarksRepetitions(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sources []string
		want    []int8
	}{
		{"none", nil, []int8{}},
		{"every source unique", []string{"a", "b", "c"}, []int8{0, 0, 0}},
		{"first occurrence is the source, later ones repeat", []string{"Hello", "World", "Hello", "World", "Hello"}, []int8{1, 1, 2, 2, 2}},
		{"document order decides the source", []string{"x", "y", "x"}, []int8{1, 0, 2}},
		{"case differences are distinct", []string{"Hello", "hello"}, []int8{0, 0}},
		{"whitespace differences are distinct", []string{"Hello", "Hello ", " Hello"}, []int8{0, 0, 0}},
		{"tag-only segments (no source text) never repeat", []string{"", "", "a"}, []int8{0, 0, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := indexOf(tc.sources...).Repetition; !slices.Equal(got, tc.want) {
				t.Errorf("repetition = %v, want %v", got, tc.want)
			}
		})
	}
}

// Stats count only the later occurrences: words split on whitespace,
// characters in UTF-16 code units, as the leverage bar counts them.
func TestBuildIndex_RepetitionStats(t *testing.T) {
	for _, tc := range []struct {
		name    string
		sources []string
		want    RepetitionStats
	}{
		{"unique", []string{"a b", "c"}, RepetitionStats{}},
		{"later occurrences only", []string{"Hello world", "Hello world", "Hello world"}, RepetitionStats{Segments: 2, Words: 4, Characters: 22}},
		{"several repeated sources", []string{"one", "two words", "one", "two words"}, RepetitionStats{Segments: 2, Words: 3, Characters: 12}},
		{"tag-only sources", []string{"", ""}, RepetitionStats{}},
		{"whitespace only", []string{"   ", "   "}, RepetitionStats{Segments: 1, Characters: 3}},
		{"runs of whitespace", []string{"a  \t b", "a  \t b"}, RepetitionStats{Segments: 1, Words: 2, Characters: 6}},
		{"characters beyond the BMP count twice", []string{"😀", "😀"}, RepetitionStats{Segments: 1, Words: 1, Characters: 2}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := indexOf(tc.sources...).RepetitionStats; got != tc.want {
				t.Errorf("stats = %+v, want %+v", got, tc.want)
			}
		})
	}
}

func TestRefKeys_DecodesDedupesAndSorts(t *testing.T) {
	got := refKeys([]string{
		`See <ph id="1" ref_key="b&amp;c">x</ph> and <ph id="2" ref_key="a">y</ph>`,
		`Again <ph id="1" ref_key="a">y</ph>`,
		`Text that mentions ref_key="not-a-tag" outside any tag`,
	})
	if want := []string{"a", "b&c"}; !slices.Equal(got, want) {
		t.Errorf("refKeys = %q, want %q", got, want)
	}
}

// The editor offers a join before the next piece of a split, before the
// next sentence of the same block in a format whose sentences join, and
// before the next row of a Word or PDF file, whose paragraphs may join.
func TestBuildIndex_JoinsNext(t *testing.T) {
	rows := func(format db.FileFormat, keys ...string) []db.ListEditorIndexRow {
		out := make([]db.ListEditorIndexRow, len(keys))
		for i, k := range keys {
			out[i] = db.ListEditorIndexRow{Position: int32(i), UnitKey: k, FileFormat: format}
		}
		return out
	}
	cases := []struct {
		name string
		rows []db.ListEditorIndexRow
		want []bool
	}{
		{"sentences of a line", rows(db.FileFormatTxt, "line:1#1", "line:1#2-3", "line:1#4", "line:2"), []bool{true, true, false, false}},
		{"mrk sentences of a trans-unit", rows(db.FileFormatXliff, "a1:1", "a1:2~3", "a2"), []bool{true, false, false}},
		{"PO plural forms", rows(db.FileFormatPo, "x#0", "x#1"), []bool{false, false}},
		{"TXT lines", rows(db.FileFormatTxt, "line:1", "line:2"), []bool{false, false}},
		{"Word paragraphs", rows(db.FileFormatDocx, "para:0", "para:1#1", "para:1#2", "para:1..para:2"), []bool{true, true, true, false}},
		{"PDF blocks", rows(db.FileFormatPdf, "page:0:block:0", "page:1:block:0"), []bool{true, false}},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := buildIndex(c.rows, "en", "en").JoinsNext; !slices.Equal(got, c.want) {
				t.Errorf("joins next = %v, want %v", got, c.want)
			}
		})
	}
	// Only a join of two paragraphs is marked as one.
	docx := buildIndex(rows(db.FileFormatDocx, "para:0", "para:1#1", "para:1#2", "para:2"), "en", "en")
	if want := []bool{true, false, true, false}; !slices.Equal(docx.JoinsNextParagraph, want) {
		t.Errorf("joins next paragraph = %v, want %v", docx.JoinsNextParagraph, want)
	}
	pieces := rows(db.FileFormatPo, "x", "x@9")
	pieces[1].Position = 0
	if got := buildIndex(pieces, "en", "en").JoinsNext; !got[0] {
		t.Errorf("pieces of a split: joins next = %v", got)
	}
}

func indexIn(lang string, sources ...string) Index {
	rows := make([]db.ListEditorIndexRow, len(sources))
	for i, s := range sources {
		rows[i] = db.ListEditorIndexRow{SegmentID: int64(i + 1), Position: int32(i), SourceText: s}
	}
	return buildIndex(rows, lang, "en")
}

func TestBuildIndex_RanksSourcesAlphabetically(t *testing.T) {
	for _, tc := range []struct {
		name    string
		lang    string
		sources []string
		want    []int32
	}{
		{"none", "en", nil, []int32{}},
		{"plain letters", "en", []string{"cherry", "apple", "banana"}, []int32{2, 0, 1}},
		// A byte order puts every capital before every small letter.
		{"case does not split the alphabet", "en", []string{"banana", "Apple", "cherry"}, []int32{1, 0, 2}},
		// A byte order puts Ä after Z.
		{"an umlaut sorts with its letter in German", "de", []string{"Zebra", "Äpfel", "Apfel", "Birne"}, []int32{3, 1, 0, 2}},
		// Swedish puts Ä after Z.
		{"the language's own alphabet decides", "sv", []string{"Zebra", "Äpple", "Apple"}, []int32{1, 2, 0}},
		{"equal sources share a rank", "en", []string{"b", "a", "b"}, []int32{1, 0, 1}},
		{"an unknown language falls back to the root order", "not a tag", []string{"b", "a"}, []int32{1, 0}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := indexIn(tc.lang, tc.sources...).SourceRanks; !slices.Equal(got, tc.want) {
				t.Errorf("ranks = %v, want %v", got, tc.want)
			}
		})
	}
}

// The target ranks follow the target language's alphabet, and a row
// without a translation text sorts apart from every ranked one.
func TestBuildIndex_RanksTargetsInTheTargetLanguage(t *testing.T) {
	targetsIn := func(lang string, targets ...string) []int32 {
		rows := make([]db.ListEditorIndexRow, len(targets))
		for i, tt := range targets {
			rows[i] = db.ListEditorIndexRow{SegmentID: int64(i + 1), Position: int32(i), SourceText: "same", TargetText: tt}
		}
		return buildIndex(rows, "en", lang).TargetRanks
	}
	for _, tc := range []struct {
		name    string
		lang    string
		targets []string
		want    []int32
	}{
		{"plain letters", "de", []string{"Kirsche", "Apfel", "Birne"}, []int32{2, 0, 1}},
		{"an umlaut sorts with its letter in German", "de", []string{"Zebra", "Äpfel", "Birne"}, []int32{2, 0, 1}},
		{"Swedish puts Ä after Z", "sv", []string{"Zebra", "Äpple", "Apple"}, []int32{1, 2, 0}},
		{"equal targets share a rank", "de", []string{"b", "a", "b"}, []int32{1, 0, 1}},
		{"no text is -1", "de", []string{"b", "", "a"}, []int32{2, -1, 1}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := targetsIn(tc.lang, tc.targets...); !slices.Equal(got, tc.want) {
				t.Errorf("ranks = %v, want %v", got, tc.want)
			}
		})
	}
}

func TestBuildIndex_CountsSourceCharacters(t *testing.T) {
	// "日本語" has no spaces, so a word count would call it one word; 😀 is
	// two UTF-16 code units, as the leverage bar counts it.
	got := indexIn("en", "Hello world", "日本語", "😀", "").SourceLengths
	if want := []int32{11, 3, 2, 0}; !slices.Equal(got, want) {
		t.Errorf("lengths = %v, want %v", got, want)
	}
}

func TestBuildIndex_CopiesHasNotes(t *testing.T) {
	rows := []db.ListEditorIndexRow{{SourceText: "a", HasNotes: true}, {SourceText: "b"}, {SourceText: "c", HasNotes: true}}
	if got, want := buildIndex(rows, "en", "en").HasNotes, []bool{true, false, true}; !slices.Equal(got, want) {
		t.Errorf("has notes = %v, want %v", got, want)
	}
}
