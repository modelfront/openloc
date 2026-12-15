package inlinetag

import (
	"encoding/json"
	"os"
	"testing"
)

// The cases are shared with the editor's counter (web/src/lib/text-length.test.ts):
// the QA check and the live count must agree on every one.
func TestLength_SharedCases(t *testing.T) {
	raw, err := os.ReadFile("testdata/length_cases.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases []struct {
		Name  string `json:"name"`
		Plain string `json:"plain"`
		Rich  string `json:"rich"`
		Want  int    `json:"want"`
	}
	if err := json.Unmarshal(raw, &cases); err != nil {
		t.Fatal(err)
	}
	if len(cases) < 30 {
		t.Fatalf("%d cases read, want the whole table", len(cases))
	}
	for _, tc := range cases {
		t.Run(tc.Name, func(t *testing.T) {
			if got := Length(tc.Plain, tc.Rich); got != tc.Want {
				t.Errorf("Length(%q, %q) = %d, want %d", tc.Plain, tc.Rich, got, tc.Want)
			}
		})
	}
}
