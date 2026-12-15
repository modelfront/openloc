package inlinetag

import (
	"sort"
	"strings"
)

// Piece is one run of chip text: plain text, or one chip label.
type Piece struct {
	Text  string
	Label bool
}

// labels returns the table's distinct labels, longest first, so `{10}` is
// never matched as `{1}` followed by `0}`.
func (t *Table) labels() []string {
	if t.Empty() {
		return nil
	}
	out := make([]string, 0, len(t.entries))
	seen := map[string]bool{}
	for _, e := range t.entries {
		if !seen[e.label] {
			seen[e.label] = true
			out = append(out, e.label)
		}
	}
	sort.SliceStable(out, func(i, j int) bool { return len(out[i]) > len(out[j]) })
	return out
}

// Split cuts chip text into text runs and the labels the table knows, in
// order, the way Decode reads it. A label-shaped run the table does not know
// stays text. Adjacent text is one piece.
func Split(chipText string, t *Table) []Piece {
	labels := t.labels()
	var out []Piece
	var text strings.Builder
	flush := func() {
		if text.Len() > 0 {
			out = append(out, Piece{Text: text.String()})
			text.Reset()
		}
	}
	for i := 0; i < len(chipText); {
		matched := ""
		for _, l := range labels {
			if strings.HasPrefix(chipText[i:], l) {
				matched = l
				break
			}
		}
		if matched == "" {
			text.WriteByte(chipText[i])
			i++
			continue
		}
		flush()
		out = append(out, Piece{Text: matched, Label: true})
		i += len(matched)
	}
	flush()
	return out
}

// SameTags reports whether target keeps the source's tags: every label the
// source has, no other, each standalone chip ({1}, a placeholder) as often as
// in the source, and every paired chip balanced, opening before closing. A
// paired tag may appear more often than in the source: splitting a
// formatting run around another tag is a legal translation. Both are chip
// text encoded against t.
func SameTags(source, target string, t *Table) bool {
	want := map[string]int{}
	for _, p := range Split(source, t) {
		if p.Label {
			want[p.Text]++
		}
	}
	got := map[string]int{}
	open := map[string]int{}
	for _, p := range Split(target, t) {
		if !p.Label {
			continue
		}
		if want[p.Text] == 0 {
			return false
		}
		got[p.Text]++
		switch body, kind := pairedBody(p.Text); kind {
		case '<':
			open[body]++
		case '/':
			if open[body] == 0 {
				return false
			}
			open[body]--
		}
	}
	for label, n := range want {
		if _, kind := pairedBody(label); kind != 0 {
			if got[label] == 0 {
				return false
			}
			continue
		}
		if got[label] != n {
			return false
		}
	}
	for _, n := range open {
		if n != 0 {
			return false
		}
	}
	return true
}

// pairedBody returns a paired chip's body and '<' for an opening chip, '/' for
// a closing one, or 0 for a standalone chip or placeholder.
func pairedBody(label string) (string, byte) {
	if !strings.HasPrefix(label, "<") || !strings.HasSuffix(label, ">") {
		return "", 0
	}
	if strings.HasPrefix(label, "</") {
		return label[2 : len(label)-1], '/'
	}
	return label[1 : len(label)-1], '<'
}
