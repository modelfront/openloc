package workflow

// handler_parts.go — the routes of a task split into parts:
// /api/jobs/{jobID}/workflow/steps/{stepID}/parts. Reading the parts takes
// job access; the layout and the write are manager-only, gated at the route.

import (
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
)

// jobTask reads the job and task ids of a parts route.
func jobTask(w http.ResponseWriter, r *http.Request) (int64, int64, bool) {
	jobID, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return 0, 0, false
	}
	taskID, err := httputil.ParseID(r, "stepID")
	if err != nil {
		httputil.BadRequest(w, "invalid step ID")
		return 0, 0, false
	}
	return jobID, taskID, true
}

// HandleListParts returns the parts of a task, empty when it is not split;
// ?progress=1 adds each part's rows, words and confirmed rows.
func (h *Handler) HandleListParts(w http.ResponseWriter, r *http.Request) {
	jobID, taskID, ok := jobTask(w, r)
	if !ok {
		return
	}
	withProgress := r.URL.Query().Get("progress") == "1"
	parts, err := h.svc.ListParts(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, taskID, withProgress)
	if httputil.ServiceError(w, err, "list", "parts") {
		return
	}
	httputil.Data(w, parts)
}

// HandlePartsLayout returns the words of each segment position of the job.
func (h *Handler) HandlePartsLayout(w http.ResponseWriter, r *http.Request) {
	jobID, taskID, ok := jobTask(w, r)
	if !ok {
		return
	}
	layout, err := h.svc.PartsLayout(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, taskID)
	if httputil.ServiceError(w, err, "measure", "parts") {
		return
	}
	httputil.Data(w, layout)
}

// HandleSetParts replaces the parts of a task with {"parts": [...]}, in file
// order; an empty list takes the split away. Returns the parts as stored.
func (h *Handler) HandleSetParts(w http.ResponseWriter, r *http.Request) {
	jobID, taskID, ok := jobTask(w, r)
	if !ok {
		return
	}
	var req struct {
		Parts []PartInput `json:"parts"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	if err := h.svc.SetParts(ctx, tenantID, jobID, taskID, req.Parts); httputil.ServiceError(w, err, "update", "parts") {
		return
	}
	parts, err := h.svc.ListParts(ctx, tenantID, jobID, taskID, false)
	if httputil.ServiceError(w, err, "list", "parts") {
		return
	}
	httputil.Data(w, parts)
}

// partRoute reads the job, task and part ids of a part route.
func partRoute(w http.ResponseWriter, r *http.Request) (int64, int64, int64, bool) {
	jobID, taskID, ok := jobTask(w, r)
	if !ok {
		return 0, 0, 0, false
	}
	partID, err := httputil.ParseID(r, "partID")
	if err != nil {
		httputil.BadRequest(w, "invalid part ID")
		return 0, 0, 0, false
	}
	return jobID, taskID, partID, true
}

// HandleCompletePart completes one part: its linguist or a manager. The
// last open part completes the step.
func (h *Handler) HandleCompletePart(w http.ResponseWriter, r *http.Request) {
	jobID, taskID, partID, ok := partRoute(w, r)
	if !ok {
		return
	}
	res, err := h.svc.CompletePart(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, taskID, partID, actorFrom(r))
	if httputil.ServiceError(w, err, "complete", "part") {
		return
	}
	httputil.Data(w, map[string]any{
		"step_advanced": res.StepAdvanced, "workflow_completed": res.Advance.WorkflowCompleted,
	})
}

// HandleReopenPart reopens a completed part. Manager-only at the route.
func (h *Handler) HandleReopenPart(w http.ResponseWriter, r *http.Request) {
	jobID, taskID, partID, ok := partRoute(w, r)
	if !ok {
		return
	}
	if err := h.svc.ReopenPart(r.Context(), auth.TenantIDFromContext(r.Context()), jobID, taskID, partID); httputil.ServiceError(w, err, "reopen", "part") {
		return
	}
	httputil.Data(w, map[string]any{"reopened": true})
}
