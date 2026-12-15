package auth

import "testing"

// Only a well-formed email-change state starts a change; a sign-in state, an
// invite state or a damaged one never does.
func TestParseEmailChangeState(t *testing.T) {
	for _, c := range []struct {
		state string
		ok    bool
		user  int64
		back  string
	}{
		{"ec.s.42.abc", true, 42, "/settings"},
		{"ec.o.7.abc-_", true, 7, "/select-org"},
		{"abcdef", false, 0, ""},
		{"abcdef:invite-token", false, 0, ""},
		{"ec.x.42.abc", false, 0, ""},
		{"ec.s.0.abc", false, 0, ""},
		{"ec.s.-3.abc", false, 0, ""},
		{"ec.s.abc", false, 0, ""},
		{"ec.s.4x.abc", false, 0, ""},
	} {
		got, ok := parseEmailChangeState(c.state)
		if ok != c.ok || (ok && (got.userID != c.user || got.backPath() != c.back)) {
			t.Errorf("%q: %+v %v, want user %d back %q ok %v", c.state, got, ok, c.user, c.back, c.ok)
		}
	}
}
