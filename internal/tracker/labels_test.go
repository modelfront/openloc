package tracker

import (
	"slices"
	"strings"
	"testing"

	"openloc/pkg/trackerapi"
)

// A report's areas, as the form and the assistant send several: sorted by
// label without repeats, none is other, an unknown or merged one refused.
func TestCheckAreas(t *testing.T) {
	got, err := CheckAreas([]string{"tm", "editor", "tm"})
	if err != nil || !slices.Equal(got, []string{"editor", "tm"}) {
		t.Errorf("CheckAreas = %v, %v", got, err)
	}
	if got, err := CheckAreas(nil); err != nil || !slices.Equal(got, []string{AreaOther}) {
		t.Errorf("CheckAreas(nil) = %v, %v", got, err)
	}
	for _, a := range []string{"kitchen", "ai_engines", "project_settings"} {
		if _, err := CheckAreas([]string{a}); err == nil {
			t.Errorf("area %q passed", a)
		}
	}
	if got, err := CheckAreas([]string{"vendors", "portals", "mt", "projects"}); err != nil ||
		!slices.Equal(got, []string{"mt", "portals", "projects", "vendors"}) {
		t.Errorf("CheckAreas(new and merged-into) = %v, %v", got, err)
	}
	if list, first := UpdateAreas(nil); list != nil || first != nil {
		t.Errorf("UpdateAreas(nil) = %v, %v, want no change", list, first)
	}
	if list, first := UpdateAreas([]string{}); list == nil || !slices.Equal(*list, []string{AreaOther}) || *first != AreaOther {
		t.Errorf("UpdateAreas(empty) = %v, want other", list)
	}
	if list, first := UpdateAreas([]string{"tm", "editor"}); list == nil || !slices.Equal(*list, []string{"editor", "tm"}) || *first != "editor" {
		t.Errorf("UpdateAreas = %v, %v", list, first)
	}
}

// An answer of a tracker before several areas carries one area.
func TestViewAreas(t *testing.T) {
	if got := ViewAreas(trackerapi.IssueView{Areas: []string{"editor", "tm"}}); !slices.Equal(got, []string{"editor", "tm"}) {
		t.Errorf("areas = %v", got)
	}
	if got := ViewAreas(trackerapi.IssueView{Area: "qa"}); !slices.Equal(got, []string{"qa"}) {
		t.Errorf("an older tracker's area = %v", got)
	}
}

// A report sent without a title is named by its first words: whole words up
// to 80 characters, with "…" when the text goes on, and no pasted image.
func TestTitleFromText(t *testing.T) {
	long := strings.Repeat("word ", 30)
	for _, c := range []struct{ name, text, want string }{
		{"short text is the title", "How do I lock a segment?", "How do I lock a segment?"},
		{"white space is one space", "  How do I\n\nlock\ta segment?  ", "How do I lock a segment?"},
		{"cut at a word", long, strings.TrimSpace(strings.Repeat("word ", 16)) + "…"},
		{"exactly at the limit", strings.Repeat("a", 80), strings.Repeat("a", 80)},
		{"one word over the limit", strings.Repeat("é", 81), strings.Repeat("é", 80) + "…"},
		{"an image is left out", "The grid ![shot.png](upload:0) is empty", "The grid is empty"},
		{"only an image", "![shot.png](upload:0)", ""},
		{"no words", " \n ", ""},
	} {
		if got := TitleFromText(c.text); got != c.want {
			t.Errorf("%s: TitleFromText = %q, want %q", c.name, got, c.want)
		}
		if n := len([]rune(TitleFromText(c.text))); n > maxDerivedTitle+1 {
			t.Errorf("%s: the title has %d characters", c.name, n)
		}
	}
}

// What the tracker gets of a question or feedback: no severity, priority or
// check, and a title from its words when it has none. Other kinds go as sent.
func TestNormalized(t *testing.T) {
	check := Verification{Result: "verified", Note: "Seen."}
	for _, kind := range []string{KindQuestion, KindFeedback} {
		n := NewIssue{Kind: kind, Severity: "major", ReportedPriority: "high", Description: "Where is the export?",
			Verification: check, VerificationToken: "tok"}.Normalized()
		if n.Severity != "" || n.ReportedPriority != "" || n.Verification != (Verification{}) || n.VerificationToken != "" {
			t.Errorf("%s kept a severity, priority or check: %+v", kind, n)
		}
		if n.Title != "Where is the export?" {
			t.Errorf("%s title = %q", kind, n.Title)
		}
		if _, err := n.checkFields(); err != nil {
			t.Errorf("%s without a priority was refused: %v", kind, err)
		}
	}
	if n := (NewIssue{Kind: KindFeedback, Title: "Export", Description: "It is fast."}).Normalized(); n.Title != "Export" {
		t.Errorf("a given title became %q", n.Title)
	}
	if n := (NewIssue{Kind: KindQuestion, Description: "![shot.png](upload:0)"}).Normalized(); n.Title != "Question" {
		t.Errorf("a text with no words is titled %q, want the kind's name", n.Title)
	}
	bug := NewIssue{Kind: "bug", Severity: "major", ReportedPriority: "high", Verification: check, VerificationToken: "tok"}
	if n := bug.Normalized(); n.Severity != "major" || n.ReportedPriority != "high" || n.Verification != check || n.Title != "" {
		t.Errorf("a bug changed: %+v", n)
	}
	if _, err := (NewIssue{Kind: "enhancement"}).Normalized().checkFields(); err == nil {
		t.Error("an enhancement without a priority passed")
	}
}
