package auth

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/logging"
)

// DefaultSessionRecheck is how often an open stream re-checks its browser
// session: a removed member's or a reset password's stream ends within it.
const DefaultSessionRecheck = 30 * time.Second

type sessionWatchKey struct{}

// sessionWatch re-runs a browser session's sign-in checks.
type sessionWatch struct {
	every time.Duration
	valid func(context.Context) (bool, error)
}

// WithSessionCheck attaches a browser session's re-check to ctx: valid runs
// every `every` while a stream that called SessionEnded stays open.
// auth.Middleware attaches one to every browser-session request.
func WithSessionCheck(ctx context.Context, every time.Duration, valid func(context.Context) (bool, error)) context.Context {
	if every <= 0 {
		every = DefaultSessionRecheck
	}
	return context.WithValue(ctx, sessionWatchKey{}, sessionWatch{every: every, valid: valid})
}

// SessionEnded returns a channel that closes once the request's browser
// session stops passing the checks auth.Middleware ran on it: the user is
// gone, their password changed after the token was issued, the org is closed,
// they are no longer a member, or the org's sign-in rules no longer let the
// session in. It is re-checked from the database, so it
// sees a change made on any replica. A request without a browser session
// (PAT, OAuth, no middleware) gets a channel that never closes. Long-lived
// streams select on it and end; EventSource then reconnects through the
// middleware, which refuses the session.
func SessionEnded(ctx context.Context) <-chan struct{} {
	w, ok := ctx.Value(sessionWatchKey{}).(sessionWatch)
	if !ok {
		return nil
	}
	ended := make(chan struct{})
	go func() {
		t := time.NewTicker(w.every)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				ok, err := w.valid(ctx)
				if err != nil {
					// A failed check keeps the stream: an outage must not
					// sign everyone's streams out.
					if ctx.Err() == nil {
						logging.Warn(ctx, err, "session re-check failed", "session-recheck-failed")
					}
					continue
				}
				if !ok {
					close(ended)
					return
				}
			}
		}
	}()
	return ended
}

// sessionStillValid re-runs the browser-session checks of Middleware without
// writing a response.
func sessionStillValid(ctx context.Context, userExists UserExists, tenantActive TenantActive, claims *Claims) (bool, error) {
	if _, err := checkSessionUsers(ctx, userExists, claims); err != nil {
		if errors.Is(err, errSessionEnded) || errors.Is(err, pgx.ErrNoRows) {
			return false, nil
		}
		return false, err
	}
	if tenantActive == nil {
		return true, nil
	}
	gate, err := tenantActive(ctx, claims.TenantID, claims.UserID)
	if errors.Is(err, ErrTenantNotApproved) || errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if claims.OwnMembership() && (gate.MemberRole == "" || !sessionMembershipCounts(ctx, claims, gate.MemberRole) || (signInRulesApply(claims) && SignInShortfall(gate.SignInRequirements, claims.SignIn) != "")) {
		return false, nil
	}
	return !gate.MemberDisabled && !(gate.Kind == TenantKindVendor && gate.VendorDisabled), nil
}

// WithSessionRecheck sets how often an open stream re-checks its browser
// session (DefaultSessionRecheck when unset).
func WithSessionRecheck(every time.Duration) MiddlewareOption {
	return func(c *middlewareConfig) { c.sessionRecheck = every }
}
