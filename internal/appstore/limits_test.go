package appstore_test

import (
	"testing"
	"time"

	"openloc/internal/appstore"
)

func TestYearStart(t *testing.T) {
	day := func(s string) time.Time {
		d, err := time.Parse(time.DateOnly, s)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	since := func(s string) *time.Time { d := day(s); return &d }
	for _, c := range []struct {
		name  string
		since *time.Time
		now   string
		want  string
	}{
		{"in the first year", since("2026-03-10"), "2026-12-10", "2026-03-10"},
		{"on the first day", since("2026-03-10"), "2026-03-10", "2026-03-10"},
		{"the day before the first anniversary", since("2026-03-10"), "2027-03-09", "2026-03-10"},
		{"on the first anniversary", since("2026-03-10"), "2027-03-10", "2027-03-10"},
		{"in the third year", since("2024-11-30"), "2026-12-10", "2026-11-30"},
		{"no date: the last 12 months", nil, "2026-12-10", "2025-12-10"},
		{"a date still to come: the last 12 months", since("2027-01-01"), "2026-12-10", "2025-12-10"},
	} {
		if got := appstore.YearStart(c.since, day(c.now)); !got.Equal(day(c.want)) {
			t.Errorf("%s: year start = %s, want %s", c.name, got.Format(time.DateOnly), c.want)
		}
	}
}
