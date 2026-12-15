package portal

import (
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleAddFiles — POST /api/portal/requests/{requestID}/files, multipart:
// file (repeated). The files join the request and run with its languages, or
// wait with a draft.
func (h *Handler) HandleAddFiles(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	tenantID, userID := ids(r)
	if ok, wait := h.limiter.Take(userID); !ok {
		httputil.TooManyRequests(w, wait, "Too many translation requests. Try again shortly.")
		return
	}
	in, cleanup, ok := decodeCreate(w, r)
	if !ok {
		return
	}
	defer cleanup()
	if !h.takeFiles(w, userID, len(in.Files)) {
		return
	}
	req, err := h.svc.AddFiles(r.Context(), h.ing, tenantID, userID, id, in.Files)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal add files failed", "portal-add-files-failed", logging.ProjectID(id))
		}
		httputil.ServiceError(w, err, "add files to", "request")
		return
	}
	httputil.Created(w, req)
}

// HandleSend — POST /api/portal/requests/{requestID}/send {source, targets,
// setup_id}: a draft starts with these languages.
func (h *Handler) HandleSend(w http.ResponseWriter, r *http.Request) {
	id, ok := requestID(w, r)
	if !ok {
		return
	}
	var in SendInput
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	tenantID, userID := ids(r)
	// A send reads the draft's workbooks back before anything runs.
	if ok, wait := h.limiter.Take(userID); !ok {
		httputil.TooManyRequests(w, wait, "Too many translation requests. Try again shortly.")
		return
	}
	req, err := h.svc.Send(r.Context(), h.pub, h.src, tenantID, userID, id, in)
	if err != nil {
		if !errors.Is(err, pgx.ErrNoRows) && !isRefusal(err) {
			logging.Error(r.Context(), err, "portal draft send failed", "portal-send-failed", logging.ProjectID(id))
		}
		httputil.ServiceError(w, err, "send", "request")
		return
	}
	httputil.Data(w, req)
}

// HandleDraft — GET /api/portal/draft: the user's latest draft, or null.
func (h *Handler) HandleDraft(w http.ResponseWriter, r *http.Request) {
	tenantID, userID := ids(r)
	req, err := h.svc.Draft(r.Context(), tenantID, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.Data(w, nil)
		return
	}
	if httputil.ServiceError(w, err, "load", "draft") {
		return
	}
	httputil.Data(w, req)
}
