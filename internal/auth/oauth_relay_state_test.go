package auth

import "testing"

// A connector sign-in started on a branch host comes back to production,
// which forwards it to that host and to no other.
func TestOAuthRelay_SplitState(t *testing.T) {
	const path = "/api/integrations/sign-in/callback"
	prod := NewOAuthRelay("https://app.openloc.com", "", "app.openloc.com")
	branch := NewOAuthRelay("https://my-branch.app.openloc.com", "https://app.openloc.com", "app.openloc.com")
	if got := branch.RedirectURI(path); got != "https://app.openloc.com"+path {
		t.Errorf("branch redirect address = %q", got)
	}
	stamped := branch.StampState("s")
	if stamped == "s" || prod.StampState("s") != "s" {
		t.Errorf("stamped: branch %q, production %q", stamped, prod.StampState("s"))
	}
	for name, c := range map[string]struct {
		relay     OAuthRelay
		state     string
		elsewhere bool
		target    string
	}{
		"own state":            {prod, "s", false, ""},
		"branch at production": {prod, stamped, true, "https://my-branch.app.openloc.com" + path},
		"branch at itself":     {branch, stamped, false, ""},
		"unknown host":         {prod, "h=evil.example.com|s", true, ""},
	} {
		rest, elsewhere, target := c.relay.SplitState(c.state, path)
		if rest != "s" || elsewhere != c.elsewhere || target != c.target {
			t.Errorf("%s: %q, %v, %q", name, rest, elsewhere, target)
		}
	}
}
