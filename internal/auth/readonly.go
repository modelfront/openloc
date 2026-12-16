package auth

import (
	"net/http"
	"regexp"

	"openloc/internal/httputil"
)

// A read-only organization: on a server we host and share, its trial or managed hosting ended
// with nothing bought, the Store refused it, or the Store suspended it. Its people
// still read everything, export their data and may delete the organization;
// the barrier in checkTenantActive refuses every other write.

// readOnlyWriteAllowed are the writes a read-only organization keeps: the
// exports that are POSTs, closing the organization, and accepting the Store
// Terms, without which an organization from before that step gets nowhere.
var readOnlyWriteAllowed = []struct {
	method string
	path   *regexp.Regexp
}{
	{http.MethodPost, regexp.MustCompile(`^/api/projects/\d+/download$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/projects/\d+/editor/qa-report/export$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/jobs/\d+/qa-report/export$`)},
	{http.MethodDelete, regexp.MustCompile(`^/api/tenants/current$`)},
	{http.MethodPost, regexp.MustCompile(`^/api/store-terms/accept$`)},
}

func readOnlyRequestAllowed(r *http.Request) bool {
	switch r.Method {
	case http.MethodGet, http.MethodHead, http.MethodOptions:
		return r.URL.Path != "/mcp" && r.URL.Path != "/mcp/"
	}
	for _, a := range readOnlyWriteAllowed {
		if r.Method == a.method && a.path.MatchString(r.URL.Path) {
			return true
		}
	}
	return false
}

func writeOrgReadOnly(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusForbidden, "org_read_only",
		"This organization has no trial or managed hosting, so it is read-only. You can still export or delete your data. Write to support@openloc.com to buy managed hosting and support.")
}
