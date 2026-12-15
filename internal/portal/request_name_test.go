package portal

import (
	"strings"
	"testing"
)

func TestRequestName(t *testing.T) {
	files := func(names ...string) []InFile {
		out := make([]InFile, len(names))
		for i, n := range names {
			out[i] = InFile{Name: n}
		}
		return out
	}
	long := strings.Repeat("x", 70) + ".docx"
	for _, tc := range []struct {
		name  string
		files []InFile
		want  string
	}{
		{"one file", files("a.docx"), "a.docx"},
		{"all fit", files("a.docx", "b.docx", "c.docx"), "a.docx, b.docx, c.docx"},
		{"the rest as more", files("quarterly-report.docx", "release-notes.docx", "user-guide.docx", "faq.docx"),
			"quarterly-report.docx, release-notes.docx, user-guide.docx + 1 more"},
		{"a long first name stays whole", files(long, "b.docx"), long + " + 1 more"},
		{"counted in characters, not bytes", files(strings.Repeat("é", 26)+".txt", strings.Repeat("ü", 24)+".txt"),
			strings.Repeat("é", 26) + ".txt, " + strings.Repeat("ü", 24) + ".txt"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := requestName(tc.files); got != tc.want {
				t.Errorf("requestName = %q, want %q", got, tc.want)
			}
		})
	}
}
