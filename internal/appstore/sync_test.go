package appstore

import (
	"testing"
	"time"

	"openloc/pkg/storeapi"
)

// A sync sends again the report built less than its reuse ago, on the same
// report day, for the same company, email and organizations; any other one is
// built anew.
func TestReportCache(t *testing.T) {
	built := 0
	build := func() (storeapi.Report, error) {
		built++
		return storeapi.Report{}, nil
	}
	start := utcDay(time.Now()).Add(usageSettle + time.Hour)
	var cache reportCache
	for _, c := range []struct {
		name                string
		company, adminEmail string
		organizations       []int64
		at                  time.Time
		reuse               time.Duration
		rebuilt             bool
	}{
		{"the first report", "Acme", "a@acme.example", []int64{1, 2}, start, time.Hour, true},
		{"59 minutes later", "Acme", "a@acme.example", []int64{1, 2}, start.Add(59 * time.Minute), time.Hour, false},
		{"the daily report", "Acme", "a@acme.example", []int64{1, 2}, start.Add(59 * time.Minute), 0, true},
		{"an hour after it", "Acme", "a@acme.example", []int64{1, 2}, start.Add(119 * time.Minute), time.Hour, true},
		{"another company", "Other", "a@acme.example", []int64{1, 2}, start.Add(120 * time.Minute), time.Hour, true},
		{"another email", "Other", "b@acme.example", []int64{1, 2}, start.Add(121 * time.Minute), time.Hour, true},
		{"a deleted organization", "Other", "b@acme.example", []int64{1}, start.Add(122 * time.Minute), time.Hour, true},
		{"the same ones again", "Other", "b@acme.example", []int64{1}, start.Add(123 * time.Minute), time.Hour, false},
		{"the next report day", "Other", "b@acme.example", []int64{1}, start.Add(24 * time.Hour), 72 * time.Hour, true},
	} {
		before := built
		if _, err := cache.get(c.company, c.adminEmail, c.organizations, c.at, c.reuse, build); err != nil {
			t.Fatal(err)
		}
		if rebuilt := built > before; rebuilt != c.rebuilt {
			t.Fatalf("%s: rebuilt %v, want %v", c.name, rebuilt, c.rebuilt)
		}
	}
}
