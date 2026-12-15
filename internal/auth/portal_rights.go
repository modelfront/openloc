package auth

import (
	"encoding/json"
	"net/http"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetMemberPortalRights sets what one customer may use in the portal:
// human true (workflows with a human step too) or false (without one only),
// or null to follow the org's domain setting. Owner/admin. Anyone who is not
// a customer of this org reads as not found.
func (h *Handler) HandleSetMemberPortalRights(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	var req struct {
		Human *bool `json:"human"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	n, err := h.queries.SetMembershipPortalHuman(ctx, db.SetMembershipPortalHumanParams{
		UserID: userID, TenantID: TenantIDFromContext(ctx), PortalHuman: req.Human,
	})
	if err != nil {
		logging.Error(ctx, err, "customer portal rights not saved", "member-portal-rights-failed", logging.UserID(userID))
		httputil.ServerError(w, "update", "portal rights")
		return
	}
	if n == 0 {
		httputil.NotFound(w, "customer")
		return
	}
	logging.Info(ctx, "changed a customer's portal rights", "member-portal-rights-changed", logging.UserID(userID))
	httputil.Data(w, map[string]any{"portal_human": req.Human})
}
