package wordseg

import (
	"bytes"
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
	"unicode/utf8"
)

// testdata/boundaries.json is shared with vitest (web/src/lib/word-boundary.test.ts):
// both sides must fold, match and cut long text into chunks exactly as it
// says. Its offsets are code points of the original text; Go works in bytes.
type boundaryFixture struct {
	About string `json:"about"`
	Fold  []struct {
		ID  string `json:"id"`
		In  string `json:"in"`
		Out string `json:"out"`
	} `json:"fold"`
	Match []struct {
		ID     string   `json:"id"`
		Text   string   `json:"text"`
		Term   string   `json:"term"`
		Ranges [][2]int `json:"ranges"`
	} `json:"match"`
	// Chunk: the text is the parts joined, each string repeated n times; End
	// is where the first chunk ends, in code points.
	Chunk []struct {
		ID    string             `json:"id"`
		Parts []chunkFixturePart `json:"parts"`
		End   int                `json:"end"`
	} `json:"chunk"`
	// Long: a text past one chunk, Unit repeated N times, holds Count
	// whole-word occurrences of Term.
	Long []struct {
		ID    string `json:"id"`
		Unit  string `json:"unit"`
		N     int    `json:"n"`
		Term  string `json:"term"`
		Count int    `json:"count"`
	} `json:"long"`
}

// chunkFixturePart is a [string, n] pair.
type chunkFixturePart struct {
	Text string
	N    int
}

func (p *chunkFixturePart) UnmarshalJSON(raw []byte) error {
	return json.Unmarshal(raw, &[]any{&p.Text, &p.N})
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, v); err != nil {
		t.Fatalf("%s: %v", path, err)
	}
}

// loadBoundaryFixture reads boundaries.json strictly: a group or a field this
// side does not run fails the test.
func loadBoundaryFixture(t *testing.T) boundaryFixture {
	t.Helper()
	raw, err := os.ReadFile("testdata/boundaries.json")
	if err != nil {
		t.Fatal(err)
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	var f boundaryFixture
	if err := dec.Decode(&f); err != nil {
		t.Fatalf("boundaries.json: %v", err)
	}
	if len(f.Fold) == 0 || len(f.Match) == 0 || len(f.Chunk) == 0 || len(f.Long) == 0 {
		t.Fatalf("boundaries.json has %d fold, %d match, %d chunk and %d long cases",
			len(f.Fold), len(f.Match), len(f.Chunk), len(f.Long))
	}
	return f
}

// codePoints turns byte ranges of text into code-point ranges.
func codePoints(text string, rs []Range) [][2]int {
	out := make([][2]int, 0, len(rs))
	for _, r := range rs {
		out = append(out, [2]int{utf8.RuneCountInString(text[:r.Start]), utf8.RuneCountInString(text[:r.End])})
	}
	return out
}

func TestFixture_Fold(t *testing.T) {
	for _, c := range loadBoundaryFixture(t).Fold {
		t.Run(c.ID, func(t *testing.T) {
			if got := Fold(c.In).Text; got != c.Out {
				t.Errorf("Fold(%q) = %q (%+q), want %q (%+q)", c.In, got, got, c.Out, c.Out)
			}
		})
	}
}

func TestFixture_Match(t *testing.T) {
	for _, c := range loadBoundaryFixture(t).Match {
		t.Run(c.ID, func(t *testing.T) {
			want := c.Ranges
			if want == nil {
				want = [][2]int{}
			}
			if got := codePoints(c.Text, FindWholeWords(t.Context(), c.Text, c.Term)); !slices.Equal(got, want) {
				t.Errorf("FindWholeWords(t.Context(), %q, %q) = %v, want %v", c.Text, c.Term, got, want)
			}
			if got := CountWordOccurrences(t.Context(), c.Text, c.Term); got != len(want) {
				t.Errorf("CountWordOccurrences(t.Context(), %q, %q) = %d, want %d", c.Text, c.Term, got, len(want))
			}
			keyed := [][2]int{}
			for _, m := range Prepare(t.Context(), c.Text).FindKeys(NewKeys([]string{c.Term})) {
				keyed = append(keyed, codePoints(c.Text, []Range{m.Range})...)
			}
			if !slices.Equal(keyed, want) {
				t.Errorf("FindKeys(%q) in %q = %v, want %v", c.Term, c.Text, keyed, want)
			}
		})
	}
}

func TestFixture_Chunk(t *testing.T) {
	for _, c := range loadBoundaryFixture(t).Chunk {
		t.Run(c.ID, func(t *testing.T) {
			var b strings.Builder
			for _, p := range c.Parts {
				b.WriteString(strings.Repeat(p.Text, p.N))
			}
			text := b.String()
			if got := utf8.RuneCountInString(text[:chunkEnd(text, 0)]); got != c.End {
				t.Errorf("the first chunk ends at code point %d, want %d", got, c.End)
			}
		})
	}
}

func TestFixture_Long(t *testing.T) {
	for _, c := range loadBoundaryFixture(t).Long {
		t.Run(c.ID, func(t *testing.T) {
			text := strings.Repeat(c.Unit, c.N)
			if end := chunkEnd(text, 0); end == len(text) {
				t.Fatalf("the text fits one chunk (%d bytes): the case tests nothing", len(text))
			}
			if got := CountWordOccurrences(t.Context(), text, c.Term); got != c.Count {
				t.Errorf("CountWordOccurrences(t.Context(), %d × %q, %q) = %d, want %d", c.N, c.Unit, c.Term, got, c.Count)
			}
		})
	}
}
