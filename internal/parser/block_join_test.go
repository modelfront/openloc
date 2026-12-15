package parser

import (
	"errors"
	"maps"
	"slices"
	"testing"
)

// paragraphs is an inner parser of blocks that say where they sit, standing
// in for the DOCX sidecar: Reconstruct records what export sends it.
type paragraphs struct {
	segs   []Segment
	gotT   *map[string]string
	gotJ   *[]BlockJoin
	writes *int
}

func (p paragraphs) Parse([]byte) ([]Segment, error) { return slices.Clone(p.segs), nil }

func (p paragraphs) Reconstruct(_ []byte, t map[string]string) ([]byte, error) {
	*p.gotT, *p.writes = maps.Clone(t), *p.writes+1
	return nil, nil
}

func (p paragraphs) reconstructBlocks(_ []byte, t map[string]string, j []BlockJoin) ([]byte, error) {
	*p.gotT, *p.gotJ = maps.Clone(t), j
	return nil, nil
}

func para(key, text, rich, container, style, prev string) Segment {
	return Segment{Key: key, Text: text, RichText: rich, Block: &BlockInfo{Container: container, Style: style, Prev: prev}}
}

func newParagraphs(segs ...Segment) (sentenceSegmenter, *map[string]string, *[]BlockJoin) {
	t, j, n := map[string]string{}, []BlockJoin{}, 0
	return sentenceSegmenter{inner: paragraphs{segs: segs, gotT: &t, gotJ: &j, writes: &n}, richExport: true}, &t, &j
}

func fileSentences(t *testing.T, s sentenceSegmenter) FileSentences {
	t.Helper()
	fs, err := s.FileSentences(nil)
	if err != nil {
		t.Fatal(err)
	}
	return fs
}

// The OCR case: "This is" / "another" / "test." are three paragraphs of one
// sentence. The range key names the first and last sentence; export writes
// the translation into the first paragraph and removes the other two.
func TestBlockJoin_WholeParagraphs(t *testing.T) {
	s, gotT, gotJ := newParagraphs(
		para("para:0", "Report", "", "body", "Heading1", ""),
		para("para:1", "This is", "", "body", "Normal", "para:0"),
		para("para:2", "another", "", "body", "Normal", "para:1"),
		para("para:3", "test.", "", "body", "Normal", "para:2"),
	)
	fs := fileSentences(t, s)
	i, _, ok := fs.Locate("para:1")
	_, j, ok2 := fs.Locate("para:3")
	if !ok || !ok2 || i != 1 || j != 3 {
		t.Fatalf("locate = %d %d %v %v", i, j, ok, ok2)
	}
	r, err := fs.Range(i, j)
	if err != nil {
		t.Fatal(err)
	}
	if r.Key != "para:1..para:3" || r.Text != "This is another test." || r.Rich != "" {
		t.Errorf("range = %+v", r)
	}
	if a, b, ok := fs.Locate(r.Key); !ok || a != 1 || b != 3 {
		t.Errorf("locate range key = %d %d %v", a, b, ok)
	}

	if _, err := s.Reconstruct(nil, map[string]string{"para:0": "Bericht", r.Key: "Das ist ein weiterer Test."}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"para:0": "Bericht", "para:1": "Das ist ein weiterer Test."}; !maps.Equal(*gotT, want) {
		t.Errorf("translations = %v, want %v", *gotT, want)
	}
	want := []BlockJoin{{Into: "para:1", From: []string{"para:2", "para:3"}}}
	if !joinsEqual(*gotJ, want) {
		t.Errorf("joins = %+v, want %+v", *gotJ, want)
	}
}

// A sentence broken at a paragraph end: the last sentence of one paragraph
// joins the first of the next. The two paragraphs become one: the second's
// other sentences follow the join in the first, and the second goes.
func TestBlockJoin_PartialParagraphs(t *testing.T) {
	s, gotT, gotJ := newParagraphs(
		para("para:0", "First one. This is", "", "body", "Normal", ""),
		para("para:1", "another test. Last one.", "", "body", "Normal", "para:0"),
	)
	fs := fileSentences(t, s)
	i, _, _ := fs.Locate("para:0#2")
	_, j, _ := fs.Locate("para:1#1")
	r, err := fs.Range(i, j)
	if err != nil {
		t.Fatal(err)
	}
	if r.Key != "para:0#2..para:1#1" || r.Text != "This is another test." {
		t.Errorf("range = %+v", r)
	}
	if _, err := s.Reconstruct(nil, map[string]string{"para:0#1": "Erster.", r.Key: "Das ist ein Test.", "para:1#2": "Letzter."}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"para:0": "Erster. Das ist ein Test. Letzter."}; !maps.Equal(*gotT, want) {
		t.Errorf("translations = %v, want %v", *gotT, want)
	}
	want := []BlockJoin{{Into: "para:0", From: []string{"para:1"}}}
	if !joinsEqual(*gotJ, want) {
		t.Errorf("joins = %+v, want %+v", *gotJ, want)
	}
}

// The sentences a join leaves of the last paragraph keep their source when
// they have no translation.
func TestBlockJoin_RemainderKeepsItsSource(t *testing.T) {
	s, gotT, _ := newParagraphs(
		para("para:0", "This is", "", "body", "Normal", ""),
		para("para:1", "another test. Last one.", "", "body", "Normal", "para:0"),
	)
	if _, err := s.Reconstruct(nil, map[string]string{"para:0..para:1#1": "Das ist ein Test."}); err != nil {
		t.Fatal(err)
	}
	if want := map[string]string{"para:0": "Das ist ein Test. Last one."}; !maps.Equal(*gotT, want) {
		t.Errorf("translations = %v, want %v", *gotT, want)
	}
}

// Each later paragraph's chips are numbered after the ones before it, and
// export shifts the translation's chips back into that numbering.
func TestBlockJoin_Chips(t *testing.T) {
	s, gotT, _ := newParagraphs(
		para("para:0", "Skip. A one", `Skip. A <g id="1" ctype="italic">one</g>`, "body", "Normal", ""),
		para("para:1", "B two", `B <g id="1" ctype="bold">two</g>`, "body", "Normal", "para:0"),
	)
	fs := fileSentences(t, s)
	r, err := fs.Range(1, 2)
	if err != nil {
		t.Fatal(err)
	}
	wantRich := `A <g id="1" ctype="italic">one</g> B <g id="2" ctype="bold">two</g>`
	if r.Rich != wantRich || !slices.Equal(r.Offsets, []int{0, 1}) {
		t.Errorf("range = %+v, want rich %s and offsets [0 1]", r, wantRich)
	}
	tr := `A <g id="1" ctype="italic">uno</g> B <g id="2" ctype="bold">dos</g>`
	if _, err := s.Reconstruct(nil, map[string]string{r.Key: tr}); err != nil {
		t.Fatal(err)
	}
	if got := (*gotT)["para:0"]; got != "Skip. "+tr {
		t.Errorf("para:0 = %q", got)
	}
}

func TestBlockJoin_Refusals(t *testing.T) {
	s, _, _ := newParagraphs(
		para("para:0", "Title", "", "body", "Heading1", ""),
		para("para:1", "Text", "", "body", "Normal", "para:0"),
		para("para:2", "After a table", "", "body", "Normal", ""),
		para("para:3", "Left cell", "", "table:0:0:0", "Normal", ""),
		para("para:4", "Right cell", "", "table:0:0:1", "Normal", ""),
		// Chained by Prev, same style, but in another container.
		para("para:5", "Other cell", "", "table:0:0:2", "Normal", "para:4"),
	)
	fs := fileSentences(t, s)
	for name, span := range map[string][2]int{
		"heading and text":      {0, 1},
		"something between":     {1, 2},
		"body and table":        {2, 3},
		"two table cells":       {3, 4},
		"another container":     {4, 5},
		"one block is no range": {1, 1},
		"past the end":          {5, 6},
	} {
		if _, err := fs.Range(span[0], span[1]); !errors.Is(err, ErrBlockBoundary) {
			t.Errorf("%s: err = %v, want ErrBlockBoundary", name, err)
		}
	}
}

// A format whose blocks say nothing about where they sit joins none.
func TestBlockJoin_NoBlockInfo(t *testing.T) {
	s, _, _ := newParagraphs(Segment{Key: "line:1", Text: "One"}, Segment{Key: "line:2", Text: "Two"})
	fs := fileSentences(t, s)
	if _, _, ok := fs.Locate("line:1"); ok {
		t.Error("a block with no BlockInfo is listed")
	}
}

func joinsEqual(a, b []BlockJoin) bool {
	return slices.EqualFunc(a, b, func(x, y BlockJoin) bool {
		return x.Into == y.Into && slices.Equal(x.From, y.From)
	})
}

// A range over blocks the file no longer chains (another parser version,
// another style) fails the export instead of dropping its translation.
func TestBlockJoin_UnplacedRangeFailsExport(t *testing.T) {
	s, _, _ := newParagraphs(
		para("para:0", "Title", "", "body", "Heading1", ""),
		para("para:1", "Text", "", "body", "Normal", "para:0"),
		para("para:2", "More", "", "body", "Normal", "para:1"),
		para("para:3", "End", "", "body", "Normal", "para:2"),
	)
	for name, translations := range map[string]map[string]string{
		"blocks of two styles":      {"para:0..para:1": "Titel Text"},
		"a block the file lacks":    {"para:1..para:9": "Text"},
		"two ranges over one block": {"para:1..para:2": "A", "para:2..para:3": "B"},
	} {
		_, err := s.Reconstruct(nil, translations)
		if !errors.Is(err, errUnplacedRange) {
			t.Errorf("%s: err = %v, want errUnplacedRange", name, err)
		}
	}
}

// Two joins that share a paragraph (the end of A with the start of B, the
// end of B with C) make one paragraph of all three; each block's chips are
// numbered after the blocks before it in that paragraph.
func TestBlockJoin_ChainedRangesMakeOneParagraph(t *testing.T) {
	s, gotT, gotJ := newParagraphs(
		para("para:0", "A one", `A <g id="1" ctype="bold">one</g>`, "body", "Normal", ""),
		para("para:1", "B two. B three", `B <g id="1" ctype="bold">two</g>. B <g id="2" ctype="italic">three</g>`, "body", "Normal", "para:0"),
		para("para:2", "C four", "", "body", "Normal", "para:1"),
	)
	tr := map[string]string{
		"para:0..para:1#1": `A <g id="1" ctype="bold">eins</g> B <g id="2" ctype="bold">zwei</g>.`,
		"para:1#2..para:2": `B <g id="1" ctype="italic">drei</g> C vier`,
	}
	if _, err := s.Reconstruct(nil, tr); err != nil {
		t.Fatal(err)
	}
	// para:0 has one chip and para:1 two: the second range's chip is para:1's
	// chip 2, so chip 3 of the paragraph.
	want := `A <g id="1" ctype="bold">eins</g> B <g id="2" ctype="bold">zwei</g>. B <g id="3" ctype="italic">drei</g> C vier`
	if got := (*gotT)["para:0"]; got != want || len(*gotT) != 1 {
		t.Errorf("translations = %v, want para:0 = %s", *gotT, want)
	}
	wantJ := []BlockJoin{{Into: "para:0", From: []string{"para:1", "para:2"}}}
	if !joinsEqual(*gotJ, wantJ) {
		t.Errorf("joins = %+v, want %+v", *gotJ, wantJ)
	}
}

// The sentences a join leaves of the last paragraph follow the translation
// with the separator the join itself uses: none in a script written without
// spaces, none when the translation already ends in one.
func TestBlockJoin_SeparatorBeforeTheRest(t *testing.T) {
	for name, c := range map[string]struct{ joined, rest, want string }{
		"spaced script":       {"Das ist ein Test.", "Letzter.", "Das ist ein Test. Letzter."},
		"unspaced script":     {"これはテストです。", "次の文。", "これはテストです。次の文。"},
		"space already there": {"Das ist ein Test. ", "Letzter.", "Das ist ein Test. Letzter."},
	} {
		s, gotT, _ := newParagraphs(
			para("para:0", "This is", "", "body", "Normal", ""),
			para("para:1", "another test. Last one.", "", "body", "Normal", "para:0"),
		)
		if _, err := s.Reconstruct(nil, map[string]string{"para:0..para:1#1": c.joined, "para:1#2": c.rest}); err != nil {
			t.Fatal(err)
		}
		if got := (*gotT)["para:0"]; got != c.want {
			t.Errorf("%s: para:0 = %q, want %q", name, got, c.want)
		}
	}
}
