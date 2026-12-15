package wordseg

import (
	"sort"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/unicode/norm"
)

// Thai and Lao AM stay as written: NFKC splits each into two characters that
// no dictionary word holds, so ดำเนิน would segment as ดํ|า|เนิน.
const (
	thaiAm = 'ำ'
	laoAm  = 'ຳ'
)

// Folded is text folded for matching: lowercase and NFKC, combining marks kept
// (ガラス stays apart from カラス, schön from schon), with the way back to the
// original text.
//
// Folding works on fold units: a character together with the marks and
// Hangul vowel or final jamo that follow it. A match may start and end only
// between units, never inside one unit's expansion (1 is not a word of ½).
type Folded struct {
	Text string
	src  string // the original text
	// orig[i] is the byte offset in the original text where the fold unit of
	// folded byte i starts. It is nil when every unit is one character that
	// folds to one character of the same length, so both texts have the same
	// offsets.
	orig []int32
}

// Orig maps a folded byte offset to the original text: the start of its fold
// unit, or the original length for the folded end.
func (f Folded) Orig(i int) int {
	switch {
	case i >= len(f.Text):
		return len(f.src)
	case f.orig == nil:
		for i > 0 && !utf8.RuneStart(f.Text[i]) {
			i--
		}
		return i
	default:
		return int(f.orig[i])
	}
}

// base returns the original first character of the fold unit that holds
// folded byte i: what the character rule reads, never the unit's expansion
// (™ is a symbol, though it folds to the letters tm).
func (f Folded) base(i int) rune {
	r, _ := utf8.DecodeRuneInString(f.src[f.Orig(i):])
	return r
}

// beforeOrig returns the original character right before the fold unit that
// holds folded byte i, and false at the start of the text.
func (f Folded) beforeOrig(i int) (rune, bool) {
	o := f.Orig(i)
	if o == 0 {
		return 0, false
	}
	r, _ := utf8.DecodeLastRuneInString(f.src[:o])
	return r, true
}

// afterOrig returns the original character right after the fold unit that
// holds folded byte i, and false at the end of the text.
func (f Folded) afterOrig(i int) (rune, bool) {
	o := unitEnd(f.src, f.Orig(i))
	if o >= len(f.src) {
		return 0, false
	}
	r, _ := utf8.DecodeRuneInString(f.src[o:])
	return r, true
}

// edge reports whether folded offset i lies between two fold units.
func (f Folded) edge(i int) bool {
	if f.orig == nil || i <= 0 || i >= len(f.Text) {
		return true
	}
	return f.orig[i-1] != f.orig[i]
}

// folded maps an original byte offset to the folded text; ok is false when o
// is not the start of a fold unit or the original end.
func (f Folded) folded(o int) (i int, ok bool) {
	switch {
	case o < 0 || o > len(f.src):
		return 0, false
	case o == len(f.src):
		return len(f.Text), true
	case f.orig == nil:
		return o, utf8.RuneStart(f.Text[o])
	}
	i = sort.Search(len(f.orig), func(k int) bool { return f.orig[k] >= int32(o) })
	return i, i < len(f.orig) && f.orig[i] == int32(o)
}

// Fold lowercases s and applies NFKC per fold unit, keeping marks. The
// lowercase is the simple per-character mapping (no final sigma), with İ → i.
func Fold(s string) Folded {
	if foldsToItself(s) {
		return Folded{Text: s, src: s}
	}
	var b strings.Builder
	b.Grow(len(s))
	// orig is made when the first unit does not fold to one character of its
	// own length; until then both texts have the same offsets.
	var orig []int32
	var scratch [64]byte
	buf := scratch[:0]
	for i := 0; i < len(s); {
		j := unitEnd(s, i)
		unit, before := s[i:j], b.Len()
		r, n := utf8.DecodeRuneInString(unit)
		switch {
		case n == len(unit) && (r == thaiAm || r == laoAm):
			b.WriteString(unit)
		case n == len(unit) && r < utf8.RuneSelf:
			b.WriteByte(lowerASCII(byte(r)))
		default:
			buf = norm.NFKC.AppendString(buf[:0], unit)
			writeLower(&b, buf)
		}
		if orig == nil {
			if out := b.String()[before:]; n == len(unit) && len(out) == len(unit) && utf8.RuneCountInString(out) == 1 {
				i = j
				continue
			}
			orig = sameOffsets(b.String()[:before], len(s))
		}
		for range b.Len() - before {
			orig = append(orig, int32(i))
		}
		i = j
	}
	return Folded{Text: b.String(), src: s, orig: orig}
}

// sameOffsets is the offset map of folded text whose units are one character
// each, at the same offsets as in the original.
func sameOffsets(folded string, capacity int) []int32 {
	orig := make([]int32, 0, capacity)
	for k := 0; k < len(folded); {
		_, n := utf8.DecodeRuneInString(folded[k:])
		for range n {
			orig = append(orig, int32(k))
		}
		k += n
	}
	return orig
}

// unitEnd returns where the fold unit that starts at byte i ends.
func unitEnd(s string, i int) int {
	_, n := utf8.DecodeRuneInString(s[i:])
	for j := i + n; j < len(s); j += n {
		var r rune
		r, n = utf8.DecodeRuneInString(s[j:])
		if !joinsPrevious(s[j:], r) {
			return j
		}
	}
	return len(s)
}

// joinsPrevious reports a character that belongs to the fold unit before it:
// one whose NFKD form starts with a mark (a combining mark, the half-width
// voiced marks ﾞ ﾟ), or a Hangul vowel or final jamo. Thai and Lao AM never
// join: they form a unit of their own.
func joinsPrevious(rest string, r rune) bool {
	switch {
	case r < 0x0300, r == thaiAm, r == laoAm, r == utf8.RuneError:
		return false
	case 0x1160 <= r && r <= 0x11FF, 0xD7B0 <= r && r <= 0xD7FF:
		return true
	}
	if d := norm.NFKD.PropertiesString(rest).Decomposition(); len(d) > 0 {
		r, _ = utf8.DecodeRune(d)
	}
	return unicode.Is(unicode.M, r)
}

// foldsToItself reports text that Fold leaves unchanged with one unit per
// character, so it needs no copy and no offset map: the common case for
// lowercase Latin and for Chinese and Japanese.
func foldsToItself(s string) bool {
	piece := 0 // start of the text since the last AM, checked for NFKC at once
	for i := 0; i < len(s); {
		if c := s[i]; c < utf8.RuneSelf {
			if 'A' <= c && c <= 'Z' {
				return false
			}
			i++
			continue
		}
		r, n := utf8.DecodeRuneInString(s[i:])
		switch {
		case r == utf8.RuneError && n == 1, r == 'İ', unicode.ToLower(r) != r, joinsPrevious(s[i:], r):
			return false
		case r == thaiAm || r == laoAm:
			if !norm.NFKC.IsNormalString(s[piece:i]) {
				return false
			}
			piece = i + n
		}
		i += n
	}
	return norm.NFKC.IsNormalString(s[piece:])
}

func lowerASCII(c byte) byte {
	if 'A' <= c && c <= 'Z' {
		return c + 'a' - 'A'
	}
	return c
}

// writeLower writes p lowercased character by character.
func writeLower(b *strings.Builder, p []byte) {
	for len(p) > 0 {
		r, n := utf8.DecodeRune(p)
		p = p[n:]
		switch {
		case r < utf8.RuneSelf:
			b.WriteByte(lowerASCII(byte(r)))
		case r == 'İ':
			b.WriteByte('i')
		default:
			b.WriteRune(unicode.ToLower(r))
		}
	}
}
