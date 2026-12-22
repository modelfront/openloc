package translation

import (
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/taskedit"
)

// HandleUnconfirm takes one segment's confirmation away:
// POST /api/files/{fileID}/translations/{translationID}/unconfirm. Same gate
// as a confirm: any member with access to the file's job. Answers the row as
// it is after the call.
func (h *Handler) HandleUnconfirm(w http.ResponseWriter, r *http.Request) {
	fileID, id, ok := routeIDs(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	tenantID := auth.TenantIDFromContext(ctx)
	res, err := h.UnconfirmOne(ctx, tenantID, auth.UserIDFromContext(ctx), fileID, id)
	if err != nil {
		h.WriteSegmentWriteError(ctx, w, err, id, tenantID, "unlock before unconfirming")
		return
	}
	httputil.JSON(w, http.StatusOK, taskedit.WithReopened(map[string]any{"data": res.Translation}, res.TaskReopened))
}

// HandleUnconfirmSegments takes the confirmation of the editor's selection
// away: POST /api/jobs/{jobID}/translations/unconfirm. Same gate as a bulk
// confirm: any member with access to the job.
func (h *Handler) HandleUnconfirmSegments(w http.ResponseWriter, r *http.Request) {
	job, ids, ok := h.jobSelection(w, r)
	if !ok {
		return
	}
	ctx := r.Context()
	res, err := h.UnconfirmSelection(ctx, job, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx), ids)
	if httputil.ServiceError(w, err, "unconfirm", "translations") {
		return
	}
	httputil.Data(w, res)
}
