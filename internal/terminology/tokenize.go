package terminology

import (
	"context"
	"strings"
	"unicode"
	"unicode/utf8"

	"openloc/internal/wordseg"
)

// TokenizeSourceText is the exported entry point to the term-lookup tokenizer.
// The MCP terminology tool needs the exact same tokenization the CAT
// editor's sidebar uses — reimplementing it would silently diverge and make the
// two surfaces disagree about which terms apply to a segment.
func TokenizeSourceText(ctx context.Context, text string, maxN int) []string {
	return tokenizeSourceText(ctx, text, maxN)
}

// maxKeyRunes is how many characters of a text make keys: a guard against
// absurd input, far past any segment.
const maxKeyRunes = 20_000

// maxKoreanEnding is the most trailing syllables a Korean stem drops: a
// particle or an ending is one to four syllables long (를, 에서, 으로부터).
const maxKoreanEnding = 4

// MaxTermWords is how many words a looked-up term may span. Every term lookup
// uses it, so the editor, the MCP tool, prompts and TM matches see the same
// terms for a segment.
const MaxTermWords = 4

// isTokenApostrophe reports whether r is a word-gluing apostrophe (straight ',
// right single quote ’, modifier letter apostrophe ʼ), as in wordseg and
// APOSTROPHES in web/src/lib/word-boundary.ts.
func isTokenApostrophe(r rune) bool { return r == '\'' || r == '’' || r == 'ʼ' }

// termPunct are the characters a term may hold inside or at its end: R&D,
// Node.js, TCP/IP, C++, C#, Inc., @mention.
const termPunct = "&./+#@"

// tokenizeSourceText splits source text into lowercase word n-grams (1..maxN words).
// Used for fast indexed term lookup: instead of ILIKE scanning all terms,
// we tokenize the source text and match against lower(source_term) = ANY(tokens).
//
// Example: "Reset your password." with maxN=3 produces:
//
//	["reset", "your", "password", "reset your", "your password", "reset your password"]
//
// plus the same n-grams over two more word lists, so a term with punctuation
// matches too: one keeping the termPunct characters ("r&d", "password."), and
// that one with a sentence-final "." dropped ("node.js" from "Node.js."). Text
// with a number that is not a decimal digit (², ₂, ½) gets the three lists
// again with that number cut out (cutNumberSigns).
//
// Text with a letter of a script written without spaces (Chinese, Japanese,
// Thai…) also gets keys from the word segmenter's words
// (appendSegmentedKeys), a key ending in Korean also gives its stems
// (appendKoreanStems), and a key that NFKC folds to other text also gives
// its folded form (appendFoldedKeys). Only the first maxKeyRunes characters
// make keys.
func tokenizeSourceText(ctx context.Context, text string, maxN int) []string {
	text = firstRunes(text, maxKeyRunes)
	lower := []rune(strings.ToLower(text))
	lists := wordLists(lower)
	if cut, ok := cutNumberSigns(lower); ok {
		lists = append(lists, wordLists(cut)...)
	}

	seen := make(map[string]struct{})
	tokens := make([]string, 0, len(lists[0])*2)
	for _, words := range lists {
		for n := 1; n <= maxN && n <= len(words); n++ {
			for i := 0; i <= len(words)-n; i++ {
				ngram := strings.Join(words[i:i+n], " ")
				tokens = addKey(tokens, seen, ngram)
			}
		}
	}
	tokens = appendSegmentedKeys(ctx, tokens, seen, text, maxN)
	tokens = appendKoreanStems(tokens, seen)
	return appendFoldedKeys(tokens, seen)
}

// wordLists splits lowercased text three ways: plain words, words that keep
// the termPunct characters, and those with a sentence-final "." dropped.
func wordLists(lower []rune) [][]string {
	plain := tokenWords(lower, "")
	withPunct := tokenWords(lower, termPunct)
	noFinalDot := make([]string, 0, len(withPunct))
	for _, w := range withPunct {
		if t := strings.TrimRight(w, "."); t != "" {
			noFinalDot = append(noFinalDot, t)
		}
	}
	return [][]string{plain, withPunct, noFinalDot}
}

// cutNumberSigns replaces every number that is not a decimal digit (², ₂,
// ½, Ⅻ) with a space and reports whether there was one. The whole-word rule
// treats such a sign as a boundary ("CO" is whole in "CO₂"), so the lookup
// also needs the words around it, beside the words that keep it ("co₂").
func cutNumberSigns(lower []rune) ([]rune, bool) {
	var cut []rune
	for i, r := range lower {
		if unicode.IsNumber(r) && !unicode.IsDigit(r) {
			if cut == nil {
				cut = make([]rune, len(lower))
				copy(cut, lower)
			}
			cut[i] = ' '
		}
	}
	return cut, cut != nil
}

// firstRunes returns the first n characters of s.
func firstRunes(s string, n int) string {
	if len(s) <= n { // a character takes at least one byte
		return s
	}
	for i := range s {
		if n == 0 {
			return s[:i]
		}
		n--
	}
	return s
}

func addKey(keys []string, seen map[string]struct{}, key string) []string {
	if _, ok := seen[key]; ok {
		return keys
	}
	seen[key] = struct{}{}
	return append(keys, key)
}

// tokenWords splits lowercased text into words. Punctuation and symbols act as
// word boundaries (covers CJK full-width punctuation like ，。：（） and Latin
// punctuation), EXCEPT: '-'/'_' (kept inside words), the characters in keep,
// and an apostrophe sitting BETWEEN two word chars — a possessive/contraction
// like "company's"/"don't" stays one token so the tokenizer never emits
// spurious bare "s"/"t" fragments that would match single-letter terms, as
// wordseg's whole-word rule does.
func tokenWords(lower []rune, keep string) []string {
	rs := make([]rune, len(lower))
	copy(rs, lower)
	for i, r := range rs {
		switch {
		case r == '-' || r == '_' || strings.ContainsRune(keep, r):
			// kept inside words
		case isTokenApostrophe(r) &&
			i > 0 && i+1 < len(rs) &&
			(unicode.IsLetter(rs[i-1]) || unicode.IsDigit(rs[i-1])) &&
			(unicode.IsLetter(rs[i+1]) || unicode.IsDigit(rs[i+1])):
			// preserve intra-word apostrophe
		case unicode.IsPunct(r) || unicode.IsSymbol(r):
			rs[i] = ' '
		}
	}
	return strings.Fields(string(rs))
}

// maxTightWords is the most segmenter words a key spans inside text written
// without spaces, where one term is often several dictionary words (機械|翻訳).
const maxTightWords = 8

// appendSegmentedKeys adds the keys of a text that holds a letter of a script
// written without spaces: every run of the segmenter's words with no gap and
// a no-space letter at each joint, up to maxTightWords long, and every other
// run up to maxN words. A key is cut from the text as written and lowercased,
// as the lookup compares lower(source_term); appendFoldedKeys adds its folded
// form. A gap of only whitespace becomes one space, as between today's words.
func appendSegmentedKeys(ctx context.Context, keys []string, seen map[string]struct{}, text string, maxN int) []string {
	toks := wordseg.Tokens(ctx, text)
	if len(toks) == 0 {
		return keys
	}
	// The lowercase text, when lowercasing keeps every byte offset, so a key
	// is a substring of it; else each key is lowercased on its own.
	lower := strings.ToLower(text)
	sameOffsets := len(lower) == len(text) && sameRuneSizes(text, lower)
	for i := range toks {
		tight, plain := true, true // plain: every gap so far is empty or one space
		for j := i; j < len(toks); j++ {
			if j > i {
				gap := text[toks[j-1].End:toks[j].Start]
				tight = tight && toks[j].Tight
				plain = plain && (gap == "" || gap == " ")
			}
			n := j - i + 1
			if n > maxN && (!tight || n > maxTightWords) {
				break
			}
			if plain && sameOffsets {
				keys = addKey(keys, seen, lower[toks[i].Start:toks[j].End])
			} else {
				keys = addKey(keys, seen, segmentedKey(text, toks[i:j+1]))
			}
		}
	}
	return keys
}

// segmentedKey joins the tokens with the text between them, a gap of only
// whitespace as one space, and lowercases the result.
func segmentedKey(text string, toks []wordseg.Token) string {
	var b strings.Builder
	for k, tok := range toks {
		if k > 0 {
			gap := text[toks[k-1].End:tok.Start]
			if gap != "" && strings.TrimSpace(gap) == "" {
				gap = " "
			}
			b.WriteString(gap)
		}
		b.WriteString(text[tok.Start:tok.End])
	}
	return strings.ToLower(b.String())
}

// sameRuneSizes reports whether every character of a and b, its lowercase,
// takes the same number of bytes.
func sameRuneSizes(a, b string) bool {
	for len(a) > 0 && len(b) > 0 {
		_, na := utf8.DecodeRuneInString(a)
		_, nb := utf8.DecodeRuneInString(b)
		if na != nb {
			return false
		}
		a, b = a[na:], b[nb:]
	}
	return len(a) == len(b)
}

// appendKoreanStems adds, for every key whose last word ends in Hangul, the
// keys that drop that word's trailing syllables one by one, up to
// maxKoreanEnding of them: Korean writes a particle right after a word
// (윈도우를), and the term is the word without it (윈도우). A stem keeps at
// least one letter of the word, and never ends inside a syllable written as
// separate jamo. The cap keeps the keys linear in the text: one long Hangul
// word gives a few stems, not one per syllable.
func appendKoreanStems(keys []string, seen map[string]struct{}) []string {
	n := len(keys) // the stems added below need no stems of their own
	for _, key := range keys[:n] {
		stem := key
		for dropped := 0; dropped < maxKoreanEnding; {
			r, size := utf8.DecodeLastRuneInString(stem)
			if !unicode.Is(unicode.Hangul, r) {
				break
			}
			stem = stem[:len(stem)-size]
			if isHangulVowelOrFinal(r) {
				continue // the rest of the syllable is still there
			}
			dropped++
			if last, _ := utf8.DecodeLastRuneInString(stem); unicode.IsLetter(last) || unicode.IsNumber(last) {
				keys = addKey(keys, seen, stem)
			}
		}
	}
	return keys
}

// appendFoldedKeys adds, for every key whose fold (wordseg.Fold: lowercase
// and NFKC, as whole-word matching reads text) differs, the folded form, so a
// source in half-width katakana or full-width Latin finds a glossary term
// written normally: ｳｨﾝﾄﾞｳ gives ウィンドウ, ｗｉｎｄｏｗｓ gives windows.
func appendFoldedKeys(keys []string, seen map[string]struct{}) []string {
	n := len(keys) // the folded keys added below get no folded form of their own
	for _, key := range keys[:n] {
		if f := wordseg.Fold(key).Text; f != key {
			keys = addKey(keys, seen, f)
		}
	}
	return keys
}

// isHangulVowelOrFinal reports a vowel or final jamo, the second or third part
// of a syllable written as separate jamo.
func isHangulVowelOrFinal(r rune) bool {
	return 0x1160 <= r && r <= 0x11FF || 0xD7B0 <= r && r <= 0xD7FF
}
