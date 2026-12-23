package auth

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// UserExists checks whether a user ID exists in the database and returns what
// a session check needs from the user row. The caller passes this function
// when constructing the middleware so the auth package doesn't need to import
// the db package.
//
// pgx.ErrNoRows means the user is gone (401); any other error means the
// check could not run (503).
type UserExists func(ctx context.Context, id int64) (SessionUser, error)

// SessionUser is the user row as the session check reads it. Email feeds
// error-notice identity (auth.WithUserEmail → user_email in Honeybadger).
// A session token issued before SessionsEndedAt is refused: the last password
// or email change; the zero time means neither ever changed.
type SessionUser struct {
	Email           string
	SessionsEndedAt time.Time
}

// errSessionEnded is a session token issued before the user's last password
// or email change.
var errSessionEnded = errors.New("auth: session ended by a password or email change")

// checkSessionUser loads the token's user and refuses a token issued before
// their last password or email change. Token times are whole seconds, so a
// token issued in the second of the change is kept: the reset's own session
// is one.
func checkSessionUser(ctx context.Context, userExists UserExists, id int64, claims *Claims) (string, error) {
	u, err := userExists(ctx, id)
	if err != nil {
		return "", err
	}
	if !u.SessionsEndedAt.IsZero() && (claims.IssuedAt == nil || claims.IssuedAt.Unix() < u.SessionsEndedAt.Unix()) {
		return "", errSessionEnded
	}
	return u.Email, nil
}

// checkSessionUsers checks every user a browser session speaks for. Every
// reader of a browser session calls it, so none checks fewer. The email is
// the token user's. A demo visit's token user is the demo's guide and its
// sign-in time is the visitor's: the guide must exist, and the password check
// is the visitor's, whose own session leaving the demo returns to. An
// operator signed in as a member is the same: the member must exist, and the
// password check is the operator's.
func checkSessionUsers(ctx context.Context, userExists UserExists, claims *Claims) (string, error) {
	if !claims.Demo && !claims.AsUser() {
		return checkSessionUser(ctx, userExists, claims.UserID, claims)
	}
	user, err := userExists(ctx, claims.UserID)
	if err != nil {
		return "", err
	}
	if _, err := checkSessionUser(ctx, userExists, claims.RealUserID, claims); err != nil {
		return "", err
	}
	return user.Email, nil
}

// ErrTenantNotApproved is TenantActive's answer for an organization that may
// not use the app.
var ErrTenantNotApproved = errors.New("auth: organization not approved")

// TenantActive reports whether a tenant is usable (approved). It returns
// ErrTenantNotApproved when the tenant is NOT approved — self-serve signups
// sit in 'pending' until a platform operator approves them, and 'rejected'
// stays gated — and pgx.ErrNoRows when it does not exist. The middleware
// turns those into a 403 with code "org_pending" so the SPA routes to the
// awaiting-approval screen rather than logging the user out; any other error
// means the check could not run (503). Passed as a callback so auth needn't
// import db; pass nil to disable the check (used by unit tests).
//
// The TenantGate of an approved tenant names its kind: the middleware keeps
// the shared demo organization read-only and holds a vendor org to its
// client's status and its short allow-list (vendororg.go).
type TenantActive func(ctx context.Context, tenantID, userID int64) (TenantGate, error)

// writeCheckFailed answers a request whose credential could not be checked
// because the database failed: 503, so the client keeps its session and
// retries, rather than the 401 that signs it out.
func writeCheckFailed(w http.ResponseWriter, r *http.Request, err error) {
	logging.Error(r.Context(), err, "credential check failed", "auth-check-failed")
	httputil.ErrorCode(w, http.StatusServiceUnavailable, "unavailable", "The service is busy. Try again in a moment.")
}

// writeUserLookupError answers a failed UserExists check: 401 when the user is
// gone, 503 when the check could not run.
func writeUserLookupError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, errSessionEnded) {
		httputil.ErrorCode(w, http.StatusUnauthorized, "session_ended", "Your password was changed. Sign in again.")
		return
	}
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.Error(w, http.StatusUnauthorized, "user not found")
		return
	}
	writeCheckFailed(w, r, err)
}

// OAuthResolver resolves an OAuth access token. Same
// contract as PATResolver; wired from internal/oauthserver.
type OAuthResolver func(ctx context.Context, raw string) (*Claims, *PATInfo, error)

// Middleware returns a Chi-compatible middleware that validates JWT tokens
// and verifies the user still exists in the database.
// Checks Authorization header first, then falls back to the HttpOnly cookie.
//
// resolvePAT handles personal access tokens for machine clients. Pass
// nil to disable PAT authentication. The two credential paths are mutually
// exclusive: a bearer value carrying auth.PATPrefix is verified ONLY as a PAT
// and a failure is a flat 401 — it never falls through to JWT validation, so a
// bad PAT can't be probed against the JWT verifier.
func Middleware(jwtSecret string, userExists UserExists, tenantActive TenantActive, resolvePAT PATResolver, resolveOAuth OAuthResolver, opts ...MiddlewareOption) func(http.Handler) http.Handler {
	var cfg middlewareConfig
	for _, o := range opts {
		o(&cfg)
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			// Authorization header first, then HttpOnly cookie.
			token := tokenFromRequest(r)
			if token == "" {
				httputil.Error(w, http.StatusUnauthorized, "missing authorization")
				return
			}

			// PAT path — exclusive; never falls through to JWT.
			if IsPAT(token) {
				if resolvePAT == nil {
					httputil.Error(w, http.StatusUnauthorized, "access key authentication is not enabled")
					return
				}
				claims, info, err := resolvePAT(r.Context(), token)
				if err != nil {
					if !errors.Is(err, ErrInvalidPAT) {
						writeCheckFailed(w, r, err)
						return
					}
					httputil.Error(w, http.StatusUnauthorized, "invalid or expired access key")
					return
				}
				// Belt and braces. The resolver's query can only return a row
				// with a real tenant + membership role, so this should be
				// unreachable — but every downstream TenantIDFromContext caller
				// trusts a non-zero tenant, and that invariant is worth an
				// explicit guard rather than an implicit one.
				if claims.TenantID == 0 || claims.Role == "" {
					httputil.Error(w, http.StatusUnauthorized, "invalid or expired access key")
					return
				}
				r, ok := checkTenantActive(w, r, tenantActive, claims, false, false, nil)
				if !ok {
					return
				}
				if !patRequestAllowed(r, info) {
					WriteReadOnlyKey(w)
					return
				}
				// WithUserEmail: PAT requests carry the owner's email so error
				// notices show user_email, same as the session-JWT path below.
				ctx := WithUserEmail(WithPATInfo(WithClaims(r.Context(), claims), info), info.UserEmail)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			// OAuth access-token path — exclusive like the
			// PAT path, and AUDIENCE-BOUND: these tokens exist to let Claude /
			// ChatGPT call /mcp on a user's behalf and are valid nowhere else.
			if strings.HasPrefix(token, OAuthAccessPrefix) {
				if resolveOAuth == nil {
					httputil.Error(w, http.StatusUnauthorized, "token authentication is not enabled")
					return
				}
				if r.URL.Path != "/mcp" {
					httputil.Error(w, http.StatusUnauthorized, "this token is only valid for the MCP endpoint")
					return
				}
				claims, info, err := resolveOAuth(r.Context(), token)
				if err != nil {
					if !errors.Is(err, ErrInvalidOAuthToken) {
						writeCheckFailed(w, r, err)
						return
					}
					httputil.Error(w, http.StatusUnauthorized, "invalid or expired token")
					return
				}
				if claims.TenantID == 0 || claims.Role == "" {
					httputil.Error(w, http.StatusUnauthorized, "invalid or expired token")
					return
				}
				r, ok := checkTenantActive(w, r, tenantActive, claims, false, false, nil)
				if !ok {
					return
				}
				ctx := WithUserEmail(WithPATInfo(WithClaims(r.Context(), claims), info), info.UserEmail)
				next.ServeHTTP(w, r.WithContext(ctx))
				return
			}

			claims, err := validateSession(r.Context(), token, jwtSecret)
			if err != nil {
				writeSessionInvalid(w, err)
				return
			}

			// Org-scope guard: every route behind this middleware is
			// org-scoped. An identity token (no org selected yet) must go pick an
			// org first. This single check is why the ~hundreds of downstream
			// TenantIDFromContext/RoleFromContext callers can trust a real tenant.
			if claims.Scope != ScopeTenant || claims.TenantID == 0 {
				httputil.Error(w, http.StatusForbidden, "select an organization")
				return
			}

			// Verify the user still exists — a deleted user's JWT should not work
			email, err := checkSessionUsers(r.Context(), userExists, claims)
			if err != nil {
				writeUserLookupError(w, r, err)
				return
			}

			// Pending-gate: a self-serve org sits in 'pending' until a
			// platform operator approves it. Checked per-request so approval takes
			// effect without a re-login.
			// A vendor member's editor request may run in the client's org;
			// only for their own session, never when an operator impersonates.
			var work VendorWorkResolver
			if claims.OwnMembership() {
				work = cfg.vendorWork
			}
			r, ok := checkTenantActive(w, r, tenantActive, claims, true, claims.Demo, work)
			if !ok {
				return
			}
			// The session as signed in: a vendor member acting in the client's
			// org stays a member of the vendor org.
			session := *claims
			if a, acting := ActingVendorFromContext(r.Context()); acting {
				claims = actingClaims(claims, a)
			}

			ctx := WithUserEmail(WithClaims(r.Context(), claims), email)
			ctx = WithSessionCheck(ctx, cfg.sessionRecheck, func(ctx context.Context) (bool, error) {
				return sessionStillValid(ctx, userExists, tenantActive, &session)
			})
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// checkTenantActive runs the optional tenant-approval gate. Returns true to
// continue; on a non-approved tenant it writes a 403 org_pending and returns
// false. A nil callback (unit tests) always continues.
//
// It also holds the demo organization's read-only barrier, a read-only
// organization's barrier (readonly.go), the vendor org barrier and the
// customer barrier: every credential path passes here, so no route can write to
// the demo org or reach a vendor org by accident.
//
// session is a browser session token, whose tenant and role were copied
// from the membership when it was issued. The live membership decides
// instead: none, or one that does not count on this host (MembershipCounts),
// answers 401 membership_ended (the app signs out), and the live role
// replaces the token's. Two session tokens carry no membership of
// their own (Claims.OwnMembership): an operator's token for an org and a demo
// visit, which acts as the demo org's guide. An operator signed in as a member
// has the member's. PAT and OAuth tokens re-read the membership when they are
// resolved.
//
// demoToken is a demo visit: its tenant goes away when the demo organization
// is rebuilt, which answers demo_reset so the app can enter the new one.
//
// work, when set, lets a vendor org's member make the CAT editor's requests in
// the client's org while they hold a task there (see vendorwork.go); the
// grant goes on the request's context.
func checkTenantActive(w http.ResponseWriter, r *http.Request, tenantActive TenantActive, claims *Claims, session, demoToken bool, work VendorWorkResolver) (*http.Request, bool) {
	if tenantActive == nil {
		return r, true
	}
	gate, err := tenantActive(r.Context(), claims.TenantID, claims.UserID)
	if err != nil && !errors.Is(err, ErrTenantNotApproved) && !errors.Is(err, pgx.ErrNoRows) {
		writeCheckFailed(w, r, err)
		return r, false
	}
	if err != nil && demoToken {
		httputil.ErrorCode(w, http.StatusForbidden, "demo_reset", "The Playground was refreshed.")
		return r, false
	}
	if err != nil {
		httputil.ErrorCode(w, http.StatusForbidden, "org_pending", "your organization is awaiting approval")
		return r, false
	}
	if session && claims.OwnMembership() {
		if gate.MemberRole == "" || !sessionMembershipCounts(r.Context(), claims, gate.MemberRole) {
			httputil.ErrorCode(w, http.StatusUnauthorized, "membership_ended", "You are no longer a member of this organization.")
			return r, false
		}
		claims.Role = gate.MemberRole
		if missing := SignInShortfall(gate.SignInRequirements, claims.SignIn); signInRulesApply(claims) && missing != "" {
			writeSignInRequired(w, missing)
			return r, false
		}
	}
	if portalTeamGate(w, r, claims.Role, gate) {
		return r, false
	}
	// A vendor org answers its own blocked states first (vendorGate).
	if gate.MemberDisabled && gate.Kind != TenantKindVendor {
		writeMembershipDisabled(w)
		return r, false
	}
	if gate.ReadOnly && !readOnlyRequestAllowed(r) {
		writeOrgReadOnly(w)
		return r, false
	}
	if gate.Test {
		if !testOrgRequestAllowed(r) {
			writeTestOrgPeople(w)
			return r, false
		}
		r = r.WithContext(context.WithValue(r.Context(), testOrgKey{}, true))
	}
	switch gate.Kind {
	case TenantKindDemo:
		if !demoRequestAllowed(r) {
			writeDemoReadOnly(w)
			return r, false
		}
		r = r.WithContext(withDemo(r.Context()))
	case TenantKindVendor:
		if work != nil && gate.vendorUsable() && !vendorRequestAllowed(r) && vendorWorkRequest(r) {
			if vendorOnlineOnlyGate(w, r, gate) {
				return r, false
			}
			a, err := work(r.Context(), claims.TenantID, claims.UserID, r)
			switch {
			case err == nil:
				a.Write = r.Method != http.MethodGet && r.Method != http.MethodHead
				return r.WithContext(withActingVendor(r.Context(), a)), true
			case errors.Is(err, ErrNoVendorWork):
				httputil.ErrorCode(w, http.StatusForbidden, "vendor_task_required",
					"You can open this only while you have an open task on it.")
			default:
				writeCheckFailed(w, r, err)
			}
			return r, false
		}
		if vendorGate(w, r, gate) {
			return r, false
		}
		if gate.ClientTenantID != 0 {
			r = r.WithContext(withVendorOrg(r.Context(), VendorOrg{VendorTenantID: claims.TenantID, ClientTenantID: gate.ClientTenantID, AI: gate.AI, OnlineOnly: gate.OnlineOnly}))
		}
	}
	if customerGate(w, r, claims.Role, gate) {
		return r, false
	}
	// The gates after this one read the role from the claims: a customer by
	// either role goes on as a customer, so a demoted manager's old token
	// does not keep a manager's reach on the editor routes.
	if gate.MemberRole == RoleCustomer {
		claims.Role = RoleCustomer
	}
	return r, true
}

// MiddlewareOption adds an optional behaviour to Middleware.
type MiddlewareOption func(*middlewareConfig)

type middlewareConfig struct {
	vendorWork     VendorWorkResolver
	sessionRecheck time.Duration
}

// WithVendorWork lets a vendor org's members work their client's jobs in the
// CAT editor, as the resolver grants.
func WithVendorWork(res VendorWorkResolver) MiddlewareOption {
	return func(c *middlewareConfig) { c.vendorWork = res }
}

// RequireIdentity validates the JWT and verifies the user exists, but does NOT
// require an org to be selected. Used only by the org-picker endpoints
// (/auth/orgs, /auth/orgs/{id}/select, /auth/me) — an identity-scoped OR a
// tenant-scoped token both pass. Everything else must use Middleware.
//
// A tenant token carries the live role here too (memberRole): the profile
// and the instance-admin check read it. A tenant token whose membership is
// gone, or does not count on this host, counts as an identity token, so /me
// sends the app to the org picker, as for an organization that is gone. An operator's token for an org and a
// demo visit keep their token role, as in Middleware. An operator signed in
// as a member reaches only GET /me and the exit here.
func RequireIdentity(jwtSecret string, userExists UserExists, memberRole MemberRoleLookup) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token := tokenFromRequest(r)
			if token == "" {
				httputil.Error(w, http.StatusUnauthorized, "missing authorization")
				return
			}
			claims, err := validateSession(r.Context(), token, jwtSecret)
			if err != nil {
				writeSessionInvalid(w, err)
				return
			}
			email, err := checkSessionUsers(r.Context(), userExists, claims)
			if err != nil {
				writeUserLookupError(w, r, err)
				return
			}
			if claims.Scope == ScopeTenant && claims.OwnMembership() {
				role, err := memberRole(r.Context(), claims.TenantID, claims.UserID)
				if err == nil && !sessionMembershipCounts(r.Context(), claims, role) {
					err = pgx.ErrNoRows
				}
				switch {
				case errors.Is(err, pgx.ErrNoRows) && claims.AsUser():
					// Never an identity token for the member: the operator's
					// session must not reach the member's other orgs.
					httputil.ErrorCode(w, http.StatusUnauthorized, "membership_ended", "You are no longer a member of this organization.")
					return
				case errors.Is(err, pgx.ErrNoRows):
					claims = &Claims{RegisteredClaims: claims.RegisteredClaims, UserID: claims.UserID, Scope: ScopeIdentity}
				case err != nil:
					writeCheckFailed(w, r, err)
					return
				default:
					claims.Role = NormalizeRole(role)
				}
			}
			// A demo visit acts as the demo org's guide, so the identity routes
			// (profile, org list, new org, platform) would act on the guide:
			// only reading the profile and leaving the demo are allowed.
			if claims.Demo && !demoIdentityAllowed(r) {
				writeDemoReadOnly(w)
				return
			}
			// The same holds for an operator signed in as a member.
			if claims.AsUser() && !asUserIdentityAllowed(r) {
				writeAsUserRefused(w)
				return
			}
			ctx := WithUserEmail(WithClaims(r.Context(), claims), email)
			next.ServeHTTP(w, r.WithContext(ctx))
		})
	}
}

// MemberRoleLookup returns a user's role in an org; pgx.ErrNoRows when they
// are not a member. Passed in so auth needn't import the wiring.
type MemberRoleLookup func(ctx context.Context, tenantID, userID int64) (string, error)

// Optional runs mw only when the request carries a credential. A request
// without one passes through anonymous (empty role); a request with a bad one
// still gets mw's 401. For content that is public but filtered per role.
func Optional(mw func(http.Handler) http.Handler) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		authed := mw(next)
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if tokenFromRequest(r) == "" {
				next.ServeHTTP(w, r)
				return
			}
			authed.ServeHTTP(w, r)
		})
	}
}

// tokenFromRequest extracts the JWT from the Authorization header, falling back
// to the HttpOnly cookie. Shared by Middleware and RequireIdentity.
func tokenFromRequest(r *http.Request) string {
	if header := r.Header.Get("Authorization"); header != "" {
		if t, ok := strings.CutPrefix(header, "Bearer "); ok && t != "" {
			return t
		}
	}
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		return c.Value
	}
	return ""
}

// RequireRole returns middleware that checks the user's role from JWT claims.
// Returns 403 if the user's role is not in the allowed set.
// Must be chained after Middleware (which populates claims in context).
func RequireRole(allowed ...string) func(http.Handler) http.Handler {
	set := make(map[string]bool, len(allowed))
	for _, r := range allowed {
		set[r] = true
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			role := RoleFromContext(r.Context())
			if !set[role] {
				httputil.Error(w, http.StatusForbidden, "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
