package auth

import (
	"net/http"
	"slices"

	"openloc/internal/httputil"
)

// A customer uses the customer portal and nothing else: their own portal
// requests and portal setups (in the app and over /api/v1), those
// requests as read-only projects (list, one project, jobs, downloads,
// history, analyses, settings, workflow) and their tasks, the CAT editor on
// those requests, their own access keys, the language list, docs, the
// About page, personal appearance and issue reports. The barrier in
// checkTenantActive refuses everything else, on every credential path, so a
// route added later stays closed to customers until it joins
// customerAllowed. Over MCP a customer gets the portal's tools and the docs
// only (the MCP server's customer tier); the assistant is closed.
//
// The project routes below pass only on the customer's own portal requests
// (auth.RequireManagerOrCustomer, project.ScopeToCustomer; an analysis by
// its project, in the analysis handler); their tasks are the ones assigned to
// them. Their history leaves out emails and raw error text.
//
// The editor routes pass only on those requests too:
// the linguist gates check that per job, file and translation
// (auth.LinguistMayAccess*), and concordance and term lookup per project
// (auth.CustomerProjectAccess). What only managers do in the editor (locks,
// the AI step, re-runs, Apply TM/MT, adding terms, XLIFF import) and the
// multi-file editor stay closed.
var customerAllowed = slices.Concat(portalPages, customerProjects, []routeRule{
	rule("", `^/api/auth/`),
	// Read by the page that says the organization waits for an owner or admin.
	rule("GET", `^/api/store-terms$`),
	rule("GET", `^/api/v1/portal/(config|setups)$`),
	rule("POST", `^/api/v1/portal/translate$`),
	rule("", `^/api/v1/portal/requests(/\d+(/download)?)?$`),
	rule("GET", `^/api/v1/portal/requests/archive$`),
	rule("GET", `^/api/v1/portal/draft$`),
	rule("POST", `^/api/v1/portal/requests/\d+/(files|send)$`),
	rule("GET POST DELETE", `^/mcp$`),
	rule("GET", `^/api/v1/projects(/\d+(/jobs)?)?/?$`),
	rule("GET", `^/api/v1/files/\d+/source$`),
})

// portalPages are the Portal's own pages and the personal ones beside it:
// access keys, connected AI apps, appearance, docs, About and issue reports.
// The Portal's own host serves them to every member (portal_host.go).
var portalPages = []routeRule{
	rule("GET", `^/api/languages$`),
	rule("GET", `^/api/portal/(config|setups)$`),
	rule("POST", `^/api/portal/translate$`),
	rule("", `^/api/portal/requests(/\d+(/download)?)?$`),
	rule("GET", `^/api/portal/requests/archive$`),
	rule("GET", `^/api/portal/draft$`),
	rule("POST", `^/api/portal/requests/\d+/(files|send)$`),
	rule("GET", `^/api/oauth/connections$`),
	rule("DELETE", `^/api/oauth/connections/[0-9a-fA-F-]+$`),
	rule("", `^/api/api-tokens(/\d+)?/?$`),
	rule("GET PUT", `^/api/appearance$`),
	rule("GET", `^/api/datetime-format$`),
	rule("PUT", `^/api/datetime-format/me$`),
	rule("GET", `^/api/(api-)?docs(/.*)?$`),
	rule("GET", `^/api/about$`),
	rule("POST", `^/api/issues(/embed-pass)?/?$`),
}

// customerProjects are a customer's own portal requests as projects, and
// their tasks.
var customerProjects = []routeRule{
	rule("GET", `^/api/projects/?$`),
	rule("GET", `^/api/projects/\d+(/jobs)?/?$`),
	rule("POST", `^/api/projects/\d+/download$`),
	// The History, Analyses, Workflow and Settings tabs, read-only.
	rule("GET", `^/api/projects/\d+/(events|settings|analyses)$`),
	rule("GET", `^/api/analyses/\d+(/export)?$`),
	rule("GET", `^/api/tasks(/steps)?/?$`),
	rule("GET", `^/api/files/\d+/download$`),
	// The CAT editor on the customer's own portal requests.
	rule("GET", `^/api/jobs/\d+/?$`),
	rule("GET", `^/api/jobs/\d+/(workflow/steps|step-statuses|editor/(index|rows|search|refs|edits|word|fuzzy)|holds(/stream)?|qa-report|tm-matches|mt-preview|term-bases|leverage|export|preview)$`),
	rule("PUT DELETE", `^/api/jobs/\d+/holds/\d+$`),
	rule("POST", `^/api/jobs/\d+/(run-qa|qa-report/export|spellcheck|find-replace|segments/(split|join)|clear-translations|translations/(clear|confirm|confirm-all|unconfirm)|workflow/advance|complete)$`),
	rule("GET", `^/api/files/\d+/comment-counts$`),
	rule("PUT", `^/api/files/\d+/translations/(batch-draft|\d+(/draft)?)$`),
	rule("POST", `^/api/files/\d+/(translations/\d+/(clear|unconfirm)|propagate)$`),
	rule("GET POST", `^/api/translations/\d+/qa$`),
	rule("POST DELETE", `^/api/translations/\d+/qa/[a-z_]+/ignore$`),
	rule("GET POST", `^/api/translations/\d+/comments/?$`),
	rule("GET", `^/api/translations/\d+/comments/mentionable$`),
	rule("POST", `^/api/translations/\d+/comments/\d+/(resolve|reopen)$`),
	rule("DELETE", `^/api/translations/\d+/comments/\d+$`),
	rule("GET", `^/api/translations/\d+/(history|step-statuses)$`),
	rule("GET", `^/api/(tms/concordance|terminology/lookup)$`),
	rule("POST", `^/api/spellcheck$`),
}

// customerRequestAllowed reports whether a customer may make the request.
func customerRequestAllowed(r *http.Request) bool { return routeAllowed(customerAllowed, r) }

// customerGate answers a customer's request that may not go on and reports
// whether it did. The caller is a customer when either the credential's role
// or the live membership says so: a manager demoted to customer is held back
// at once, before their browser token is refreshed.
func customerGate(w http.ResponseWriter, r *http.Request, credentialRole string, g TenantGate) bool {
	if credentialRole != RoleCustomer && g.MemberRole != RoleCustomer {
		return false
	}
	if customerRequestAllowed(r) {
		return false
	}
	httputil.ErrorCode(w, http.StatusForbidden, "requester_restricted",
		"Your role can use the translation portal and the editor on your own requests only.")
	return true
}
