package auth

import (
	"net/http"

	"github.com/go-chi/chi/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// RequireManagerOrCustomer gates the project routes a customer reads as
// well as a manager: the project list, one project, its jobs, its download,
// its history, settings and analyses. Managers pass. A customer passes on a
// route with a {projectID} only when it is their own portal request (any
// other reads as not found). On a route without one the handler holds them to
// their own requests: the list (project.ScopeToCustomer) and one analysis
// (CustomerMayReadProject on its project). Every other role is refused.
//
// The customer allowlist (customerAllowed) decides which of these routes a
// customer reaches at all; this gate keeps each one to their own requests.
func RequireManagerOrCustomer(queries db.Querier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch {
			case IsManager(r):
			case isCustomer(r.Context()):
				if chi.URLParam(r, "projectID") != "" {
					id, err := httputil.ParseID(r, "projectID")
					if err != nil {
						httputil.BadRequest(w, "invalid project ID")
						return
					}
					if !CustomerProjectAccess(w, r, queries, id) {
						return
					}
				}
			default:
				httputil.Error(w, http.StatusForbidden, "insufficient permissions")
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}
