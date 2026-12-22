package filterprofile

import "testing"

// Endings OpenLoc reads, refuses with its own message or takes as a package
// are never an organization's extra ending; anything else of the right shape
// is, stored lower case with its dot.
func TestNormalizeExtensions(t *testing.T) {
	for _, known := range []string{".json", "XML", ".xls", ".zip", ".sdlxliff", ".flsnp", ".pot"} {
		if _, err := normalizeExtensions(FormatTXT, []string{known}, nil); err == nil {
			t.Errorf("%s was accepted as an extra ending", known)
		}
	}
	got, err := normalizeExtensions(FormatJSON, []string{" ARB", ".arb", "arb-src", ""}, nil)
	if err != nil || len(got) != 2 || got[0] != ".arb" || got[1] != ".arb-src" {
		t.Errorf("normalized = %v (%v), want [.arb .arb-src]", got, err)
	}
	// A profile keeps an ending it stored before OpenLoc learned to read it.
	if got, err := normalizeExtensions(FormatTXT, []string{".md"}, []string{".md"}); err != nil || len(got) != 1 {
		t.Errorf("a kept known ending = %v (%v), want it kept", got, err)
	}
	if _, err := normalizeExtensions(FormatFlare, []string{".flx"}, nil); err == nil {
		t.Error("a MadCap Flare profile took an extra ending")
	}
}
