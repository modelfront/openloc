package appstore

import (
	"testing"
	"time"

	"openloc/pkg/storeapi"
)

// The Store page's trial line counts days to the nearest day, and says "less
// than a day" in the last half day, never "0 days".
func TestAccessLine_TrialDaysLeft(t *testing.T) {
	now := time.Date(2026, 12, 20, 21, 19, 0, 0, time.UTC)
	for _, c := range []struct {
		left time.Duration
		want string
	}{
		{2*24*time.Hour + time.Hour, "Trial, 2 days left. Talk to us for a license."},
		{13 * time.Hour, "Trial, 1 day left. Talk to us for a license."},
		{5 * time.Hour, "Trial, less than a day left. Talk to us for a license."},
	} {
		end := now.Add(c.left)
		a := access{state: storeapi.StateTrial, latest: &storeapi.Access{State: storeapi.StateTrial, AccessEndsAt: &end}}
		if got := a.line(now); got != c.want {
			t.Errorf("%v left: line = %q, want %q", c.left, got, c.want)
		}
	}
}
