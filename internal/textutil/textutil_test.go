package textutil

import "testing"

func TestClipRunes(t *testing.T) {
	for _, c := range []struct {
		s    string
		n    int
		want string
	}{
		{"hello", 10, "hello"},
		{"hello", 3, "hel"},
		{"äöü", 2, "äö"}, // 6 bytes, 3 runes: cut by rune, not byte
		{"äöü", 3, "äöü"},
		{"", 0, ""},
	} {
		if got := ClipRunes(c.s, c.n); got != c.want {
			t.Errorf("ClipRunes(%q, %d) = %q, want %q", c.s, c.n, got, c.want)
		}
	}
}
