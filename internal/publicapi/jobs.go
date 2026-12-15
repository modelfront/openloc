package publicapi

import (
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/workflow"
)

func (h Handlers) getJob(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	h.writeJob(w, r, id)
}

func (h Handlers) assignJob(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	var req workflow.AssignRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	to, err := workflow.DecodeTarget(req.UserID, req.VendorID)
	if err != nil {
		msg, _ := httputil.AsClientError(err)
		httputil.FieldError(w, http.StatusBadRequest, "user_id", msg)
		return
	}
	err = h.Jobs.AssignJobTo(r.Context(), auth.TenantIDFromContext(r.Context()), id, to)
	if httputil.ServiceError(w, err, "assign", "job") {
		return
	}
	h.writeJob(w, r, id)
}

// answerVendorDeadline approves or rejects the deadline the vendor proposed
// for the job's current step, and writes the job.
func (h Handlers) answerVendorDeadline(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "jobID")
	if err != nil {
		httputil.BadRequest(w, "invalid job ID")
		return
	}
	var req struct {
		Approve *bool `json:"approve"`
	}
	if err := httputil.Decode(r, &req); err != nil || req.Approve == nil {
		httputil.FieldError(w, http.StatusBadRequest, "approve", "approve (true or false) is required")
		return
	}
	err = h.Jobs.AnswerVendorDeadline(r.Context(), auth.TenantIDFromContext(r.Context()), id, *req.Approve)
	if httputil.ServiceError(w, err, "answer", "deadline proposal") {
		return
	}
	h.writeJob(w, r, id)
}

// writeJob writes the v1 job; an unknown or foreign job is 404.
func (h Handlers) writeJob(w http.ResponseWriter, r *http.Request, id int64) {
	view, err := h.Jobs.Detail(r.Context(), auth.TenantIDFromContext(r.Context()), id)
	if httputil.DBError(w, err, "job") {
		return
	}
	httputil.Data(w, jobDTO(view))
}
