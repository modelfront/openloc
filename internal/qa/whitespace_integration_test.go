package qa_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"openloc/internal/qa"
)

// TestIntegration_WhitespaceRule pins the whitespace check over HTTP: the
// saved config spells out every sub-check, an unknown one is refused, and a
// segment run reports its double space while a switched-off sub-check stays
// quiet.
func TestIntegration_WhitespaceRule(t *testing.T) {
	f, cleanup := newRegexFixture(t, "qaws", "es")
	defer cleanup()

	saved, code, body := f.postRule(t, map[string]any{
		"check_type": qa.WhitespaceCheckType, "enabled": true, "severity": "warning",
		"config": map[string]any{"before_punctuation": false},
	})
	if code != http.StatusOK {
		t.Fatalf("save rule: %d %s", code, body)
	}
	var cfg qa.WhitespaceConfig
	if err := json.Unmarshal(saved.Config, &cfg); err != nil {
		t.Fatalf("stored config %s: %v", saved.Config, err)
	}
	if want := (qa.WhitespaceConfig{MultipleSpaces: true, LeadingTrailing: true}); cfg != want {
		t.Errorf("stored config %+v, want %+v", cfg, want)
	}

	if _, code, body := f.postRule(t, map[string]any{
		"check_type": qa.WhitespaceCheckType, "enabled": true, "severity": "warning",
		"config": map[string]any{"tabs": true},
	}); code != http.StatusBadRequest {
		t.Errorf("unknown sub-check: %d %s, want 400", code, body)
	}

	double := f.segmentWithTarget(t, "es", "The trail is 5 miles long.", "El sendero mide  8 km.", 1)
	var got []qa.Issue
	for _, fd := range f.runSegment(t, double) {
		if fd.CheckType == qa.WhitespaceCheckType {
			got = append(got, qa.Issue{CheckType: fd.CheckType, Severity: fd.Severity, Message: fd.Message})
		}
	}
	want := qa.Issue{CheckType: qa.WhitespaceCheckType, Severity: "warning", Message: `Multiple spaces after "mide"`}
	if len(got) != 1 || got[0] != want {
		t.Errorf("double space: whitespace findings %+v, want [%+v]", got, want)
	}

	comma := f.segmentWithTarget(t, "es", "101, 102", "101 , 102", 2)
	for _, fd := range f.runSegment(t, comma) {
		if fd.CheckType == qa.WhitespaceCheckType {
			t.Errorf("space before a comma with that sub-check off: got %q", fd.Message)
		}
	}
}
