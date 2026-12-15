package extension

import (
	"testing"
	"time"
)

// SetZipReadTimeout sets how long MarkStoreSigned waits for one zip, for
// the test.
func SetZipReadTimeout(t testing.TB, d time.Duration) {
	old := zipReadTimeout
	zipReadTimeout = d
	t.Cleanup(func() { zipReadTimeout = old })
}

// SandboxTenants lists the organizations rt holds exchange sandboxes for.
func SandboxTenants(rt *Runtime) []int64 {
	s := rt.sandboxes
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []int64
	for k := range s.sets {
		if k.rt == rt {
			out = append(out, k.tenant)
		}
	}
	return out
}
