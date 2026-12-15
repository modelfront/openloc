package auth

import (
	"net/http"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetVendorAIAccess — PUT /api/vendor-orgs/{vendorID}/ai-access with
// {"mcp": bool, "assistant": bool, "edits": bool}: what the client lets one
// of its vendor orgs do with AI channels (VendorAIAccess), all three stated.
// Owner/admin of the client; a vendor org never reaches it (the barrier
// refuses the route). 404 for a vendor org of another client. The vendor's
// next request reads the new switches.
func (h *Handler) HandleSetVendorAIAccess(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	var req struct {
		MCP       *bool `json:"mcp"`
		Assistant *bool `json:"assistant"`
		Edits     *bool `json:"edits"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	if req.MCP == nil || req.Assistant == nil || req.Edits == nil {
		httputil.BadRequest(w, "mcp, assistant and edits are required")
		return
	}
	ctx := r.Context()
	clientID := TenantIDFromContext(ctx)
	// Edits are made through MCP or the assistant, so with both off there is
	// nothing to allow: it is stored off, and stays off when one comes back.
	edits := *req.Edits && (*req.MCP || *req.Assistant)
	row, err := h.queries.SetVendorAIAccess(ctx, db.SetVendorAIAccessParams{
		VendorTenantID: vendorID, ClientTenantID: &clientID,
		McpAllowed: *req.MCP, AssistantAllowed: *req.Assistant, EditsAllowed: edits,
	})
	if httputil.DBError(w, err, "vendor organization") {
		return
	}
	logging.Info(ctx, "changed a vendor org's AI access", "vendor-ai-access-changed", logging.TenantID(vendorID),
		logging.Label("mcp", strconv.FormatBool(row.AiMcpAllowed)), logging.Label("assistant", strconv.FormatBool(row.AiAssistantAllowed)),
		logging.Label("edits", strconv.FormatBool(row.AiEditsAllowed)))
	httputil.Data(w, VendorAIAccess{MCP: row.AiMcpAllowed, Assistant: row.AiAssistantAllowed, Edits: row.AiEditsAllowed})
}
