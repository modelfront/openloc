package auth

import (
	"context"
	"net/http"

	"openloc/internal/httputil"
)

// A vendor organization works for one client org and may do very little:
// manage its own members, see its tasks and the (empty) project list, keep
// dashboards of its own work, read notifications, docs, the About page and the
// language list, keep personal settings, report issues, use the MCP server
// with their own access keys and the assistant on their own AI key. The barrier in
// checkTenantActive refuses everything else, on every credential path, so a
// route added later stays closed to vendor orgs until it joins
// vendorAllowed. /api/v1 is closed.

// TenantGate is what the per-request tenant gate knows about the selected
// organization once it is approved.
type TenantGate struct {
	Kind string
	// ClientTenantID is a vendor org's client org; 0 for any other org.
	ClientTenantID int64
	// ClientActive reports, for a vendor org, whether its client org is
	// approved. A vendor org works only while its client does.
	ClientActive bool
	// VendorDisabled reports, for a vendor org, that its client turned it off
	// (vendoraccess): nobody there may use it.
	VendorDisabled bool
	// MemberDisabled reports that the org disabled the caller's membership:
	// by hand, or in a vendor org for disuse (vendoridle).
	MemberDisabled bool
	// MemberRole is the caller's live membership role in the org ("" when
	// the caller has none, e.g. an operator or a demo visitor).
	MemberRole string
	// AI is what the client lets a vendor org do with AI channels.
	AI VendorAIAccess
	// OnlineOnly: the client keeps a vendor org's work in the CAT editor, so
	// no file of its jobs leaves the app (vendorDownloadRoutes, the MCP
	// export tools).
	OnlineOnly bool
	// SignInRequirements is what the org's sign-in rules ask of the caller
	// (signin_rules.go).
	SignInRequirements []string
	// ReadOnly: on a server we host and share, the org's trial or license
	// ended; a vendor org follows its client, a test organization its
	// organization (readonly.go).
	ReadOnly bool
	// Test: the org is a test organization (testorg.go).
	Test bool
}

// VendorAIAccess is what a client lets one of its vendor orgs do with AI
// channels: use the MCP server, use the in-app assistant, and change the
// client's jobs through either (off: they only read them). The CAT editor
// is not an AI channel and is never limited by these.
type VendorAIAccess struct {
	MCP       bool `json:"mcp"`
	Assistant bool `json:"assistant"`
	Edits     bool `json:"edits"`
}

// vendorAllowed is the whole surface of a vendor org. Path ids are numeric,
// as every handler behind them parses them.
var vendorAllowed = []routeRule{
	rule("", `^/api/auth/`),
	rule("GET", `^/api/members$`),
	rule("GET", `^/api/members/page$`),
	rule("GET", `^/api/members/facets$`),
	rule("GET", `^/api/members/\d+$`),
	rule("PUT", `^/api/members/\d+/(role|limits|status)$`),
	rule("DELETE", `^/api/members/\d+$`),
	rule("POST", `^/api/members/\d+/(enable|disable|two-step/reset)$`),
	rule("", `^/api/invites/?$`),
	rule("GET", `^/api/invites/accepted$`),
	rule("", `^/api/invites/\d+(/resend)?$`),
	rule("GET PUT", `^/api/users/\d+/language-pairs$`),
	rule("GET", `^/api/languages$`),
	rule("GET", `^/api/tasks(/steps)?$`),
	rule("GET", `^/api/vendor-work/(projects(/\d+(/analyses)?)?|tasks|tasks/(ready|answer|returned)-count|internal-comments|candidates|limit-options|analyses/\d+(/export)?)$`),
	rule("POST", `^/api/vendor-work/(tasks/(assign|due-date|send-back|accept|decline|propose-deadline)|projects/\d+/analyses)$`),
	rule("DELETE", `^/api/vendor-work/analyses/\d+$`),
	// Dashboards read the vendor's own work in its client's projects
	// (dashboard.readScope); share links stay inside the vendor org.
	rule("", `^/api/dashboards(/[A-Za-z0-9_-]+)*/?$`),
	rule("GET", `^/api/shared/charts/[A-Za-z0-9_-]+(/data)?$`),
	rule("GET", `^/api/projects/?$`),
	rule("", `^/api/notifications(/[a-z-]+|/\d+/read)?/?$`),
	rule("GET PUT", `^/api/notification-preferences$`),
	rule("GET PUT", `^/api/appearance$`),
	rule("GET", `^/api/datetime-format$`),
	rule("PUT", `^/api/datetime-format/me$`),
	rule("GET", `^/api/(api-)?docs(/.*)?$`),
	rule("GET", `^/api/about$`),
	// The Store Terms: a vendor org made from an invitation accepts them on
	// the held page.
	rule("GET", `^/api/store-terms$`),
	rule("POST", `^/api/store-terms/accept$`),
	rule("POST", `^/api/issues(/embed-pass)?/?$`),
	// The MCP server and the credentials a member connects it with. Each MCP
	// tool says whether a vendor org may call it; one that reaches the
	// client's job asks the vendor-work grant on every call.
	rule("GET POST DELETE", `^/mcp$`),
	rule("GET POST", `^/api/api-tokens/?$`),
	rule("DELETE", `^/api/api-tokens/\d+$`),
	rule("GET", `^/api/oauth/connections$`),
	rule("DELETE", `^/api/oauth/connections/[0-9a-fA-F-]+$`),
	// The in-app assistant, on the vendor org's own AI key; no playbooks or
	// saved tours. Uploads take screenshots for an issue report only.
	rule("POST", `^/api/chat/?$`),
	rule("POST", `^/api/chat/(confirm|issue-reported|uploads)$`),
	rule("GET", `^/api/chat/(models|ready|suggest-chart|conversations|uploads/[0-9a-fA-F-]+|conversations/\d+/messages)$`),
	rule("GET POST", `^/api/chat/speech$`),
	rule("DELETE", `^/api/chat/conversations/\d+$`),
	// The vendor org's own keys for the assistant: chat providers only (the
	// ai handler refuses the rest); no engines, extensions or MT.
	rule("GET", `^/api/ai/vendors/?$`),
	rule("GET", `^/api/ai/vendors/connections$`),
	rule("POST", `^/api/ai/vendors/[a-z0-9_-]+/(tokens|connections)$`),
	rule("PATCH DELETE", `^/api/ai/vendors/[a-z0-9_-]+/(tokens|connections)/\d+$`),
}

// VendorOrg marks a request made in a vendor org, which works for its client.
type VendorOrg struct {
	VendorTenantID int64
	ClientTenantID int64
	// AI is what the client lets the vendor org do with AI channels.
	AI VendorAIAccess
	// OnlineOnly: the client allows the vendor org no download of its jobs.
	OnlineOnly bool
}

type vendorOrgKey struct{}

func withVendorOrg(ctx context.Context, v VendorOrg) context.Context {
	return context.WithValue(ctx, vendorOrgKey{}, v)
}

// WithVendorOrgForTest marks ctx as made in a vendor org, as the middleware
// does, for the tests of a package that reads VendorOrgFromContext.
func WithVendorOrgForTest(ctx context.Context, v VendorOrg) context.Context {
	return withVendorOrg(ctx, v)
}

// VendorOrgFromContext reports the vendor org a request is made in, if any.
// Work acting in the client's org (ActAsVendor) is not made in the vendor org.
func VendorOrgFromContext(ctx context.Context) (VendorOrg, bool) {
	v, ok := ctx.Value(vendorOrgKey{}).(VendorOrg)
	return v, ok && v.VendorTenantID != 0
}

// vendorUsable reports whether a vendor org's member may act at all: the
// client is approved and has not turned the vendor off, and the member is
// enabled.
func (g TenantGate) vendorUsable() bool {
	return g.ClientActive && !g.VendorDisabled && !g.MemberDisabled
}

// writeMembershipDisabled answers a member whose access the org turned off.
func writeMembershipDisabled(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusForbidden, "membership_disabled",
		"Your access to this organization is disabled. Ask its admin to enable it.")
}

// vendorRequestAllowed reports whether a vendor org may make the request.
func vendorRequestAllowed(r *http.Request) bool { return routeAllowed(vendorAllowed, r) }

// vendorGate answers a vendor org's request that may not go on and reports
// whether it did.
func vendorGate(w http.ResponseWriter, r *http.Request, g TenantGate) bool {
	if !g.ClientActive {
		httputil.ErrorCode(w, http.StatusForbidden, "client_inactive",
			"The organization this vendor works for is not active.")
		return true
	}
	if g.VendorDisabled {
		httputil.ErrorCode(w, http.StatusForbidden, "vendor_org_disabled",
			"The organization you work for has turned off access for your organization.")
		return true
	}
	if g.MemberDisabled {
		writeMembershipDisabled(w)
		return true
	}
	if !vendorRequestAllowed(r) {
		httputil.ErrorCode(w, http.StatusForbidden, "vendor_org_restricted",
			"Vendor organizations can’t use this.")
		return true
	}
	if routeAllowed(mcpRoutes, r) && !g.AI.MCP {
		httputil.ErrorCode(w, http.StatusForbidden, "vendor_mcp_off",
			"The organization you work for has turned off AI tools over MCP for your organization.")
		return true
	}
	if routeAllowed(assistantRoutes, r) && !g.AI.Assistant {
		httputil.ErrorCode(w, http.StatusForbidden, "vendor_assistant_off",
			"The organization you work for has turned off the AI assistant for your organization.")
		return true
	}
	return false
}

// The routes of the two AI channels a client switches per vendor org.
var (
	mcpRoutes       = []routeRule{rule("", `^/mcp$`)}
	assistantRoutes = []routeRule{rule("", `^/api/chat(/|$)`)}
)

// vendorDownloadRoutes are the acting routes that take a file of the
// client's job out of the app, or bring one back in from offline work: the
// editor's Download menu, the QA report download and the file re-import
// (an XLIFF or a review file).
// An online-only vendor org is refused them (vendorOnlineOnlyGate).
var vendorDownloadRoutes = []routeRule{
	rule("GET", `^/api/jobs/\d+/export$`),
	rule("GET", `^/api/files/\d+/(export|download)$`),
	rule("POST", `^/api/files/\d+/reimport(-xliff)?$`),
	rule("POST", `^/api/(jobs/\d+|projects/\d+/editor)/qa-report/export$`),
}

// vendorOnlineOnlyGate answers an online-only vendor org's request for a
// download route and reports whether it did.
func vendorOnlineOnlyGate(w http.ResponseWriter, r *http.Request, g TenantGate) bool {
	if !g.OnlineOnly || !routeAllowed(vendorDownloadRoutes, r) {
		return false
	}
	httputil.ErrorCode(w, http.StatusForbidden, "vendor_online_only",
		"The organization you work for allows online work only: files can't be downloaded or imported.")
	return true
}
