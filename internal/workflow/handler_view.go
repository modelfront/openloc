package workflow

// handler_view.go — the routes of filtered views. Creating, previewing and
// listing a project's views sit under /api/projects/{projectID}/views
// (managers). One view's routes sit under /api/views/{viewID}, where
// a linguist reaches them too. Reading takes a manager, a created task of the
// view, or a task of the org's own on one of the view's jobs (any step);
// completing a task takes its linguist or a manager; the rest is
// manager-only, gated at the route.

import (
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
)

func projectRoute(w http.ResponseWriter, r *http.Request) (int64, bool) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return 0, false
	}
	return projectID, true
}

// viewRoute reads the view id of a view route.
func viewRoute(w http.ResponseWriter, r *http.Request) (int64, bool) {
	viewID, err := httputil.ParseID(r, "viewID")
	if err != nil {
		httputil.BadRequest(w, "invalid view ID")
		return 0, false
	}
	return viewID, true
}

// viewTaskRoute reads the view and created task ids of a task route.
func viewTaskRoute(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	viewID, ok := viewRoute(w, r)
	if !ok {
		return 0, 0, false
	}
	taskID, err := httputil.ParseID(r, "taskID")
	if err != nil {
		httputil.BadRequest(w, "invalid task ID")
		return 0, 0, false
	}
	return viewID, taskID, true
}

// HandleListViews returns the filtered views of a project, newest first;
// ?progress=1 adds each created task's segments, words and confirmed segments.
func (h *Handler) HandleListViews(w http.ResponseWriter, r *http.Request) {
	projectID, ok := projectRoute(w, r)
	if !ok {
		return
	}
	read := ViewRead{Progress: r.URL.Query().Get("progress") == "1"}
	views, err := h.svc.ListViews(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, read)
	if httputil.ServiceError(w, err, "list", "views") {
		return
	}
	httputil.Data(w, views)
}

// HandlePreviewView returns, for {"task_ids", "filters"}, the segments and
// words each filter would take and what is left for the rest task.
func (h *Handler) HandlePreviewView(w http.ResponseWriter, r *http.Request) {
	projectID, ok := projectRoute(w, r)
	if !ok {
		return
	}
	var req PreviewViewInput
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	preview, err := h.svc.PreviewView(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, req)
	if httputil.ServiceError(w, err, "preview", "view") {
		return
	}
	httputil.Data(w, preview)
}

// HandleViewMatchSpread returns, for {"task_ids"}, the words bar of the
// Create view dialog: the tasks' repeated segments and the others at each TM
// match percent.
func (h *Handler) HandleViewMatchSpread(w http.ResponseWriter, r *http.Request) {
	projectID, ok := projectRoute(w, r)
	if !ok {
		return
	}
	var req ViewMatchSpreadInput
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	spread, err := h.svc.MatchSpread(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, req)
	if httputil.ServiceError(w, err, "measure", "view") {
		return
	}
	httputil.Data(w, spread)
}

// HandleCreateView joins {"task_ids"} in a filtered view with {"tasks"} and
// {"rest"}, and returns the view with its tasks' progress.
func (h *Handler) HandleCreateView(w http.ResponseWriter, r *http.Request) {
	projectID, ok := projectRoute(w, r)
	if !ok {
		return
	}
	var req CreateViewInput
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	view, err := h.svc.CreateView(r.Context(), auth.TenantIDFromContext(r.Context()), projectID, req)
	if httputil.ServiceError(w, err, "create", "view") {
		return
	}
	httputil.Created(w, view)
}

// HandleGetView returns one view; ?progress=1 adds each created task's
// segments, words and confirmed segments.
func (h *Handler) HandleGetView(w http.ResponseWriter, r *http.Request) {
	viewID, ok := viewRoute(w, r)
	if !ok {
		return
	}
	read := ViewRead{Progress: r.URL.Query().Get("progress") == "1"}
	view, err := h.svc.GetView(r.Context(), auth.TenantIDFromContext(r.Context()), viewID, actorFrom(r), read)
	if httputil.ServiceError(w, err, "get", "view") {
		return
	}
	httputil.Data(w, view)
}

// HandleCancelView cancels a view in the background and answers the view,
// cancelling; its initial tasks are normal tasks again, with nobody on them,
// once the cancel ends.
func (h *Handler) HandleCancelView(w http.ResponseWriter, r *http.Request) {
	viewID, ok := viewRoute(w, r)
	if !ok {
		return
	}
	view, err := h.svc.CancelView(r.Context(), auth.TenantIDFromContext(r.Context()), viewID, actorFrom(r))
	if httputil.ServiceError(w, err, "cancel", "view") {
		return
	}
	httputil.Data(w, view)
}

// HandleUpdateViewTask gives a created task {"assigned_to", "deadline"}.
func (h *Handler) HandleUpdateViewTask(w http.ResponseWriter, r *http.Request) {
	viewID, taskID, ok := viewTaskRoute(w, r)
	if !ok {
		return
	}
	var req ViewHolderInput
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	if err := h.svc.UpdateViewTask(ctx, tenantID, viewID, taskID, req); httputil.ServiceError(w, err, "update", "view task") {
		return
	}
	view, err := h.svc.GetView(ctx, tenantID, viewID, actorFrom(r), ViewRead{})
	if httputil.ServiceError(w, err, "get", "view") {
		return
	}
	httputil.Data(w, view)
}

// HandleCompleteViewTask completes a created task: its linguist or a manager.
func (h *Handler) HandleCompleteViewTask(w http.ResponseWriter, r *http.Request) {
	viewID, taskID, ok := viewTaskRoute(w, r)
	if !ok {
		return
	}
	res, err := h.svc.CompleteViewTask(r.Context(), auth.TenantIDFromContext(r.Context()), viewID, taskID, actorFrom(r))
	if httputil.ServiceError(w, err, "complete", "view task") {
		return
	}
	httputil.Data(w, res)
}

// HandleReopenViewTask reopens a completed created task.
func (h *Handler) HandleReopenViewTask(w http.ResponseWriter, r *http.Request) {
	viewID, taskID, ok := viewTaskRoute(w, r)
	if !ok {
		return
	}
	if err := h.svc.ReopenViewTask(r.Context(), auth.TenantIDFromContext(r.Context()), viewID, taskID); httputil.ServiceError(w, err, "reopen", "view task") {
		return
	}
	httputil.Data(w, map[string]any{"reopened": true})
}
