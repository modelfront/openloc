package workflow

import (
	"fmt"
	"net/http"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// HandleListProjectTasks returns every step assignment of every job in the
// project — one row per (job, workflow step). It backs the project page's
// task matrix, which needs every step at once, while the jobs list only
// carries each job's active step.
//
// Access: managers (owner / admin / project manager), gated at the route like
// the sibling GET /api/projects/{projectID}/jobs. The project is resolved
// tenant-scoped first so a foreign id is a 404, not an empty list.
func (h *Handler) HandleListProjectTasks(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}

	tenantID := auth.TenantIDFromContext(r.Context())
	if _, err := h.queries.GetProject(r.Context(), db.GetProjectParams{
		ID: projectID, TenantID: tenantID,
	}); err != nil {
		if httputil.DBError(w, err, "project") {
			return
		}
		httputil.ServerError(w, "get", "project")
		return
	}

	tasks, err := h.queries.ListProjectTasks(r.Context(), db.ListProjectTasksParams{
		ProjectID: projectID, TenantID: tenantID,
	})
	if err != nil {
		httputil.ServerError(w, "list", "project tasks")
		return
	}
	httputil.Data(w, tasks)
}

// HandleListProjectPartWords — GET /api/projects/{projectID}/tasks/part-words:
// the words of each part of every split task in the project, one row per
// part ({task_id, start_position, words}). Apart from the task list, which
// refetches while a pipeline runs, because it sums each split file.
//
// Access: managers, like GET /api/projects/{projectID}/tasks. The project is
// resolved tenant-scoped first, so a foreign id is a 404.
func (h *Handler) HandleListProjectPartWords(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	if _, err := h.queries.GetProject(r.Context(), db.GetProjectParams{ID: projectID, TenantID: tenantID}); err != nil {
		if httputil.DBError(w, err, "project") {
			return
		}
		httputil.ServerError(w, "get", "project")
		return
	}
	words, err := h.queries.ListProjectPartWords(r.Context(), db.ListProjectPartWordsParams{
		ProjectID: projectID, TenantID: tenantID,
	})
	if err != nil {
		httputil.ServerError(w, "list", "project part words")
		return
	}
	httputil.Data(w, words)
}

// HandleAssignProjectTasks — POST /api/projects/{projectID}/tasks/assign with
// {"task_ids": [...], "user_id": n} or {"task_ids": [...], "vendor_org_id": n}:
// gives up to MaxAssignTasks of the project's tasks to a member of the org or
// to a vendor's queue, all or nothing. The person is told once per project.
//
// Access: managers, gated at the route like the other task-matrix routes.
// Every task is checked against the project, and the project against the
// caller's tenant, so a foreign id is a 404.
func (h *Handler) HandleAssignProjectTasks(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	var req struct {
		TaskIDs []int64 `json:"task_ids"`
		AssignRequest
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ids, ok := httputil.DistinctIDs(req.TaskIDs, MaxAssignTasks)
	if !ok {
		httputil.BadRequest(w, fmt.Sprintf("task_ids must name 1 to %d tasks", MaxAssignTasks))
		return
	}
	to, err := DecodeTarget(req.UserID, req.VendorID)
	if err != nil {
		msg, _ := httputil.AsClientError(err)
		httputil.BadRequest(w, msg)
		return
	}
	n, err := h.svc.AssignTasks(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, ids, to)
	if httputil.ServiceError(w, err, "assign", "tasks") {
		return
	}
	to.CountUse(r.Context())
	resp := to.Response()
	resp["changed"] = n
	httputil.Data(w, resp)
}
