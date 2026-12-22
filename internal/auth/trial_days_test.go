package auth

import (
	"testing"
	"time"
)

// DaysLeft rounds to the nearest whole day, so the count is never more than
// half a day off, and gives 0 in the last half day.
func TestDaysLeft_RoundsToTheNearestDay(t *testing.T) {
	now := time.Date(2026, 12, 20, 21, 19, 0, 0, time.UTC)
	day := 24 * time.Hour
	for _, c := range []struct {
		name string
		left time.Duration
		want int
	}{
		{"a 14-day trial that just started, the Store's clock a little ahead", 14*day + 33*time.Second, 14},
		{"a 14-day trial that started a few minutes ago", 14*day - 5*time.Minute, 14},
		{"2 days and 20 hours", 2*day + 20*time.Hour, 3},
		{"2 days and 1 hour", 2*day + time.Hour, 2},
		{"13 hours", 13 * time.Hour, 1},
		{"5 hours", 5 * time.Hour, 0},
		{"the last minute", time.Minute, 0},
		{"already over", -time.Hour, 0},
	} {
		if got := DaysLeft(now.Add(c.left), now); got != c.want {
			t.Errorf("%s: DaysLeft = %d, want %d", c.name, got, c.want)
		}
	}
}
