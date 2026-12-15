package parser

import "testing"

func TestCanExportOriginal(t *testing.T) {
	for format, want := range map[string]bool{
		"txt": true, "docx": true, "xlsx": true, "html": true, "xliff": true,
		"pdf": false, "": false, "exe": false,
	} {
		if got := CanExportOriginal(format); got != want {
			t.Errorf("CanExportOriginal(%q) = %v, want %v", format, got, want)
		}
	}
}
