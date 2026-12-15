package vendorwork

import (
	"encoding/json"
	"testing"
)

// A request's due_date: absent keeps the tasks' dates, null clears them, a
// date sets them, anything else is refused.
func TestDueDateField(t *testing.T) {
	for _, tc := range []struct {
		body      string
		set, ok   bool
		wantValid bool
	}{
		{`{}`, false, true, false},
		{`{"due_date": null}`, true, true, false},
		{`{"due_date": ""}`, true, true, false},
		{`{"due_date": "2026-11-18T17:00:00Z"}`, true, true, true},
		{`{"due_date": "Friday"}`, true, false, false},
	} {
		var req struct {
			DueDate dueDateField `json:"due_date"`
		}
		if err := json.Unmarshal([]byte(tc.body), &req); err != nil {
			t.Fatalf("%s: %v", tc.body, err)
		}
		due, ok := req.DueDate.parse()
		if ok != tc.ok || (ok && (due.Set != tc.set || due.At.Valid != tc.wantValid)) {
			t.Errorf("%s: got set=%v valid=%v ok=%v, want set=%v valid=%v ok=%v",
				tc.body, due.Set, due.At.Valid, ok, tc.set, tc.wantValid, tc.ok)
		}
	}
}
