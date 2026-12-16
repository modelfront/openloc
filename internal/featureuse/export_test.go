package featureuse

import "time"

// SetNow makes the counter count on the days now gives.
func (c *Counter) SetNow(now func() time.Time) { c.now = now }

// Background is every background call, as "METHOD pattern".
func Background() []string {
	out := make([]string, 0, len(background))
	for k := range background {
		out = append(out, k)
	}
	return out
}
