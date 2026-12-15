package wordseg

import (
	"slices"
	"unicode/utf8"
)

// Keys are needles folded and indexed once, so that Text.FindKeys finds all of
// them in one pass over a text instead of one search per needle.
type Keys struct {
	byFirst map[rune]*keyBucket // keys by their first folded character
}

// keyBucket holds the keys that start with one character, as a set, with
// their lengths longest first: a position needs one lookup per length.
type keyBucket struct {
	lengths []int
	keys    map[string]bool
}

// NewKeys folds each needle once and indexes it. Needles that fold to the
// same text are one key; a needle that folds to nothing is dropped.
func NewKeys(needles []string) *Keys {
	k := &Keys{byFirst: make(map[rune]*keyBucket)}
	for _, n := range needles {
		f := Fold(n).Text
		if f == "" {
			continue
		}
		r, _ := utf8.DecodeRuneInString(f)
		b := k.byFirst[r]
		if b == nil {
			b = &keyBucket{keys: make(map[string]bool)}
			k.byFirst[r] = b
		}
		if b.keys[f] {
			continue
		}
		b.keys[f] = true
		if !slices.Contains(b.lengths, len(f)) {
			b.lengths = append(b.lengths, len(f))
		}
	}
	for _, b := range k.byFirst {
		slices.Sort(b.lengths)
		slices.Reverse(b.lengths)
	}
	return k
}

// KeyMatch is a whole-word occurrence of a key: Key is the folded key, Range
// the bytes of the original text.
type KeyMatch struct {
	Key string
	Range
}

// FindKeys returns the whole-word occurrences of every key, in text order and,
// at one position, longest key first. For each key they are what Find returns
// for it (left to right, non-overlapping); occurrences of different keys may
// overlap.
func (t *Text) FindKeys(k *Keys) []KeyMatch {
	if k == nil || len(k.byFirst) == 0 {
		return nil
	}
	h := t.f.Text
	var out []KeyMatch
	var lastEnd map[string]int // where each key's previous occurrence ends
	for i := 0; i < len(h); {
		r, size := utf8.DecodeRuneInString(h[i:])
		b := k.byFirst[r]
		if b == nil || t.insideSpacedWord(i) {
			i += size
			continue
		}
		start := 0 // whether a match may start at i: 0 unknown, 1 yes, -1 no
		for _, n := range b.lengths {
			end := i + n
			if end > len(h) || !b.keys[h[i:end]] {
				continue
			}
			key := h[i:end]
			if i < lastEnd[key] {
				continue
			}
			if start == 0 {
				start = -1
				if t.f.edge(i) && t.startWhole(i) {
					start = 1
				}
			}
			if start < 0 {
				break
			}
			if t.f.edge(end) && t.endWhole(end) {
				if lastEnd == nil {
					lastEnd = make(map[string]int)
				}
				lastEnd[key] = end
				out = append(out, KeyMatch{Key: key, Range: Range{t.f.Orig(i), t.f.Orig(end)}})
			}
		}
		i += size
	}
	return out
}

// insideSpacedWord reports, without the segmenter, that no match can start at
// folded offset p: a word character comes before it and neither neighbour is a
// no-space letter, which is startWhole's own answer there.
func (t *Text) insideSpacedWord(p int) bool {
	if p == 0 {
		return false
	}
	b, a := t.f.base(p-1), t.f.base(p)
	return isWordRune(b) && !IsNoSpace(b) && !IsNoSpace(a)
}
