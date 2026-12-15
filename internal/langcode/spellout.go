package langcode

import (
	"slices"
	"strings"
	"sync"
	"unicode"
	"unicode/utf8"
)

// spelledNumber is one value of cldr_spellout_table.go and the words that
// spell it, separated by "|".
type spelledNumber struct {
	value int
	words string
}

// NumberWords finds the numbers a language writes in words: every cardinal
// and ordinal form CLDR's spell-out rules give for 0–100, the hundreds to
// 1000 and the thousands to 10 000 ("twelve", "twelfth", "doce",
// "einundzwanzig", "две").
type NumberWords struct {
	values   map[string][]int // folded phrase → the values it spells
	maxWords int
}

var (
	numberWords      sync.Map // base language → *NumberWords, nil for none
	spelledLanguages = sync.OnceValue(func() map[string][]spelledNumber {
		m := make(map[string][]spelledNumber, len(cldrSpelledNumbers))
		for code, list := range cldrSpelledNumbers {
			m[Normalize(code)] = list // "fil" is "tl" here
		}
		return m
	})
)

// NumberWordsFor returns the number words of a language ("es", "pt-br",
// "nb"), and nil when CLDR has no spell-out rules for it or it is written
// with no spaces between words (Chinese, Japanese, Thai…). Regional and
// script variants share their language's words: "fr" also knows Belgian
// "septante", "sr" both scripts.
func NumberWordsFor(code string) *NumberWords {
	base := BaseLang(Normalize(code))
	if base == "" {
		return nil
	}
	if w, ok := numberWords.Load(base); ok {
		return w.(*NumberWords)
	}
	w := buildNumberWords(base)
	numberWords.Store(base, w)
	return w
}

func buildNumberWords(base string) *NumberWords {
	for code := base; code != ""; code = cldrParent(code) { // "nb" → "no"
		list, ok := spelledLanguages()[code]
		if !ok {
			continue
		}
		w := &NumberWords{values: make(map[string][]int, 4*len(list))}
		for _, n := range list {
			for _, word := range strings.Split(n.words, "|") {
				key := foldNumberWords(word)
				if !slices.Contains(w.values[key], n.value) {
					w.values[key] = append(w.values[key], n.value)
				}
				w.maxWords = max(w.maxWords, strings.Count(key, " ")+1)
			}
		}
		return w
	}
	return nil
}

// Find returns the values of the numbers s writes in words, in order. A
// number is the longest run of words joined by spaces or hyphens that the
// language spells one with ("twenty-one", "vingt et un", "noventa y
// nueve"); a word is a whole run of letters, so "ten" in "often" is none. A
// phrase CLDR gives several values for yields each of them.
func (w *NumberWords) Find(s string) []int {
	if w == nil {
		return nil
	}
	words := splitWords(s)
	var out []int
	for i := 0; i < len(words); {
		n := 1
		for n < w.maxWords && i+n < len(words) && words[i+n-1].joined {
			n++
		}
		k := n
		for ; k > 0; k-- {
			if v, ok := w.values[joinWords(words[i:i+k])]; ok {
				out = append(out, v...)
				break
			}
		}
		i += max(k, 1)
	}
	return out
}

type word struct {
	text string
	// joined is set when only spaces or hyphens stand between this word and
	// the next.
	joined bool
}

func splitWords(s string) []word {
	var out []word
	for i := 0; i < len(s); {
		r, size := utf8.DecodeRuneInString(s[i:])
		if !isNumberWordRune(r) {
			i += size
			continue
		}
		start := i
		for i < len(s) {
			r, size := utf8.DecodeRuneInString(s[i:])
			if !isNumberWordRune(r) {
				break
			}
			i += size
		}
		w := word{text: s[start:i]}
		j := i
		for j < len(s) {
			r, size := utf8.DecodeRuneInString(s[j:])
			if !isJoiner(r) {
				break
			}
			j += size
		}
		if j > i && j < len(s) {
			r, _ := utf8.DecodeRuneInString(s[j:])
			w.joined = isNumberWordRune(r)
		}
		out = append(out, w)
		i = j
	}
	return out
}

func joinWords(ws []word) string {
	if len(ws) == 1 {
		return foldNumberWords(ws[0].text)
	}
	parts := make([]string, len(ws))
	for i, w := range ws {
		parts[i] = w.text
	}
	return foldNumberWords(strings.Join(parts, " "))
}

// isNumberWordRune reports a rune of a word: a letter, a combining mark (the
// vowel signs of Indic scripts), a soft hyphen or a zero-width joiner or
// non-joiner (inside Persian words).
func isNumberWordRune(r rune) bool {
	return unicode.IsLetter(r) || unicode.Is(unicode.M, r) || r == '­' || r == '‌' || r == '‍'
}

// isJoiner reports a rune that may stand between the words of one number:
// a space or a hyphen.
func isJoiner(r rune) bool {
	return unicode.IsSpace(r) || r == '-' || r == '‐' || r == '‑'
}

// foldNumberWords is the form number words are compared in: lowercase, no
// soft hyphens, words separated by one space, and Romanian ş and ţ (cedilla,
// still common) as ș and ț (comma below, as CLDR writes them).
func foldNumberWords(s string) string {
	s = strings.ToLower(s)
	var b strings.Builder
	space := false
	for _, r := range s {
		switch {
		case r == '­':
			continue
		case isJoiner(r):
			space = b.Len() > 0
			continue
		case r == 'ş':
			r = 'ș'
		case r == 'ţ':
			r = 'ț'
		}
		if space {
			b.WriteByte(' ')
			space = false
		}
		b.WriteRune(r)
	}
	return b.String()
}
