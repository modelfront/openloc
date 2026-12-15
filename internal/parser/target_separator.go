package parser

import (
	"unicode"
	"unicode/utf8"

	"openloc/internal/wordseg"
)

// TargetSeparator is what joins two translations: nothing next to a script
// written without spaces between words, or where either side already has the
// space; else one space.
func TargetSeparator(before, after string) string {
	last, _ := utf8.DecodeLastRuneInString(before)
	first, _ := utf8.DecodeRuneInString(after)
	if unicode.IsSpace(last) || unicode.IsSpace(first) || wordseg.IsNoSpace(last) || wordseg.IsNoSpace(first) {
		return ""
	}
	return " "
}
