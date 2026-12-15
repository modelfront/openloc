package auth

import (
	"net/http"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetVendorLinguistComments — PUT
// /api/vendor-orgs/{vendorID}/linguist-comments with {"allowed": bool}:
// whether the linguists of one of the client's vendor orgs may write
// comments the client reads (ActingVendor.ClientComments). Off, only the
// vendor's admins and project managers may. Owner/admin of the client; a
// vendor org never reaches it (the barrier refuses the route). 404 for a
// vendor org of another client. The vendor's next request reads the new
// switch; what its linguists wrote before keeps who reads it.
func (h *Handler) HandleSetVendorLinguistComments(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	var req struct {
		Allowed *bool `json:"allowed"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.Allowed == nil {
		httputil.BadRequest(w, "allowed is required")
		return
	}
	ctx := r.Context()
	clientID := TenantIDFromContext(ctx)
	allowed, err := h.queries.SetVendorLinguistComments(ctx, db.SetVendorLinguistCommentsParams{
		VendorTenantID: vendorID, ClientTenantID: &clientID, Allowed: *req.Allowed,
	})
	if httputil.DBError(w, err, "vendor organization") {
		return
	}
	logging.Info(ctx, "changed whether a vendor org's linguists may comment to the client", "vendor-linguist-comments-changed",
		logging.TenantID(vendorID), logging.Label("allowed", strconv.FormatBool(allowed)))
	httputil.Data(w, map[string]bool{"allowed": allowed})
}
