package segnum

import "testing"

func TestLabel(t *testing.T) {
	for _, tc := range []struct {
		position, sub int32
		want          string
	}{{0, 0, "1"}, {4, 0, "5"}, {4, 1, "5.1"}, {4, 12, "5.12"}} {
		if got := Label(tc.position, tc.sub); got != tc.want {
			t.Errorf("Label(%d, %d) = %q, want %q", tc.position, tc.sub, got, tc.want)
		}
	}
}

func TestIsLabel(t *testing.T) {
	for s, want := range map[string]bool{
		"5": true, "5.1": true, "12.10": true,
		"": false, "5.": false, ".1": false, "5.1.2": false, "five": false, "5 ": false, "-5": false, "12345678901": false,
	} {
		if got := IsLabel(s); got != want {
			t.Errorf("IsLabel(%q) = %v, want %v", s, got, want)
		}
	}
}
