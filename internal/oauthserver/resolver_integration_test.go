package oauthserver_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// The resolver checks expiry, membership and deactivation on every request.
// Each case starts from a fresh grant, proves it works (200), changes one
// thing in the database, and expects 401.
func TestIntegrationOAuthResolverLiveChecks(t *testing.T) {
	cases := []struct {
		name    string
		breakIt func(t *testing.T, f *fixture)
	}{
		{"access token expired", func(t *testing.T, f *fixture) {
			if _, err := f.pool.Exec(context.Background(),
				`UPDATE oauth_tokens SET access_expires_at = now() - interval '1 minute' WHERE user_id = $1`,
				f.owner.ID); err != nil {
				t.Fatal(err)
			}
		}},
		{"membership removed", func(t *testing.T, f *fixture) {
			if _, err := f.pool.Exec(context.Background(),
				`DELETE FROM memberships WHERE user_id = $1 AND tenant_id = $2`,
				f.owner.ID, f.tenantA.ID); err != nil {
				t.Fatal(err)
			}
		}},
		{"user deactivated", func(t *testing.T, f *fixture) {
			if _, err := f.pool.Exec(context.Background(),
				`UPDATE users SET deactivated_at = now() WHERE id = $1`, f.owner.ID); err != nil {
				t.Fatal(err)
			}
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			f := newFixture(t)
			tp, _ := f.exchange(f.authorize("read", f.tenantA.ID), verifier)
			if rec := f.mcp(tp.Access); rec.Code != http.StatusOK {
				t.Fatalf("control: token refused before the change: %d %s", rec.Code, rec.Body.String())
			}
			tc.breakIt(t, f)
			if rec := f.mcp(tp.Access); rec.Code != http.StatusUnauthorized {
				t.Fatalf("token still accepted after %q: %d %s", tc.name, rec.Code, rec.Body.String())
			}
		})
	}
}

// The role comes from the membership at request time, not from the grant.
func TestIntegrationOAuthResolverRoleIsLive(t *testing.T) {
	f := newFixture(t)
	tp, _ := f.exchange(f.authorize("write", f.tenantA.ID), verifier)
	role := func() string {
		rec := f.mcp(tp.Access)
		if rec.Code != http.StatusOK {
			t.Fatalf("mcp: %d %s", rec.Code, rec.Body.String())
		}
		var echo struct {
			Role string `json:"role"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &echo); err != nil {
			t.Fatal(err)
		}
		return echo.Role
	}
	if got := role(); got != "owner" {
		t.Fatalf("role before change = %q, want owner", got)
	}
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE memberships SET role = 'linguist' WHERE user_id = $1 AND tenant_id = $2`,
		f.owner.ID, f.tenantA.ID); err != nil {
		t.Fatal(err)
	}
	if got := role(); got != "linguist" {
		t.Fatalf("role after change = %q, want linguist", got)
	}
}
