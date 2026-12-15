package publicapi

import (
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/workflow"
)

// listFilteredViews is the app's list in the v1 list shape: every view of
// the project on one page.
func (h Handlers) listFilteredViews(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	views, err := h.Workflow.Service().ListViews(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, workflow.ViewRead{})
	if httputil.ServiceError(w, err, "list", "views") {
		return
	}
	writeAll(w, views, func(v workflow.View) workflow.View { return v })
}
