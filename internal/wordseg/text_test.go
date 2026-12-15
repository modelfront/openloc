package wordseg

import (
	"fmt"
	"slices"
	"strings"
	"testing"
)

// An apostrophe glued to a word joins it ("company's" → no bare "s", "don't"
// → no "don"); a standalone symbol or a quoted letter is still a word.
func TestCountWordOccurrences_ApostropheGlue(t *testing.T) {
	cases := []struct {
		haystack, needle string
		want             int
	}{
		{"a company's quality", "s", 0}, // possessive fragment
		{"I don't know", "don", 0},      // contraction fragment
		{"wait 5 s now", "s", 1},        // standalone unit symbol
		{"the 's' key", "s", 1},         // quoted standalone letter
	}
	for _, c := range cases {
		if got := CountWordOccurrences(t.Context(), c.haystack, c.needle); got != c.want {
			t.Errorf("CountWordOccurrences(t.Context(), %q, %q) = %d, want %d", c.haystack, c.needle, got, c.want)
		}
	}
}

// Offsets map back to the original text whatever its characters fold to, and
// a match inside one character's expansion never counts.
func TestFindWholeWords_OffsetsMapBack(t *testing.T) {
	for _, c := range []struct{ text, term, want string }{
		{"Énergie Totale", "totale", "Totale"},
		{"Ｗｉｎｄｏｗｓ ＡＰＩ", "api", "ＡＰＩ"},
		{"Call ℡ now", "tel", "℡"},
		{"İSTANBUL Şehir", "şehir", "Şehir"},
		{"ガラスのｳｨﾝﾄﾞｳ", "ウィンドウ", "ｳｨﾝﾄﾞｳ"},
	} {
		rs := FindWholeWords(t.Context(), c.text, c.term)
		if len(rs) != 1 || c.text[rs[0].Start:rs[0].End] != c.want {
			t.Errorf("FindWholeWords(t.Context(), %q, %q) = %v, want the range of %q", c.text, c.term, rs, c.want)
		}
	}
	// ⑴ folds to "(1)", as many bytes as it has, yet 1 is not a word of it.
	if n := CountWordOccurrences(t.Context(), "Step ⑴ done", "1"); n != 0 {
		t.Errorf("1 inside ⑴: %d occurrences, want 0", n)
	}
}

func TestIsNoSpace(t *testing.T) {
	for _, c := range []struct {
		r    rune
		want bool
	}{
		{'窓', true}, {'あ', true}, {'ア', true}, {'ｱ', true}, {'ー', true}, {'ｰ', true},
		{'ก', true}, {'ກ', true}, {'ក', true}, {'က', true},
		{'가', false}, {'a', false}, {'5', false}, {'。', false}, {'・', false}, {' ', false},
	} {
		if got := IsNoSpace(c.r); got != c.want {
			t.Errorf("IsNoSpace(%q U+%04X) = %v, want %v", c.r, c.r, got, c.want)
		}
	}
}

func TestTokens_TightJointsTouchANoSpaceLetter(t *testing.T) {
	text := "Microsoft Windowsを開く"
	var got []string
	for _, tok := range Tokens(t.Context(), text) {
		got = append(got, fmt.Sprintf("%s/%v", text[tok.Start:tok.End], tok.Tight))
	}
	want := []string{"Microsoft/false", "Windows/false", "を/true", "開く/true"}
	if !slices.Equal(got, want) {
		t.Errorf("Tokens(t.Context(), %q) = %v, want %v", text, got, want)
	}
}

// A prepared text answers IsWholeWord on its own byte offsets, and refuses a
// range that starts or ends inside a fold unit.
func TestText_IsWholeWord(t *testing.T) {
	text := "ｳｨﾝﾄﾞｳを閉じる"
	p := Prepare(t.Context(), text)
	end := strings.Index(text, "を")
	if !p.IsWholeWord(0, end) {
		t.Errorf("ｳｨﾝﾄﾞｳ [0,%d) is not a whole word", end)
	}
	if p.IsWholeWord(0, end-len("ﾞｳ")) {
		t.Error("a range ending inside ﾄﾞ counts as whole")
	}
	if !p.IsWholeWord(0, len(text)) {
		t.Error("the whole text is not a whole word")
	}
}

// The segmenter's boundaries are byte offsets of the folded text: ｳｨﾝﾄﾞｳ
// folds to ウィンドウ, which stands whole between the start and を.
func TestBoundaries_OfFoldedText(t *testing.T) {
	folded := Fold("ｳｨﾝﾄﾞｳを閉じる").Text
	got, ok := boundaries(t.Context(), folded)
	if !ok {
		t.Fatal("the segmenter failed")
	}
	end := strings.Index(folded, "を")
	if got[0] != 0 || got[len(got)-1] != len(folded) || !slices.Contains(got, end) ||
		slices.ContainsFunc(got, func(b int) bool { return 0 < b && b < end }) {
		t.Errorf("boundaries(%q) = %v, want ウィンドウ [0,%d) whole", folded, got, end)
	}
}
