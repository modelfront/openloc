package cms

import (
	"fmt"
	"strings"
	"testing"
)

// The run's error names at most maxRefusedListed refused files and counts
// the rest, so a delivery of many refused files keeps a short error.
func TestRefusedMessage(t *testing.T) {
	if got := refusedMessage([]string{"a.json: gone"}); got != "1 file was refused by the content system: a.json: gone" {
		t.Errorf("one file: %q", got)
	}
	var many []string
	for i := 0; i < 8; i++ {
		many = append(many, fmt.Sprintf("f%d.json: too long", i))
	}
	got := refusedMessage(many)
	if !strings.HasPrefix(got, "8 files were refused") || !strings.Contains(got, "f4.json") ||
		strings.Contains(got, "f5.json") || !strings.HasSuffix(got, "; and 3 more") {
		t.Errorf("eight files: %q", got)
	}
}
