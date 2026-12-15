package auth

import (
	"net/http"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleSetMemberLimits — PUT /api/members/{userID}/limits with
// {"step_definition_ids": [...], "domain_value_ids": [...]}: replaces the
// steps and domains a member may take, in one transaction; an empty list
// means any. Owner/admin, in a client org (the client's step library and
// Domain label) or a vendor org (the same values, only those its client
// allows the vendor org). 404 for someone who is not a member.
func (h *Handler) HandleSetMemberLimits(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	var in assignlimit.Input
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	view, err := assignlimit.SetMember(ctx, h.pool, TenantIDFromContext(ctx), userID, in)
	if httputil.ServiceError(w, err, "update", "member") {
		return
	}
	logging.Info(ctx, "changed a member's step and domain limits", "member-limits-changed", logging.UserID(userID))
	httputil.Data(w, view)
}

// HandleSetVendorLimits — PUT /api/vendor-orgs/{vendorID}/limits with the
// same body: replaces the steps and domains one of the client's vendor orgs
// may take. Owner/admin of the client; a vendor org never reaches it (the
// barrier refuses the route). 404 for a vendor org of another client.
func (h *Handler) HandleSetVendorLimits(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	var in assignlimit.Input
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	ctx := r.Context()
	view, err := assignlimit.SetVendor(ctx, h.pool, TenantIDFromContext(ctx), vendorID, in)
	if httputil.ServiceError(w, err, "update", "vendor organization") {
		return
	}
	logging.Info(ctx, "changed a vendor org's step and domain limits", "vendor-limits-changed", logging.TenantID(vendorID))
	httputil.Data(w, view)
}

// withoutPairsShown is how many linguists with no pair the banner names.
const withoutPairsShown = 10

// LinguistWithoutPairs is a linguist who can't take tasks: they have no
// language pair.
type LinguistWithoutPairs struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// LinguistsWithoutPairs is the Members tab's banner: how many linguists have
// no language pair, and the first of them by name.
type LinguistsWithoutPairs struct {
	Total   int64                  `json:"total"`
	Members []LinguistWithoutPairs `json:"members"`
}

// HandleListLinguistsWithoutPairs — GET /api/members/without-pairs: how many
// of the org's linguists have no language pair, and the first 10 by name.
// Owner/admin of a client org; a vendor org never reaches it.
func (h *Handler) HandleListLinguistsWithoutPairs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	rows, err := h.queries.ListLinguistsWithoutPairs(ctx, db.ListLinguistsWithoutPairsParams{TenantID: TenantIDFromContext(ctx), Lim: withoutPairsShown})
	if httputil.ServiceError(w, err, "list", "members") {
		return
	}
	out := LinguistsWithoutPairs{Members: make([]LinguistWithoutPairs, len(rows))}
	for i, m := range rows {
		out.Members[i] = LinguistWithoutPairs{ID: m.ID, Name: m.Name}
		out.Total = m.Total
	}
	httputil.Data(w, out)
}
