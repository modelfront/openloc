package projectevents

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"openloc/internal/auth"
)

// PublicDetails returns a history event's details without contact data or
// raw error text, at any depth. The stored details serve the app's own
// history feed, which shows emails and error text to managers; a portal
// customer and a connected MCP client get the product facts without them:
//   - actor_name is dropped: it is the actor's email, snapshotted for
//     rendering. The event's actor carries the name.
//   - any key containing "email" (assignee_email, triggered_by_email, ...)
//     is dropped, and so is any value that is an email address (a person
//     named by their email, as assignee_name is for a user without a name).
//     Ids such as assignee_id stay.
//   - error and error_* (error_dismissed) become true: the raw text can name
//     hosts and vendor responses, while the fact that a step failed or a
//     failure was dismissed is still worth knowing.
func PublicDetails(details map[string]any) map[string]any {
	out := make(map[string]any, len(details))
	for k, v := range details {
		switch {
		case k == "actor_name" || strings.Contains(k, "email"):
			continue
		case k == "error" || strings.HasPrefix(k, "error_"):
			out[k] = v != nil && v != ""
		default:
			if pv, keep := publicValue(v); keep {
				out[k] = pv
			}
		}
	}
	return out
}

// emailValue matches a string that is an email address and nothing else.
var emailValue = regexp.MustCompile(`^\s*[^@\s]+@[^@\s]+\.[^@\s]+\s*$`)

func publicValue(v any) (any, bool) {
	switch t := v.(type) {
	case map[string]any:
		return PublicDetails(t), true
	case []any:
		out := make([]any, 0, len(t))
		for _, e := range t {
			if pv, keep := publicValue(e); keep {
				out = append(out, pv)
			}
		}
		return out, true
	case string:
		return t, !emailValue.MatchString(t)
	default:
		return v, true
	}
}

// ForCustomer rewrites a page of history the way a portal customer reads
// it: staff by name only (a name that is an email reads as no name) and the
// details through PublicDetails.
func ForCustomer(events []EventView) ([]EventView, error) {
	out := make([]EventView, len(events))
	for i, e := range events {
		if e.Actor != nil {
			e.Actor = &EventActor{ID: e.Actor.ID, Name: auth.LabelName(e.Actor.Name)}
		}
		if len(e.Details) > 0 {
			var details map[string]any
			if err := json.Unmarshal(e.Details, &details); err != nil {
				return nil, fmt.Errorf("decode event %d details: %w", e.ID, err)
			}
			raw, err := json.Marshal(PublicDetails(details))
			if err != nil {
				return nil, fmt.Errorf("encode event %d details: %w", e.ID, err)
			}
			e.Details = raw
		}
		out[i] = e
	}
	return out, nil
}
