package inlinetag

import (
	"regexp"
	"strings"
	"unicode/utf8"
)

// Length is how many characters a segment's text has for a length limit:
// Unicode code points of the text a reader sees. An inline tag counts 0,
// except a chip that stands for text the file writes out, and a line break,
// which counts 1. Such a chip is a tag-pattern chip, which counts the code it
// protects ({{ name }}), or a placeholder with text of its own that is not
// markup (<ph id="1">{name}</ph> counts 6, <ph id="1">&lt;br/&gt;</ph> 0).
// Variables that are plain text ({name}, %s) count as written.
//
// rich is read when it holds an inline tag, else plain. The text between the
// tags of rich text is stored unescaped and counts as it is. Formatting the
// editor keeps in plain text as HTML counts 0.
//
// web/src/lib/text-length.ts is the same rule for the editor's live counter;
// testdata/length_cases.json pins both.
func Length(plain, rich string) int {
	tags := Tags(rich)
	if len(tags) == 0 {
		return runeCount(editorText(plain))
	}
	n, pos := 0, 0
	for _, tg := range tags {
		n += runeCount(rich[pos:tg.Start]) + chipLength(tg)
		pos = tg.End
	}
	return n + runeCount(rich[pos:])
}

// lineBreakCtypeRe matches the ctype of a line-break chip.
var lineBreakCtypeRe = regexp.MustCompile(`\sctype="lb"`)

// isMarkup tells a placeholder that holds a tag of the file's format, such
// as <br/>, from one that holds a variable.
func isMarkup(s string) bool {
	return strings.HasPrefix(s, "<") && strings.HasSuffix(s, ">")
}

// chipLength is what one inline tag adds to Length.
func chipLength(t Tag) int {
	if code := patternCode(t); code != "" {
		return runeCount(code)
	}
	if text := phContent(t.Raw); text != "" && !isMarkup(text) {
		return runeCount(text)
	}
	if t.Kind == "br" || (t.Kind == "x" && lineBreakCtypeRe.MatchString(t.Raw)) {
		return 1
	}
	return 0
}

var (
	// editorMarkRe finds whether a text is editor HTML: the editor saves
	// HTML only when the text holds bold, italic, superscript or subscript.
	// editorFormattingRe matches every mark that HTML can then hold, the
	// editor's underline, strike, code and link marks included.
	editorMarkRe       = regexp.MustCompile(`<(?:strong|em|sup|sub)>`)
	editorFormattingRe = regexp.MustCompile(`</?(?:strong|em|sup|sub|u|s|code|a|p)(?:\s[^>]*)?>`)
	// editorBreakRe matches a line break in that HTML: a <br>, or the seam
	// between two paragraphs.
	editorBreakRe = regexp.MustCompile(`<br\s*/?>|</p><p>`)
)

// editorText is plain text as the editor shows it: text that holds editor
// formatting is HTML, so its marks go, its breaks become line breaks and its
// escapes are undone. Text without formatting is taken as it is.
func editorText(plain string) string {
	if !editorMarkRe.MatchString(plain) {
		return plain
	}
	s := editorBreakRe.ReplaceAllString(plain, "\n")
	s = editorFormattingRe.ReplaceAllString(s, "")
	return decodeEntities(strings.ReplaceAll(s, "&nbsp;", " "))
}

// runeCount counts code points, a Windows line ending as one.
func runeCount(s string) int {
	return utf8.RuneCountInString(s) - strings.Count(s, "\r\n")
}
