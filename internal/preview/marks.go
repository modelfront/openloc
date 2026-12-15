// Package preview renders a job's file for the editor's preview pane: the
// document in its own layout, with every segment's text findable by its
// segment id.
package preview

import (
	"strconv"
	"strings"
)

// A segment's text in a rendered document sits between two marks made of
// private-use characters, which every parser and converter keeps as text:
//
//	U+E000 <id> U+E001 text U+E002 <id> U+E003
//
// <id> is the segment id with each decimal digit d written as U+E010+d, so no
// ASCII reaches the document's markup. The id is on both marks: the client
// pairs them and drops a mark that has no partner. web/src/lib/preview-marks.ts
// reads them.
const (
	markOpen     = '\uE000'
	markOpenEnd  = '\uE001'
	markClose    = '\uE002'
	markCloseEnd = '\uE003'
	markDigit0   = '\uE010'
	// markLast is the highest code point marks use; StripMarks removes the
	// whole block from markOpen up to it.
	markLast = '\uE01F'
)

// Wrap puts segmentID's marks around text.
func Wrap(segmentID int64, text string) string {
	return WrapAt(segmentID, text, 0)
}

// WrapAt is Wrap with the open mark after the first at bytes of text, for
// a block prefix (a Markdown "# ") that must stay first on its line.
func WrapAt(segmentID int64, text string, at int) string {
	text = StripMarks(text)
	at = min(max(at, 0), len(text))
	id := encodeID(segmentID)
	var b strings.Builder
	b.Grow(len(text) + 4*len(id) + 12)
	b.WriteString(text[:at])
	b.WriteRune(markOpen)
	b.WriteString(id)
	b.WriteRune(markOpenEnd)
	b.WriteString(text[at:])
	b.WriteRune(markClose)
	b.WriteString(id)
	b.WriteRune(markCloseEnd)
	return b.String()
}

// StripMarks removes every code point of the marks' block, so text that
// happens to hold one cannot open or close a range.
func StripMarks(s string) string {
	if !strings.ContainsFunc(s, isMarkRune) {
		return s
	}
	return strings.Map(func(r rune) rune {
		if isMarkRune(r) {
			return -1
		}
		return r
	}, s)
}

func isMarkRune(r rune) bool { return r >= markOpen && r <= markLast }

func encodeID(id int64) string {
	digits := strconv.FormatInt(id, 10)
	var b strings.Builder
	for _, d := range digits {
		if d == '-' {
			continue
		}
		b.WriteRune(markDigit0 + (d - '0'))
	}
	return b.String()
}
