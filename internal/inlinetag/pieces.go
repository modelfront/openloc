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
// source has and no other, both encoded against t. A pair the source opens
// and closes must be balanced in the target too, opening before closing, and
// may appear more often: splitting a formatting run around another tag is a
// legal translation. Any other label ({1}, a placeholder, a code such as <br>
// that nothing closes) must appear as often as in the source.
func SameTags(source, target string, t *Table) bool {
	want, srcUnbalanced := tagUse(Split(source, t))
	got, unbalanced := tagUse(Split(target, t))
	for label := range got {
		if want[label] == 0 {
			return false
		}
	}
	for label, n := range want {
		name, kind := pairedName(label)
		switch {
		case kind == 0 || srcUnbalanced[name]:
			if got[label] != n {
				return false
			}
		case unbalanced[name] || got[label] == 0:
			return false
		case t.content[label] && got[label] < n:
			// Each pair of a protected code is a tag of its own.
			return false
		}
	}
	return true
}

// tagUse counts each label of pieces, and names the paired tags that are not
// opened and closed in order there.
func tagUse(pieces []Piece) (count map[string]int, unbalanced map[string]bool) {
	count, unbalanced = map[string]int{}, map[string]bool{}
	open := map[string]int{}
	for _, p := range pieces {
		if !p.Label {
			continue
		}
		count[p.Text]++
		switch name, kind := pairedName(p.Text); kind {
		case '<':
			open[name]++
		case '/':
			if open[name] == 0 {
				unbalanced[name] = true
				continue
			}
			open[name]--
		}
	}
	for name, n := range open {
		if n != 0 {
			unbalanced[name] = true
		}
	}
	return count, unbalanced
}

// pairedName returns the name of a label that reads as half of a pair, without
// attributes (<a href="#"> is closed by </a>), and '<' for an opening half,
// '/' for a closing one; or 0 for any other label.
func pairedName(label string) (string, byte) {
	if !strings.HasPrefix(label, "<") || !strings.HasSuffix(label, ">") {
		return "", 0
	}
	if strings.HasPrefix(label, "</") {
		return strings.TrimSpace(label[2 : len(label)-1]), '/'
	}
	name, _, _ := strings.Cut(label[1:len(label)-1], " ")
	return name, '<'
}
