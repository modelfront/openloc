package analysisbands

import (
	"encoding/json"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

func TestValidate(t *testing.T) {
	for _, ok := range [][]int32{{85, 65}, {99}, {1}, {95, 85, 75, 60, 50, 40}} {
		if err := Validate(ok); err != nil {
			t.Errorf("%v: want valid, got %v", ok, err)
		}
	}
	for _, bad := range [][]int32{nil, {}, {100}, {0}, {65, 85}, {85, 85}, {95, 85, 75, 60, 50, 40, 30}} {
		err := Validate(bad)
		if err == nil {
			t.Errorf("%v: want an error", bad)
			continue
		}
		if _, ok := httputil.AsClientError(err); !ok {
			t.Errorf("%v: want a client error, got %v", bad, err)
		}
	}
}

func TestEmpty_RangesFromEachCutToTheNext(t *testing.T) {
	got := Empty([]int32{95, 75, 50})
	want := [][2]int32{{95, 99}, {75, 94}, {50, 74}}
	if len(got) != len(want) {
		t.Fatalf("want %d bands, got %+v", len(want), got)
	}
	for i, w := range want {
		if got[i].Min != w[0] || got[i].Max != w[1] {
			t.Errorf("band %d: want %d–%d, got %d–%d", i, w[0], w[1], got[i].Min, got[i].Max)
		}
	}
	if l := got[1].Label(); l != "75–94%" {
		t.Errorf("label: want 75–94%%, got %q", l)
	}
}

func TestParsePatch(t *testing.T) {
	own := `{"repetitions":0,"tm_101":0,"tm_100":10,"fuzzy":[{"min":90,"weight_pct":30},{"min":70,"weight_pct":60}],"new":100,"qe":0}`
	cases := []struct {
		raw      string
		set      bool
		setupNil bool
		wantErr  bool
	}{
		{"", false, true, false},
		{"null", true, true, false},
		{own, true, false, false},
		{`{"fuzzy":[{"min":70,"weight_pct":60},{"min":90,"weight_pct":30}],"new":100}`, false, true, true},
		{`{"fuzzy":[{"min":90,"weight_pct":130}],"new":100}`, false, true, true},
		{"[90, 70]", false, true, true},
	}
	for _, c := range cases {
		got, err := ParsePatch(json.RawMessage(c.raw))
		if (err != nil) != c.wantErr {
			t.Errorf("%q: error %v, want error %v", c.raw, err, c.wantErr)
			continue
		}
		if err == nil && (got.Set != c.set || (got.Setup == nil) != c.setupNil) {
			t.Errorf("%q: want set %v, setup nil %v; got %+v", c.raw, c.set, c.setupNil, got)
		}
	}
	got, _ := ParsePatch(json.RawMessage(own))
	if got.Setup.TM100 != 10 || got.Setup.Fuzzy[1].WeightPct != 60 {
		t.Errorf("own setup: got %+v", got.Setup)
	}
}

// A row without stored bands reads as the fixed 85–99% and 65–84% from its
// own columns; a row with stored bands reads as stored.
func TestOf(t *testing.T) {
	legacy := db.JobAnalysis{FuzzyBands: json.RawMessage(`[]`), Tm8599Words: 9, Tm6584SegmentsAutoApproved: 2}
	got, err := Of(legacy)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || got[0].Min != 85 || got[0].Words != 9 || got[1].Min != 65 || got[1].SegmentsAutoApproved != 2 {
		t.Errorf("legacy row: got %+v", got)
	}

	stored := db.JobAnalysis{FuzzyBands: json.RawMessage(`[{"min":90,"max":99,"words":4}]`), Tm8599Words: 9}
	if got, err = Of(stored); err != nil {
		t.Fatal(err)
	}
	if len(got) != 1 || got[0].Min != 90 || got[0].Words != 4 {
		t.Errorf("stored row: got %+v", got)
	}

	rows := []db.JobAnalysis{legacy}
	if err := Fill(rows); err != nil {
		t.Fatal(err)
	}
	var filled []Band
	if err := json.Unmarshal(rows[0].FuzzyBands, &filled); err != nil || len(filled) != 2 {
		t.Errorf("Fill: want two stored bands, got %s (%v)", rows[0].FuzzyBands, err)
	}
}
