package wordseg

import "unicode"

// noSpaceScripts are the scripts written without spaces between words.
var noSpaceScripts = []*unicode.RangeTable{
	unicode.Han, unicode.Hiragana, unicode.Katakana,
	unicode.Thai, unicode.Lao, unicode.Khmer, unicode.Myanmar,
}

// IsNoSpace reports a character of a script written without spaces between
// words: Han, Hiragana, Katakana, Thai, Lao, Khmer or Myanmar, plus the
// prolonged sound mark ー and its half-width form ｰ, which Unicode files under
// Common. Hangul is not one: Korean puts spaces between words.
func IsNoSpace(r rune) bool {
	if r < 0x0E01 { // Thai is the lowest of these scripts
		return false
	}
	return r == 'ー' || r == 'ｰ' || unicode.In(r, noSpaceScripts...)
}

// isWordRune reports a word character: a letter, a decimal digit or a mark.
// Two of them side by side are one word, outside the scripts the segmenter
// splits. Marks count so that a Hindi vowel sign or an Arabic kasra inside a
// word is never a boundary (ताब is not a word of किताब). Other numbers do
// not: CO₂ and Gerät¹ keep CO and Gerät whole. The browser reads the same
// classes, \p{L}, \p{Nd} and \p{M}.
func isWordRune(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) || unicode.IsMark(r) }

// isLetterOrNumber reports what makes a piece of text a word for the lookup:
// a mark alone does not.
func isLetterOrNumber(r rune) bool { return unicode.IsLetter(r) || unicode.IsNumber(r) }

// isApostrophe reports a straight ('), right single quote (’) or modifier
// letter apostrophe (ʼ). One between a word character and the match glues the
// two together: "s" is not a word of "company's".
func isApostrophe(r rune) bool { return r == '\'' || r == '’' || r == 'ʼ' }

func isHangul(r rune) bool { return unicode.Is(unicode.Hangul, r) }

// needsSegmenter reports whether folded text holds a character of a script
// written without spaces, the only text the segmenter runs on.
func needsSegmenter(folded string) bool {
	for _, r := range folded {
		if IsNoSpace(r) {
			return true
		}
	}
	return false
}
