package analysisbands

import (
	"encoding/json"
	"reflect"
	"testing"

	"openloc/internal/httputil"
)

func TestSetupValidate(t *testing.T) {
	if err := DefaultSetup.Validate(); err != nil {
		t.Fatalf("default setup: %v", err)
	}
	bad := map[string]Setup{
		"weight above 100":        {Fuzzy: []FuzzyWeight{{Min: 85, WeightPct: 101}}},
		"negative weight":         {New: -1, Fuzzy: []FuzzyWeight{{Min: 85}}},
		"negative QE weight":      {QE: -5, Fuzzy: []FuzzyWeight{{Min: 85}}},
		"no fuzzy band":           {},
		"fuzzy starts not sorted": {Fuzzy: []FuzzyWeight{{Min: 65}, {Min: 85}}},
		"fuzzy start of 100":      {Fuzzy: []FuzzyWeight{{Min: 100}}},
	}
	for name, s := range bad {
		err := s.Validate()
		if err == nil {
			t.Errorf("%s: want an error", name)
			continue
		}
		if _, ok := httputil.AsClientError(err); !ok {
			t.Errorf("%s: want a client error, got %v", name, err)
		}
	}
}

func TestDefaultSetup_MatchesColumnDefault(t *testing.T) {
	// The column default of tenants.analysis_bands in the migration.
	const column = `{"repetitions":0,"tm_101":0,"tm_100":0,"fuzzy":[{"min":85,"weight_pct":50},{"min":65,"weight_pct":100}],"new":100,"qe":0}`
	got, err := Parse(json.RawMessage(column))
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(got, DefaultSetup) {
		t.Errorf("want %+v, got %+v", DefaultSetup, got)
	}
}

func TestParseOwn(t *testing.T) {
	if own, err := ParseOwn(nil); err != nil || own != nil {
		t.Errorf("NULL: want none, got %+v, %v", own, err)
	}
	own, err := ParseOwn(json.RawMessage(`{"repetitions":1,"tm_101":2,"tm_100":3,"fuzzy":[{"min":80,"weight_pct":4}],"new":5,"qe":6}`))
	if err != nil || own == nil || own.QE != 6 || own.Fuzzy[0].Min != 80 {
		t.Errorf("stored: got %+v, %v", own, err)
	}
	if _, err := ParseOwn(json.RawMessage(`[1]`)); err == nil {
		t.Error("a broken row: want an error")
	}
}

func TestWeighted_RoundsToTheNearestWord(t *testing.T) {
	cases := []struct{ words, pct, want int32 }{
		{100, 50, 50}, {3, 50, 2}, {1, 49, 0}, {7, 0, 0}, {7, 100, 7}, {11, 25, 3},
	}
	for _, c := range cases {
		if got := Weighted(c.words, c.pct); got != c.want {
			t.Errorf("Weighted(%d, %d): want %d, got %d", c.words, c.pct, c.want, got)
		}
	}
}
