package hold_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/hold"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An open hold stream ends once its session stops passing the sign-in checks:
// the member was removed from the org, their password changed, or the org's
// sign-in rules no longer let the session in. A session
// that still passes keeps its stream.
func TestIntegrationHoldStream_EndsWithTheSession(t *testing.T) {
	for _, tc := range []struct {
		name string
		end  func(t *testing.T, f *holdFixture)
		ends bool
	}{
		{"member removed", func(t *testing.T, f *holdFixture) {
			if err := f.q.DeleteMembership(context.Background(), db.DeleteMembershipParams{UserID: f.pm.ID, TenantID: f.tenant}); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"password changed", func(t *testing.T, f *holdFixture) {
			if _, err := f.pool.Exec(context.Background(), `UPDATE users SET password_changed_at = now() + interval '2 seconds' WHERE id = $1`, f.pm.ID); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"sign-in rule the session does not meet", func(t *testing.T, f *holdFixture) {
			if _, err := f.pool.Exec(context.Background(), `INSERT INTO sign_in_rules (tenant_id, scope, requirement) VALUES ($1, 'org', '2fa')`, f.tenant); err != nil {
				t.Fatal(err)
			}
		}, true},
		{"nothing changed", func(*testing.T, *holdFixture) {}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			f, cleanup := newHoldFixture(t)
			defer cleanup()
			feed := startListening(t, hold.NewFeed(), f.pool.Config().ConnConfig)
			subscribe(t, feed, f.job.ID)
			const every = 100 * time.Millisecond
			srv := httptest.NewServer(apptest.NewTestRouterWithSessionRecheck(f.pool, feed, every))
			defer srv.Close()
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()

			resp := streamRequest(t, ctx, srv, f, f.pm, f.job.ID)
			defer resp.Body.Close()
			if resp.StatusCode != http.StatusOK {
				t.Fatalf("stream answered %d", resp.StatusCode)
			}
			events := eventNames(resp)
			expectEvent(t, events, "connected")
			tc.end(t, f)

			ended := false
			timeout := time.After(testutil.Within)
			if !tc.ends {
				timeout = time.After(10 * every)
			}
		wait:
			for {
				select {
				case _, open := <-events:
					if !open {
						ended = true
						break wait
					}
				case <-timeout:
					break wait
				}
			}
			if ended != tc.ends {
				t.Errorf("stream ended = %v, want %v", ended, tc.ends)
			}
		})
	}
}
