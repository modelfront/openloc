package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/golang-jwt/jwt/v5"
	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/portalhost"
)

// Token scopes. A "tenant" token carries a selected org + role and
// grants access to org-scoped routes. An "identity" token proves who you are
// but has NOT selected an org yet — it can only reach the org-list / org-select
// endpoints (the Slack-style "pick your workspace" step).
const (
	ScopeTenant   = "tenant"
	ScopeIdentity = "identity"
)

// identityTokenExpiry bounds how long the un-selected identity token lives. It's
// short — the user is expected to pick an org promptly after authenticating.
const identityTokenExpiry = 15 * time.Minute

// Claims extends JWT standard claims with tenant, user, and role identity.
// For an identity-scoped token, TenantID is 0 and Role is empty.
type Claims struct {
	jwt.RegisteredClaims
	TenantID int64  `json:"tenant_id"`
	UserID   int64  `json:"user_id"`
	Role     string `json:"role"`
	Scope    string `json:"scope"`
	// Impersonated marks a platform-operator "log in as org" token:
	// the caller is inside an org they don't belong to. The platform operator
	// surface is hidden/refused for such tokens so the operator experiences the
	// org as its owner would, and can't manage the platform mid-impersonation.
	Impersonated bool `json:"imp,omitempty"`
	// Demo marks a visit to the shared demo organization.
	// UserID is then the demo org's guide; RealUserID and RealTenantID are the
	// visitor and the org they came from, which leaving the demo returns to.
	// After ValidateToken of an impersonation token for a member, RealUserID
	// is the operator and UserID the member (AsUser).
	Demo         bool  `json:"demo,omitempty"`
	RealUserID   int64 `json:"ruid,omitempty"`
	RealTenantID int64 `json:"rtid,omitempty"`
	// AsUserID is the member a platform operator signed in as (see
	// GenerateUserImpersonationToken).
	AsUserID int64 `json:"asu,omitempty"`
	// SignIn is how the person signed in (SignInPassword, SignInTwoStep,
	// SignInGoogle, SignInMicrosoft); every token minted from the session
	// keeps it. Empty meets no sign-in rule.
	SignIn string `json:"sim,omitempty"`
	// Portal marks a session made on the Portal's own host. Each host accepts
	// only its own sessions; a token without the mark is the app's.
	Portal bool `json:"ptl,omitempty"`
}

// How a session's person signed in (Claims.SignIn).
const (
	SignInPassword  = "password"
	SignInTwoStep   = "2fa" // a password and an authenticator code or backup code
	SignInGoogle    = "google"
	SignInMicrosoft = "microsoft"
)

// Session is the sign-in a token continues: when and how the person signed
// in. A token minted from another session (SessionOf) keeps both, so asking
// for a new token never makes a session younger than a password change, nor
// stronger than its sign-in.
type Session struct {
	At     time.Time // zero: now
	Method string
	Portal bool // the request came to the Portal's own host
}

// NewSession is a sign-in that happens now, on the host the request came to.
func NewSession(ctx context.Context, method string) Session {
	return Session{Method: method, Portal: portalhost.OnPortal(ctx)}
}

// SessionOf is the sign-in behind the request's session token; without one
// only the request's host is known.
func SessionOf(ctx context.Context) Session {
	s := NewSession(ctx, "")
	c, ok := ClaimsFromContext(ctx)
	if !ok || c == nil {
		return s
	}
	s.Method = c.SignIn
	if c.IssuedAt != nil {
		s.At = c.IssuedAt.Time
	}
	return s
}

// GenerateToken creates a signed HS256 tenant-scoped JWT (org selected).
func GenerateToken(userID, tenantID int64, role, secret string, expiry time.Duration) (string, error) {
	return GenerateTokenSince(Session{}, userID, tenantID, role, secret, expiry)
}

// GenerateTokenSince is GenerateToken for a session that continues an earlier
// one (SessionOf the request that asks) or starts now (NewSession), so the
// new token is as old as the sign-in, a password change ends it too, and it
// keeps the sign-in method.
func GenerateTokenSince(since Session, userID, tenantID int64, role, secret string, expiry time.Duration) (string, error) {
	return signClaims(Claims{
		TenantID: tenantID,
		UserID:   userID,
		Role:     role,
		Scope:    ScopeTenant,
	}, secret, expiry, since)
}

// GenerateImpersonationToken is GenerateToken for a platform operator entering
// an org they're not a member of. Identical to a normal tenant token
// but flagged Impersonated so the platform surface is suppressed.
func GenerateImpersonationToken(since Session, userID, tenantID int64, role, secret string, expiry time.Duration) (string, error) {
	return signClaims(Claims{
		TenantID:     tenantID,
		UserID:       userID,
		Role:         role,
		Scope:        ScopeTenant,
		Impersonated: true,
	}, secret, expiry, since)
}

// GenerateUserImpersonationToken is a tenant token for a platform operator
// signed in as one member of an org. On the wire user_id is the operator and
// asu the member: a server that does not know asu reads an operator's own
// "log in as org" token, never a session of the member's. ValidateToken
// turns it round: UserID is the member, so the session has the member's
// access and records the member's actions, and RealUserID is the operator,
// whose sign-in the session continues.
func GenerateUserImpersonationToken(since Session, operatorID, userID, tenantID int64, role, secret string, expiry time.Duration) (string, error) {
	return signClaims(Claims{
		TenantID:     tenantID,
		UserID:       operatorID,
		Role:         role,
		Scope:        ScopeTenant,
		Impersonated: true,
		AsUserID:     userID,
	}, secret, expiry, since)
}

// AsUser reports a platform operator signed in as one member of the org:
// after ValidateToken, UserID is that member and RealUserID the operator.
func (c *Claims) AsUser() bool { return c.Impersonated && c.AsUserID != 0 }

// OwnMembership reports a session whose token user is a member of the token's
// org, so the live membership decides its role. An operator in an org as
// itself and a demo visit hold none.
func (c *Claims) OwnMembership() bool { return !c.Demo && (!c.Impersonated || c.AsUser()) }

// demoTokenExpiry bounds a demo visit; the visitor enters again after it.
const demoTokenExpiry = 4 * time.Hour

// GenerateDemoToken is a tenant token for the demo organization, acting as its
// guide on behalf of realUserID, who came from realTenantID (0: no org chosen).
func GenerateDemoToken(since Session, guideID, demoTenantID, realUserID, realTenantID int64, secret string) (string, error) {
	return signClaims(Claims{
		TenantID:     demoTenantID,
		UserID:       guideID,
		Role:         RoleOwner,
		Scope:        ScopeTenant,
		Demo:         true,
		RealUserID:   realUserID,
		RealTenantID: realTenantID,
	}, secret, demoTokenExpiry, since)
}

// GenerateIdentityToken creates a short-lived identity-scoped JWT: the user is
// authenticated but has not yet chosen an org. It only unlocks the org-picker
// endpoints (see RequireIdentity).
func GenerateIdentityToken(userID int64, secret string) (string, error) {
	return GenerateIdentityTokenSince(Session{}, userID, secret)
}

// GenerateIdentityTokenSince is GenerateIdentityToken for a session that
// continues an earlier one; see GenerateTokenSince.
func GenerateIdentityTokenSince(since Session, userID int64, secret string) (string, error) {
	return signClaims(Claims{
		UserID: userID,
		Scope:  ScopeIdentity,
	}, secret, identityTokenExpiry, since)
}

// signClaims signs a session that expires expiry from now and continues the
// sign-in since (a zero time: now).
func signClaims(claims Claims, secret string, expiry time.Duration, since Session) (string, error) {
	now := time.Now()
	at := since.At
	if at.IsZero() {
		at = now
	}
	claims.SignIn = since.Method
	claims.Portal = since.Portal
	claims.RegisteredClaims = jwt.RegisteredClaims{
		IssuedAt:  jwt.NewNumericDate(at),
		ExpiresAt: jwt.NewNumericDate(now.Add(expiry)),
	}
	token := jwt.NewWithClaims(jwt.SigningMethodHS256, claims)
	return token.SignedString([]byte(secret))
}

// validateSession is ValidateToken for a request's session: errWrongHost for
// one made on the server's other host.
func validateSession(ctx context.Context, tokenString, secret string) (*Claims, error) {
	claims, err := ValidateToken(tokenString, secret)
	if err != nil {
		return nil, err
	}
	if claims.Portal != portalhost.OnPortal(ctx) {
		return nil, errWrongHost
	}
	return claims, nil
}

// errWrongHost: the session belongs to the server's other host.
var errWrongHost = errors.New("auth: the session was made on another host")

// writeSessionInvalid answers a session validateSession refused.
func writeSessionInvalid(w http.ResponseWriter, err error) {
	if errors.Is(err, errWrongHost) {
		httputil.ErrorCode(w, http.StatusUnauthorized, "session_ended", "Your session has ended. Sign in again.")
		return
	}
	httputil.Error(w, http.StatusUnauthorized, "invalid or expired token")
}

// ValidateToken parses and validates a JWT, returning the embedded claims. A
// request's session goes through validateSession.
func ValidateToken(tokenString, secret string) (*Claims, error) {
	token, err := jwt.ParseWithClaims(tokenString, &Claims{}, func(t *jwt.Token) (any, error) {
		if _, ok := t.Method.(*jwt.SigningMethodHMAC); !ok {
			return nil, fmt.Errorf("unexpected signing method: %v", t.Header["alg"])
		}
		return []byte(secret), nil
	})
	if err != nil {
		return nil, err
	}
	claims, ok := token.Claims.(*Claims)
	if !ok || !token.Valid {
		return nil, fmt.Errorf("invalid token")
	}
	claims.Role = NormalizeRole(claims.Role)
	if claims.AsUser() {
		claims.RealUserID, claims.UserID = claims.UserID, claims.AsUserID
	}
	return claims, nil
}

// SessionClaims validates the BROWSER session on a request — the HttpOnly
// cookie set at login, or a bearer JWT. Exists for handlers that live outside
// the authenticated /api group but still need to know who the browser is
// (the OAuth consent screen). PATs and OAuth access tokens
// are deliberately NOT accepted here: machine credentials must never drive a
// consent approval.
//
// It runs the user check auth.Middleware runs (users is SessionUserLookup):
// the user is active and the token is not older than their last password
// change, for the demo visitor too. Any error refuses the session; see
// ErrSessionCheckFailed for the one that still carries claims.
func SessionClaims(r *http.Request, secret string, users UserExists) (*Claims, error) {
	token := ""
	if c, err := r.Cookie(cookieName); err == nil && c.Value != "" {
		token = c.Value
	} else if h := r.Header.Get("Authorization"); strings.HasPrefix(h, "Bearer ") {
		token = strings.TrimPrefix(h, "Bearer ")
	}
	if token == "" || IsPAT(token) || strings.HasPrefix(token, OAuthAccessPrefix) {
		return nil, errors.New("auth: no browser session")
	}
	claims, err := validateSession(r.Context(), token, secret)
	if err != nil {
		return nil, err
	}
	if _, err := checkSessionUsers(r.Context(), users, claims); err != nil {
		if errors.Is(err, errSessionEnded) || errors.Is(err, pgx.ErrNoRows) {
			return nil, err
		}
		return claims, fmt.Errorf("%w: %w", ErrSessionCheckFailed, err)
	}
	return claims, nil
}

// ErrSessionCheckFailed is SessionClaims' answer when the user check could
// not run (the database failed). The unchecked claims come with it: a caller
// that only labels something may use them; one that grants anything refuses.
var ErrSessionCheckFailed = errors.New("auth: session check failed")

// activeUserGetter reads an active user row (db.Querier has it).
type activeUserGetter interface {
	GetActiveUser(ctx context.Context, id int64) (db.User, error)
}

// SessionUserLookup is the UserExists every reader of a browser session uses:
// the active user's email and last password or email change. pgx.ErrNoRows when the
// user is gone or deactivated.
func SessionUserLookup(q activeUserGetter) UserExists {
	return func(ctx context.Context, id int64) (SessionUser, error) {
		u, err := q.GetActiveUser(ctx, id)
		if err != nil {
			return SessionUser{}, err
		}
		return SessionUser{Email: u.Email, SessionsEndedAt: sessionsEndedAt(u)}, nil
	}
}

// sessionsEndedAt is the later of the user's last password and email change:
// a session issued before it is refused.
func sessionsEndedAt(u db.User) time.Time {
	if u.EmailChangedAt.Time.After(u.PasswordChangedAt.Time) {
		return u.EmailChangedAt.Time
	}
	return u.PasswordChangedAt.Time
}

// SignedInAt is when the person behind the request's session signed in: the
// issue time its token carries. Zero without a session.
func SignedInAt(ctx context.Context) time.Time {
	return SessionOf(ctx).At
}
