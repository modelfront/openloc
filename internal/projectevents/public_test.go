package projectevents

import (
	"encoding/json"
	"strings"
	"testing"
)

// PublicDetails keeps the product facts and drops contact data and raw error
// text at any depth; ForCustomer also names the actor by name only.
func TestPublicDetailsAndForCustomer(t *testing.T) {
	details := map[string]any{
		"file_name":          "note.txt",
		"assignee_id":        float64(4),
		"assignee_name":      "lina@test.com",
		"assignee_email":     "lina@test.com",
		"email_to":           "x@test.com",
		"actor_name":         "pm@test.com",
		"error":              "dial tcp 10.0.0.7:5432",
		"error_dismissed":    "",
		"changes":            map[string]any{"owner": map[string]any{"before": "a", "email": "n@test.com"}},
		"names":              []any{"Ann", "bob@test.com"},
		"handoff_note":       "ping me at the desk",
		"target_language":    "fr",
		"triggered_by_email": "t@test.com",
	}
	got := PublicDetails(details)
	raw, _ := json.Marshal(got)
	for _, leaked := range []string{"@test.com", "10.0.0.7"} {
		if strings.Contains(string(raw), leaked) {
			t.Errorf("leaks %q: %s", leaked, raw)
		}
	}
	if got["file_name"] != "note.txt" || got["assignee_id"] != float64(4) || got["handoff_note"] != "ping me at the desk" {
		t.Errorf("product facts dropped: %s", raw)
	}
	if got["error"] != true || got["error_dismissed"] != false {
		t.Errorf("failure facts not kept as flags: %s", raw)
	}
	if names, _ := got["names"].([]any); len(names) != 1 || names[0] != "Ann" {
		t.Errorf("names = %v, want [Ann]", got["names"])
	}

	detailsRaw, _ := json.Marshal(details)
	events, err := ForCustomer([]EventView{
		{ID: 1, Actor: &EventActor{ID: 2, Name: "Pat", Email: "pat@test.com"}, Details: detailsRaw},
		{ID: 2, Actor: &EventActor{ID: 3, Name: "lina@test.com", Email: "lina@test.com"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	out, _ := json.Marshal(events)
	if strings.Contains(string(out), "@test.com") {
		t.Errorf("customer view leaks an email: %s", out)
	}
	if events[0].Actor.Name != "Pat" || events[1].Actor.Name != "" {
		t.Errorf("actors = %+v, %+v; want Pat and no name", events[0].Actor, events[1].Actor)
	}
}
