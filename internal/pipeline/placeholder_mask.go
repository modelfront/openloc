package pipeline

import (
	"regexp"
	"strconv"
	"strings"
)

// Classic MT engines do not know software placeholders: one may turn
// "%1$s" into "%1 $ s" and drop "{count}" outright. Before such an engine
// sees a text, each placeholder is swapped for a numbered token the engines
// keep in place (⟦0⟧, ⟦1⟧ …), and swapped back in the translation. AI engines
// read placeholders correctly and get the text as it is.

// placeholderRe matches, in order: {{name}}, ${name}, %{name}, {name} or
// {0} (an ICU argument without a format), and printf conversions (%s, %d,
// %1$s, %.2f, %@). A lone "%" before a word ("50% off") is not one: the
// space flag is left out on purpose.
var placeholderRe = regexp.MustCompile(`\{\{[^{}]+\}\}|\$\{[^{}]+\}|%\{[^{}]+\}|\{[A-Za-z0-9_.]+\}|%(?:\d+\$)?[-+#0]*(?:\d+|\*)?(?:\.\d+)?(?:hh|h|ll|l|q|L|z|j|t)?[diouxXeEfFgGcsSpaA@]`)

// placeholderTokenRe matches a token in a translation, with any spaces an
// engine put inside its brackets.
var placeholderTokenRe = regexp.MustCompile(`⟦\s*(\d+)\s*⟧`)

// maskPlaceholders swaps text's placeholders for tokens and returns them in
// order. A text that already holds a token character is left alone, so a
// token is never confused with the text's own.
func maskPlaceholders(text string) (string, []string) {
	if strings.ContainsAny(text, "⟦⟧") {
		return text, nil
	}
	var found []string
	masked := placeholderRe.ReplaceAllStringFunc(text, func(p string) string {
		found = append(found, p)
		return "⟦" + strconv.Itoa(len(found)-1) + "⟧"
	})
	return masked, found
}

// unmaskPlaceholders puts the placeholders back in a translation. A token the
// engine lost leaves its placeholder out; one it invented stays as written.
func unmaskPlaceholders(text string, found []string) string {
	if len(found) == 0 {
		return text
	}
	return placeholderTokenRe.ReplaceAllStringFunc(text, func(tok string) string {
		n, err := strconv.Atoi(placeholderTokenRe.FindStringSubmatch(tok)[1])
		if err != nil || n >= len(found) {
			return tok
		}
		return found[n]
	})
}
