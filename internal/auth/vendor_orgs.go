package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// vendorOrgsPageMax caps one page of the Vendors list.
const vendorOrgsPageMax = 100

// VendorOrgPair is a language pair someone in a vendor org works in.
type VendorOrgPair struct {
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
}

// VendorOrgAdmin is an admin of a vendor org as its client sees them.
// Disabled: their membership is off; the client may enable it unless
// Offboarded (the vendor did it by hand), Archived (the vendor archived them)
// or EmailChanged (they changed their own email, and the vendor's admins
// enable them).
type VendorOrgAdmin struct {
	UserID       int64  `json:"user_id"`
	Email        string `json:"email"`
	Disabled     bool   `json:"disabled"`
	Offboarded   bool   `json:"offboarded"`
	Archived     bool   `json:"archived"`
	EmailChanged bool   `json:"email_changed"`
}

// VendorOrgItem is one row of the Vendors list: the vendor org, its status,
// its admins, the pairs its people cover, what the client lets it do with AI
// channels, whether it works online only, whether its linguists may write
// comments the client reads, and since when the client has it turned off
// (null while on: Disabled or Archived).
type VendorOrgItem struct {
	ID            int64              `json:"id"`
	Name          string             `json:"name"`
	CreatedAt     pgtype.Timestamptz `json:"created_at"`
	DisabledAt    pgtype.Timestamptz `json:"disabled_at"`
	Status        VendorStatus       `json:"status"`
	Admins        []VendorOrgAdmin   `json:"admins"`
	LanguagePairs []VendorOrgPair    `json:"language_pairs"`
	AIAccess      VendorAIAccess     `json:"ai_access"`
	OnlineOnly    bool               `json:"online_only"`
	// LinguistComments: the vendor's linguists may write comments the client
	// reads; off, only its admins and project managers may.
	LinguistComments bool `json:"linguist_comments"`
	// Limits is the steps and domains the client lets the vendor org take;
	// empty lists mean any.
	Limits assignlimit.View `json:"limits"`
}

// HandleListVendorOrgs lists one page of the vendor orgs the current org
// invited, by name. Filters: q (the vendor's name or an admin's email), source
// and target (a pair someone in the vendor org has), status (one status, or
// "all"; without it the archived vendors are left out). The cursor is the row
// offset. Owner/admin; a vendor org never reaches it (the vendor-org barrier
// refuses the route).
func (h *Handler) HandleListVendorOrgs(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	list, err := parseListQuery(r, vendorOrgsPageMax)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	status, err := parseVendorStatusFilter(r)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	page := list.Page
	rows, err := h.queries.ListVendorOrgsForClient(ctx, db.ListVendorOrgsForClientParams{
		ClientTenantID: &tenantID, Q: list.Q, SourceLang: list.Source, TargetLang: list.Target,
		Status: status, Off: list.Off(), Lim: page.Limit + 1,
	})
	if httputil.ServiceError(w, err, "list", "vendor organizations") {
		return
	}
	hasMore := len(rows) > int(page.Limit)
	if hasMore {
		rows = rows[:page.Limit]
	}
	var firstTotal int64
	if len(rows) > 0 {
		firstTotal = rows[0].Total
	}

	items, ok := h.vendorOrgItems(w, r, rows)
	if !ok {
		return
	}
	httputil.Paginated(w, items, page.Cursor+int64(len(rows)), hasMore, httputil.PageTotal(page.Cursor, len(rows), firstTotal))
}

// HandleGetVendorOrg answers one vendor org the current org invited, shaped
// like a row of the Vendors list, for its page. Another client's vendor org is
// not found. Owner/admin; a vendor org never reaches it.
func (h *Handler) HandleGetVendorOrg(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	tenantID := TenantIDFromContext(r.Context())
	rows, err := h.queries.ListVendorOrgsForClient(r.Context(), db.ListVendorOrgsForClientParams{
		ClientTenantID: &tenantID, VendorID: &vendorID, Off: 0, Lim: 1,
	})
	if httputil.ServiceError(w, err, "read", "vendor organization") {
		return
	}
	if len(rows) == 0 {
		httputil.NotFound(w, "vendor organization")
		return
	}
	items, ok := h.vendorOrgItems(w, r, rows)
	if !ok {
		return
	}
	httputil.Data(w, items[0])
}

// vendorOrgItems turns rows of ListVendorOrgsForClient into Vendors list
// items with their admins, language pairs and limits. It answers the request
// and reports false when a read fails.
func (h *Handler) vendorOrgItems(w http.ResponseWriter, r *http.Request, rows []db.ListVendorOrgsForClientRow) ([]VendorOrgItem, bool) {
	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	items := make([]VendorOrgItem, len(rows))
	ids := make([]int64, len(rows))
	byID := make(map[int64]*VendorOrgItem, len(rows))
	for i, v := range rows {
		items[i] = VendorOrgItem{ID: v.ID, Name: v.Name, CreatedAt: v.CreatedAt, DisabledAt: v.VendorDisabledAt, Admins: []VendorOrgAdmin{}, LanguagePairs: []VendorOrgPair{},
			Status:   ShownStatus(v.VendorDisabledAt, IsArchived(v.VendorDisabledKind), v.VendorWorkStatus, v.VendorOnHoldUntil, v.VendorStatusNote),
			AIAccess: VendorAIAccess{MCP: v.AiMcpAllowed, Assistant: v.AiAssistantAllowed, Edits: v.AiEditsAllowed}, OnlineOnly: v.OnlineOnly,
			LinguistComments: v.LinguistCommentsAllowed}
		if err := json.Unmarshal(v.Admins, &items[i].Admins); httputil.ServiceError(w, err, "read", "vendor admins") {
			return nil, false
		}
		ids[i] = v.ID
		byID[v.ID] = &items[i]
	}
	if err := h.addVendorOrgPairs(ctx, tenantID, ids, byID); httputil.ServiceError(w, err, "list", "vendor language pairs") {
		return nil, false
	}
	limits, err := assignlimit.LoadLimits(ctx, h.queries, tenantID, nil, tenantID, ids)
	if httputil.ServiceError(w, err, "list", "vendor limits") {
		return nil, false
	}
	for i := range items {
		items[i].Limits = limits.Vendor(items[i].ID).View()
	}
	return items, true
}

// addVendorOrgPairs adds the language pairs the active people of each vendor
// org cover.
func (h *Handler) addVendorOrgPairs(ctx context.Context, tenantID int64, ids []int64, byID map[int64]*VendorOrgItem) error {
	if len(ids) == 0 {
		return nil
	}
	pairs, err := h.queries.ListVendorOrgLanguagePairs(ctx, db.ListVendorOrgLanguagePairsParams{ClientTenantID: &tenantID, VendorIds: ids})
	if err != nil {
		return err
	}
	for _, p := range pairs {
		if v := byID[p.TenantID]; v != nil {
			v.LanguagePairs = append(v.LanguagePairs, VendorOrgPair{SourceLang: p.SourceLang, TargetLang: p.TargetLang})
		}
	}
	return nil
}

// parseVendorStatusFilter reads the status query parameter: empty for every
// vendor but the archived ones, "all" for every vendor, otherwise one of the
// VendorStatus* values.
func parseVendorStatusFilter(r *http.Request) (*string, error) {
	v := r.URL.Query().Get("status")
	switch v {
	case "":
		return nil, nil
	case "all", VendorStatusTesting, VendorStatusActive, VendorStatusOnHold, VendorStatusDisabled, VendorStatusArchived:
		return &v, nil
	}
	return nil, errors.New("status must be all, testing, active, on_hold, disabled or archived")
}
