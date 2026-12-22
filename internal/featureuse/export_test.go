package featureuse

import "time"

// SetNow makes the counter count on the days now gives.
func (c *Counter) SetNow(now func() time.Time) { c.now = now }

// ListedCalls is every call the lists name, as "METHOD pattern".
func ListedCalls() []string {
	var out []string
	for _, list := range []map[string]bool{background, noUses, readUses} {
		for call := range list {
			out = append(out, call)
		}
	}
	return out
}
