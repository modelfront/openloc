// Package previewtest reads preview marks back in tests.
package previewtest

import (
	"strings"
)

// Range is one marked range: its segment id and the text between its marks.
type Range struct {
	ID   int64
	Text string
}

// Ranges returns the marked ranges of s in document order. A range's text is
// what lies between its open and close marks, markup included. An open mark
// without a matching close mark is not a range.
func Ranges(s string) []Range {
	var out []Range
	rs := []rune(s)
	for i := 0; i < len(rs); i++ {
		if rs[i] != '\uE000' {
			continue
		}
		id, end, ok := readID(rs, i+1, '\uE001')
		if !ok {
			continue
		}
		for j := end + 1; j < len(rs); j++ {
			if rs[j] != '\uE002' {
				continue
			}
			closeID, closeEnd, ok := readID(rs, j+1, '\uE003')
			if ok && closeID == id {
				out = append(out, Range{ID: id, Text: string(rs[end+1 : j])})
				i = closeEnd
				break
			}
		}
	}
	return out
}

// Texts maps each segment id to its ranges' texts, joined with "|".
func Texts(s string) map[int64]string {
	out := map[int64]string{}
	for _, r := range Ranges(s) {
		if prev, ok := out[r.ID]; ok {
			out[r.ID] = prev + "|" + r.Text
		} else {
			out[r.ID] = r.Text
		}
	}
	return out
}

// Strip removes every mark's code points from s.
func Strip(s string) string {
	return strings.Map(func(r rune) rune {
		if r >= '\uE000' && r <= '\uE01F' {
			return -1
		}
		return r
	}, s)
}

func readID(rs []rune, from int, end rune) (int64, int, bool) {
	var id int64
	n := 0
	for k := from; k < len(rs); k++ {
		switch {
		case rs[k] >= '\uE010' && rs[k] <= '\uE019':
			id = id*10 + int64(rs[k]-'\uE010')
			n++
		case rs[k] == end && n > 0:
			return id, k, true
		default:
			return 0, 0, false
		}
	}
	return 0, 0, false
}
