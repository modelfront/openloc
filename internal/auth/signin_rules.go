package auth

import (
	"context"
	"net/http"
	"slices"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Sign-in rules: an organization asks everyone, its team, its customers or
// one vendor org's members to sign in with two-step sign-in or with one
// provider. The rules live in sign_in_rules; the sign_in_requirements
// function says which cover one member. Every browser-session request in the
// organization is checked (checkTenantActive), and so are the app
// connections an MCP client asks for. Access keys and app tokens already
// made keep working.

// Requirements a sign-in rule sets (sign_in_rules.requirement).
const (
	RequireTwoStep   = "2fa" // two-step sign-in, Google or Microsoft
	RequireGoogle    = SignInGoogle
	RequireMicrosoft = SignInMicrosoft
)

// SignInShortfall is the requirement a session signed in with method misses,
// "" when it meets them all. A provider requirement comes first: signing in
// with that provider meets a 2fa requirement too. An unknown requirement is
// never met.
func SignInShortfall(requirements []string, method string) string {
	for _, req := range requirements {
		switch req {
		case RequireTwoStep:
		case RequireGoogle, RequireMicrosoft:
			if method != req {
				return req
			}
		default:
			return req
		}
	}
	if slices.Contains(requirements, RequireTwoStep) && !strongSignIn(method) {
		return RequireTwoStep
	}
	return ""
}

// signInRulesApply reports whether the org's sign-in rules check this
// session: the member's own session. A platform operator's session in the
// org (as the org, or as one member) is not checked: the operator's sign-in
// is not the member's.
func signInRulesApply(c *Claims) bool {
	return c.OwnMembership() && !c.Impersonated
}

// strongSignIn reports a sign-in that meets a 2fa requirement: Google and
// Microsoft check a second factor of their own.
func strongSignIn(method string) bool {
	return method == SignInTwoStep || method == SignInGoogle || method == SignInMicrosoft
}

// writeSignInRequired answers a request whose session does not meet the
// organization's sign-in rules. The app reads what is missing from /me.
func writeSignInRequired(w http.ResponseWriter, missing string) {
	msg := "This organization requires two-step sign-in."
	switch missing {
	case RequireGoogle:
		msg = "This organization requires you to sign in with Google."
	case RequireMicrosoft:
		msg = "This organization requires you to sign in with Microsoft."
	}
	httputil.ErrorCode(w, http.StatusForbidden, "sign_in_required", msg)
}

// SignInMissing is what the session lacks to reach tenantID under its
// sign-in rules, "" when nothing.
func SignInMissing(ctx context.Context, q db.Querier, tenantID, userID int64, method string) (string, error) {
	reqs, err := q.GetSignInRequirements(ctx, db.GetSignInRequirementsParams{TenantID: tenantID, UserID: userID})
	if err != nil {
		return "", err
	}
	return SignInShortfall(reqs, method), nil
}
