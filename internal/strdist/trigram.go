package strdist

import (
	"slices"
	"strings"
	"unicode"
)

// Trigrams returns the distinct character trigrams of s the way Postgres
// pg_trgm builds them, sorted: words are runs of letters, digits and marks,
// each lowercased and padded with two spaces before and one after. The TM
// search index's analyzer (tmsearch) cuts text the same way.
func Trigrams(s string) []string {
	seen := map[string]struct{}{}
	for _, w := range strings.FieldsFunc(s, isNotWordRune) {
		r := []rune("  " + strings.ToLower(w) + " ")
		for i := 0; i+3 <= len(r); i++ {
			seen[string(r[i:i+3])] = struct{}{}
		}
	}
	out := make([]string, 0, len(seen))
	for g := range seen {
		out = append(out, g)
	}
	slices.Sort(out)
	return out
}

func isNotWordRune(r rune) bool {
	return !unicode.IsLetter(r) && !unicode.IsNumber(r) && !unicode.IsMark(r)
}

// TrigramSimilarity is pg_trgm's similarity(): shared trigrams over the union
// of both strings' trigrams, 0 when neither has any.
func TrigramSimilarity(a, b string) float64 {
	ta, tb := Trigrams(a), Trigrams(b)
	if len(ta) == 0 || len(tb) == 0 {
		return 0
	}
	shared := 0
	i, j := 0, 0
	for i < len(ta) && j < len(tb) {
		switch strings.Compare(ta[i], tb[j]) {
		case 0:
			shared++
			i++
			j++
		case -1:
			i++
		default:
			j++
		}
	}
	return float64(shared) / float64(len(ta)+len(tb)-shared)
}
