package auth

import (
	"net/http"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetVendorOnlineOnly — PUT /api/vendor-orgs/{vendorID}/online-only
// with {"online_only": bool}: whether one of the client's vendor orgs works
// the client's tasks online only, with no download (TenantGate.OnlineOnly).
// Owner/admin of the client; a vendor org never reaches it (the barrier
// refuses the route). 404 for a vendor org of another client. The vendor's
// next request reads the new switch.
func (h *Handler) HandleSetVendorOnlineOnly(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	var req struct {
		OnlineOnly *bool `json:"online_only"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.OnlineOnly == nil {
		httputil.BadRequest(w, "online_only is required")
		return
	}
	ctx := r.Context()
	clientID := TenantIDFromContext(ctx)
	onlineOnly, err := h.queries.SetVendorOnlineOnly(ctx, db.SetVendorOnlineOnlyParams{
		VendorTenantID: vendorID, ClientTenantID: &clientID, OnlineOnly: *req.OnlineOnly,
	})
	if httputil.DBError(w, err, "vendor organization") {
		return
	}
	logging.Info(ctx, "changed a vendor org's online-only switch", "vendor-online-only-changed", logging.TenantID(vendorID),
		logging.Label("online_only", strconv.FormatBool(onlineOnly)))
	httputil.Data(w, map[string]bool{"online_only": onlineOnly})
}
