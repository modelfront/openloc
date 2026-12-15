package strdist

import (
	"math"
	"testing"
)

// The values are pg_trgm's similarity() for the same pairs.
func TestTrigramSimilarity(t *testing.T) {
	tests := []struct {
		a, b string
		want float64
	}{
		{"word", "word", 1},
		{"word", "words", 4.0 / 7}, // "  w"," wo","wor","ord" shared; "rd ","rds","ds " differ
		{"Word", "word", 1},        // lowercased
		{"word!", "word", 1},       // punctuation separates words, adds no trigram
		{"a", "a", 1},              // "  a"," a "
		{"", "", 0},                // no trigrams: pg_trgm answers 0
		{"...", "word", 0},         // only punctuation
		{"abc", "xyz", 0},
		{"two words", "words two", 1}, // a set: word order does not count
		{"aaa aaa", "aaa", 1},         // repeated trigrams count once
	}
	for _, tc := range tests {
		got := TrigramSimilarity(tc.a, tc.b)
		if math.Abs(got-tc.want) > 1e-9 {
			t.Errorf("TrigramSimilarity(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestTrigrams_PgTrgmPadding(t *testing.T) {
	got := Trigrams("Cat")
	want := []string{"  c", " ca", "at ", "cat"}
	if len(got) != len(want) {
		t.Fatalf("Trigrams(Cat) = %q, want %q", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Trigrams(Cat) = %q, want %q", got, want)
		}
	}
}
