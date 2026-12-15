package preview

import (
	"testing"

	"openloc/internal/preview/previewtest"
)

func TestWrap_RoundTripsIDAndText(t *testing.T) {
	for _, id := range []int64{1, 9, 10, 1234567890123} {
		got := previewtest.Ranges(Wrap(id, "Hello"))
		if len(got) != 1 || got[0].ID != id || got[0].Text != "Hello" {
			t.Errorf("Wrap(%d) ranges = %+v", id, got)
		}
	}
}

// Text that already holds mark code points cannot open a second range or
// close the real one early.
func TestWrap_StripsMarksInText(t *testing.T) {
	inner := Wrap(7, "x")
	got := previewtest.Ranges(Wrap(42, "a"+inner+"b"))
	if len(got) != 1 || got[0].ID != 42 || got[0].Text != "axb" {
		t.Fatalf("ranges = %+v", got)
	}
}

func TestWrapAt_KeepsPrefixOutside(t *testing.T) {
	s := WrapAt(3, "## Title", MarkdownPrefixLen("## Title"))
	if s[:3] != "## " {
		t.Fatalf("prefix moved: %q", s)
	}
	if got := previewtest.Texts(s)[3]; got != "Title" {
		t.Errorf("text = %q", got)
	}
}

func TestMarkdownPrefixLen(t *testing.T) {
	cases := map[string]int{
		"# H":         2,
		"  - item":    4,
		"12. item":    4,
		"> quote":     2,
		"> - nested":  4,
		"1.":          2,
		"#":           1,
		"plain":       0,
		"#hashtag":    0,
		"-5 degrees":  0,
		"1.5 percent": 0,
	}
	for in, want := range cases {
		if got := MarkdownPrefixLen(in); got != want {
			t.Errorf("MarkdownPrefixLen(%q) = %d, want %d", in, got, want)
		}
	}
}

func TestParseSide(t *testing.T) {
	for in, want := range map[string]Side{"": SideTarget, "target": SideTarget, "source": SideSource} {
		if got, err := ParseSide(in); err != nil || got != want {
			t.Errorf("ParseSide(%q) = %q, %v", in, got, err)
		}
	}
	if _, err := ParseSide("both"); err == nil {
		t.Error("ParseSide(both) accepted")
	}
}
