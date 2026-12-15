package mtengine

import "testing"

// An engine row is broken without a key only when its type takes one. A
// "libretranslate" row has no integration: it reads as an engine without its
// integration, never as one that lost a key nobody can add.
func TestNeedsKey(t *testing.T) {
	for engineType, want := range map[string]bool{
		"deepl": true, "google": true,
		"mock": false, "libretranslate": false, "ext:own": false,
	} {
		if got := NeedsKey(engineType); got != want {
			t.Errorf("NeedsKey(%q) = %v, want %v", engineType, got, want)
		}
	}
}
