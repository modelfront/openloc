package auth

import (
	"context"
	"net/http"
	"slices"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/portalhost"
)

// MembershipCounts reports whether a membership with role opens its
// organization on the host the request came to. The app's own host, on a
// server whose Portal has another, is for the team alone: a customer there is
// a person without that organization.
func MembershipCounts(ctx context.Context, role string) bool {
	return !portalhost.OnTeamApp(ctx) || NormalizeRole(role) != RoleCustomer
}

// sessionMembershipCounts is MembershipCounts for a session's membership. A
// platform operator signed in as a customer keeps the session on the app's
// host: the platform pages, where support starts and leaves it, are there.
func sessionMembershipCounts(ctx context.Context, claims *Claims, role string) bool {
	return claims.AsUser() || MembershipCounts(ctx, role)
}

// MembershipsHere lists the person's organizations that count on the host the
// request came to.
func MembershipsHere(ctx context.Context, q db.Querier, userID int64) ([]db.ListMembershipsWithTenantRow, error) {
	orgs, err := q.ListMembershipsWithTenant(ctx, userID)
	if err != nil {
		return nil, err
	}
	return slices.DeleteFunc(orgs, func(o db.ListMembershipsWithTenantRow) bool { return !MembershipCounts(ctx, o.Role) }), nil
}

// MembershipHere is the person's membership of one organization;
// pgx.ErrNoRows without one that counts on the host the request came to.
func MembershipHere(ctx context.Context, q db.Querier, userID, tenantID int64) (db.Membership, error) {
	m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: tenantID})
	if err == nil && !MembershipCounts(ctx, m.Role) {
		return db.Membership{}, pgx.ErrNoRows
	}
	return m, err
}

// portalHostAccount are the routes of the Portal's own host that carry no
// organization, or serve every person: signing in, the account, joining the
// Portal, notifications and the app's own start-up calls. Creating or setting
// up an organization, the Playground, the test organization and the platform
// pages stay on the app's host.
var portalHostAccount = []routeRule{
	rule("GET", `^/api/config$`),
	rule("POST", `^/api/errtrack/v1/notices/js$`),
	rule("GET", `^/api/auth/config$`),
	rule("POST", `^/api/auth/(logout|login|login/two-step|dev-login|accept-invite|signup|signup/verify|forgot-password|reset-password)$`),
	rule("GET", `^/api/auth/(google|microsoft)(/callback)?$`),
	rule("GET PATCH", `^/api/auth/me$`),
	rule("GET POST", `^/api/auth/email-change$`),
	rule("POST", `^/api/auth/email-change/confirm$`),
	rule("GET", `^/api/auth/two-step$`),
	rule("POST", `^/api/auth/two-step/(setup|enable|verify|disable)$`),
	rule("GET", `^/api/auth/orgs$`),
	rule("POST", `^/api/auth/orgs/\d+/select$`),
	rule("POST", `^/api/auth/invites/[^/]+/join$`),
	rule("POST", `^/api/auth/portal/(join|request)$`),
	rule("GET", `^/api/invites/lookup/[^/]+$`),
	rule("GET", `^/api/notifications/?$`),
	rule("GET", `^/api/notifications/(count|stream)$`),
	rule("POST", `^/api/notifications/read-all$`),
	rule("PATCH", `^/api/notifications/\d+/read$`),
	rule("GET PUT", `^/api/notification-preferences/?$`),
	// The page an organization that must still accept the Store Terms is held
	// on: accepting takes an owner or admin.
	rule("GET", `^/api/store-terms$`),
	rule("POST", `^/api/store-terms/accept$`),
	rule("GET", `^/api/dev/outbox$`), // mounted on dev and test servers only
}

// portalHostTeam is what a member who is not a customer may call there: the
// Translate page and their own account.
var portalHostTeam = slices.Concat(portalHostAccount, portalPages)

// portalHostAll is every route the Portal's host serves.
var portalHostAll = slices.Concat(portalHostTeam, customerProjects)

// PortalHostRoutes answers 404 on the Portal's own host to every API, MCP and
// OAuth path outside portalHostAll, so a route added later is not there until
// it joins a list. Other paths are the app's pages and files.
func PortalHostRoutes(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if portalhost.OnPortal(r.Context()) && serverPath(routedPath(r)) && !routeAllowed(portalHostAll, r) {
			httputil.NotFound(w, "endpoint")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// serverPath reports a path the server answers itself, not a page of the app
// ("/api" alone is a page of the app, so it does not count).
func serverPath(p string) bool {
	return p == "/mcp" || strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/mcp/") ||
		strings.HasPrefix(p, "/oauth/") || strings.HasPrefix(p, "/.well-known/")
}

// portalTeamGate answers 404 on the Portal's own host to a member who is not
// a customer and asks for a customer's project routes, and reports whether it
// did: with a team role those reach the whole organization's work, which
// belongs on the app's host.
func portalTeamGate(w http.ResponseWriter, r *http.Request, credentialRole string, g TenantGate) bool {
	if !portalhost.OnPortal(r.Context()) || credentialRole == RoleCustomer || g.MemberRole == RoleCustomer || routeAllowed(portalHostTeam, r) {
		return false
	}
	httputil.NotFound(w, "endpoint")
	return true
}

// PortalHostOnly answers 404 on the app's host once the Portal has its own:
// nobody becomes a customer where customers have no organization.
func PortalHostOnly(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if portalhost.OnTeamApp(r.Context()) {
			httputil.NotFound(w, "endpoint")
			return
		}
		next.ServeHTTP(w, r)
	})
}

// signInPage is the sign-in page of the host the request came to.
func signInPage(ctx context.Context) string {
	if portalhost.OnPortal(ctx) {
		return portalSignInPath
	}
	return "/login"
}

// here is where a redirect to path goes: the same page of the host the request
// came to.
func (h *Handler) here(ctx context.Context, path string) string {
	return h.hosts.Of(ctx) + path
}
