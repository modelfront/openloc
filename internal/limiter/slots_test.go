package limiter

import (
	"context"
	"errors"
	"testing"
	"time"
)

// A key's callers stay within its slots and do not hold up another key's;
// those that share a total also stay within it.
func TestSlots(t *testing.T) {
	s, all := NewSlots(1), make(chan struct{}, 2)
	take := func(key string, all chan struct{}) func() {
		t.Helper()
		release, err := s.Take(t.Context(), key, all)
		if err != nil {
			t.Fatal(err)
		}
		return release
	}
	full := func(why, key string) {
		t.Helper()
		ctx, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
		defer cancel()
		if _, err := s.Take(ctx, key, all); !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("%s: %v, want a wait until the deadline", why, err)
		}
	}
	a := take("a", all)
	full("a second caller of one key", "a")
	b := take("b", all)
	full("a third caller of the total", "c")
	take("c", nil)() // the wait for the total gave c's slot back
	a()
	take("c", all)()
	b()
	take("a", all)()
	if len(all) != 0 {
		t.Errorf("%d slots of the total still taken", len(all))
	}
}
