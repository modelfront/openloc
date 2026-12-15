package wordseg

import (
	"context"
	"slices"
	"strings"
	"unicode/utf8"
)

// Range is a half-open byte range [Start, End) of an original text.
type Range struct{ Start, End int }

// Text is a text prepared for whole-word matching: folded once and, the first
// time a match sits next to a no-space letter, segmented once. Text without
// such a letter never reaches the segmenter. A Text is not safe for
// concurrent use.
type Text struct {
	ctx    context.Context // the caller's: segmenting waits for a free instance until it ends
	f      Folded
	tried  bool  // the segmenter ran (or failed) on f.Text
	ok     bool  // it succeeded: bounds holds its boundaries
	bounds []int // ascending folded byte offsets
}

// Prepare folds s for matching. The segmenter, when a match needs it, runs
// under ctx; a ctx that ends first leaves the character rule to decide.
func Prepare(ctx context.Context, s string) *Text { return &Text{ctx: ctx, f: Fold(s)} }

// CountWordOccurrences counts the whole-word occurrences of needle in
// haystack, case-folded, left to right and non-overlapping.
func CountWordOccurrences(ctx context.Context, haystack, needle string) int {
	if needle == "" {
		return 0
	}
	return Prepare(ctx, haystack).Count(needle)
}

// FindWholeWords returns the whole-word occurrences of needle in haystack as
// byte ranges of haystack, left to right and non-overlapping.
func FindWholeWords(ctx context.Context, haystack, needle string) []Range {
	if needle == "" {
		return nil
	}
	return Prepare(ctx, haystack).Find(needle)
}

// Count counts the whole-word occurrences of needle.
func (t *Text) Count(needle string) int {
	n := Fold(needle).Text
	count := 0
	for from := 0; ; count++ {
		_, end, ok := t.next(n, from)
		if !ok {
			return count
		}
		from = end
	}
}

// Find returns the whole-word occurrences of needle as byte ranges of the
// original text.
func (t *Text) Find(needle string) []Range {
	n := Fold(needle).Text
	var out []Range
	for from := 0; ; {
		start, end, ok := t.next(n, from)
		if !ok {
			return out
		}
		out = append(out, Range{t.f.Orig(start), t.f.Orig(end)})
		from = end
	}
}

// IsWholeWord reports whether the byte range [start, end) of the original
// text starts and ends between fold units and on word boundaries.
func (t *Text) IsWholeWord(start, end int) bool {
	s, ok := t.f.folded(start)
	if !ok {
		return false
	}
	e, ok := t.f.folded(end)
	return ok && s < e && t.startWhole(s) && t.endWhole(e)
}

// next finds the first whole-word occurrence of the folded needle n at or
// after folded offset from. After a miss the search goes on from the next
// character.
func (t *Text) next(n string, from int) (start, end int, ok bool) {
	h := t.f.Text
	if n == "" {
		return 0, 0, false
	}
	for from <= len(h)-len(n) {
		i := strings.Index(h[from:], n)
		if i < 0 {
			return 0, 0, false
		}
		start, end = from+i, from+i+len(n)
		if t.f.edge(start) && t.f.edge(end) && t.startWhole(start) && t.endWhole(end) {
			return start, end, true
		}
		_, size := utf8.DecodeRuneInString(h[start:])
		from = start + size
	}
	return 0, 0, false
}

// startWhole reports whether a match may start at folded offset p, between
// two fold units. The rule reads the units' original first characters: next
// to a no-space letter the segmenter decides; elsewhere the character before
// must not be a word character, nor an apostrophe glued to one.
func (t *Text) startWhole(p int) bool {
	if p == 0 {
		return true
	}
	b, a := t.f.base(p-1), t.f.base(p)
	if IsNoSpace(b) || IsNoSpace(a) {
		if bounds, ok := t.segment(); ok {
			_, found := slices.BinarySearch(bounds, p)
			return found
		}
	}
	if isWordRune(b) {
		return false
	}
	if isApostrophe(b) {
		if far, ok := t.f.beforeOrig(p - 1); ok && isWordRune(far) {
			return false
		}
	}
	return true
}

// endWhole reports whether a match may end at folded offset p, between two
// fold units, by the units' original first characters: next to a no-space
// letter the segmenter decides; elsewhere the character after must not be a
// word character, nor an apostrophe glued to one, except that a match may end
// right before Hangul (윈도우를: Korean writes a particle right after a word).
func (t *Text) endWhole(p int) bool {
	if p >= len(t.f.Text) {
		return true
	}
	b, a := t.f.base(p-1), t.f.base(p)
	if IsNoSpace(b) || IsNoSpace(a) {
		if bounds, ok := t.segment(); ok {
			_, found := slices.BinarySearch(bounds, p)
			return found
		}
	}
	if isHangul(a) {
		return true
	}
	if isWordRune(a) {
		return false
	}
	if isApostrophe(a) {
		if far, ok := t.f.afterOrig(p); ok && isWordRune(far) {
			return false
		}
	}
	return true
}

// segment runs the segmenter on the folded text the first time a match needs
// it. ok is false when it failed: the failure is logged, and the character
// rule decides for this text.
func (t *Text) segment() (bounds []int, ok bool) {
	if !t.tried {
		t.tried = true
		t.bounds, t.ok = boundaries(t.ctx, t.f.Text)
	}
	return t.bounds, t.ok
}
