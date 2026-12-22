package trialcredit

import (
	"errors"
	"net/http"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Handler serves /api/trial-ai-credit: every member reads the
// organization's credit, an owner or admin turns it on or off.
type Handler struct {
	svc *Service
}

// NewHandler returns a Handler; svc may be nil (nothing is offered).
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// HandleGet is GET /api/trial-ai-credit.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	claims, _ := auth.ClaimsFromContext(r.Context())
	st, err := h.svc.Status(r.Context(), claims.TenantID)
	if err != nil {
		logging.Error(r.Context(), err, "trial AI credit not read", "trial-ai-credit-read-failed")
		httputil.ServerError(w, "load", "the trial AI credit")
		return
	}
	httputil.Data(w, st)
}

type setRequest struct {
	Use Use  `json:"use"`
	On  bool `json:"on"`
}

// HandleSet is PUT /api/trial-ai-credit, owner/admin: turns the budget of one
// use, "assistant" or "translation", on or off. Only the organization's own owner or admin decides: never an
// operator signed in as the organization, nor the demo.
func (h *Handler) HandleSet(w http.ResponseWriter, r *http.Request) {
	if c, _ := auth.ClaimsFromContext(r.Context()); c.Impersonated || c.Demo {
		httputil.Error(w, http.StatusForbidden, "Only the organization's own owner or admin turns the trial AI credit on or off.")
		return
	}
	var req setRequest
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.Use != Assistant && req.Use != Translation {
		httputil.BadRequest(w, "use must be 'assistant' or 'translation'")
		return
	}
	claims, _ := auth.ClaimsFromContext(r.Context())
	st, err := h.svc.SetOn(r.Context(), claims.TenantID, claims.UserID, req.Use, req.On)
	if errors.Is(err, ErrNotOffered) {
		httputil.Error(w, http.StatusConflict, "The trial AI credit is not offered to this organization.")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "trial AI credit not set", "trial-ai-credit-set-failed")
		httputil.ServerError(w, "save", "the trial AI credit")
		return
	}
	httputil.Data(w, st)
}
