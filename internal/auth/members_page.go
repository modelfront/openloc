package auth

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// membersPageMax caps one page of the Members tab.
const membersPageMax = 100

// MemberPair is one of a member's language pairs, with its editor row.
type MemberPair struct {
	SourceLang string `json:"source_lang"`
	TargetLang string `json:"target_lang"`
	RowGroup   int32  `json:"row_group"`
}

// MemberPageItem is one row of the Members tab: the member and their pairs.
type MemberPageItem struct {
	ID        int64              `json:"id"`
	Email     string             `json:"email"`
	Name      string             `json:"name"`
	Role      string             `json:"role"`
	CreatedAt pgtype.Timestamptz `json:"created_at"`
	// DisabledAt is set while the membership is disabled; DisabledReason says
	// why: "inactive" (90 days unused), "offboarded" (an admin turned it off),
	// "archived" (a vendor's admin archived them) or "email_changed" (the
	// member changed their email; PreviousEmail is the address the org knew).
	DisabledAt     pgtype.Timestamptz `json:"disabled_at"`
	DisabledReason *string            `json:"disabled_reason"`
	PreviousEmail  *string            `json:"previous_email"`
	TwoStepEnabled bool               `json:"two_step_enabled"`
	// Roles is Role and then the extra roles the member holds.
	Roles []string `json:"roles"`
	// PortalHuman is a customer's own portal right: workflows with a human
	// step too (true) or without one only (false); nil follows the org's
	// domain setting.
	PortalHuman *bool `json:"portal_human"`
	// JoinedVia is "invite" or "domain"; nil when nobody recorded it.
	JoinedVia *string `json:"joined_via"`
	// Status is the member's status, which only a vendor org sets.
	Status        VendorStatus `json:"status"`
	LanguagePairs []MemberPair `json:"language_pairs"`
	// Limits is the steps and domains the member may take; empty lists mean any.
	Limits assignlimit.View `json:"limits"`
}

// HandleListMembersPage serves the Members tab: one page of the org's active
// members, the most powerful role first, then name. Filters: q (name or email),
// role, source and target (a language pair). The cursor is the row offset in
// that order. Owner/admin, in a customer or a vendor org.
func (h *Handler) HandleListMembersPage(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	list, err := parseListQuery(r, membersPageMax)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	page := list.Page
	params := db.ListMembersPageParams{
		TenantID: tenantID, Off: list.Off(), Lim: page.Limit + 1,
		Q: list.Q, SourceLang: list.Source, TargetLang: list.Target,
	}
	if params.Role, err = parseRoleFilter(r); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	if params.MemberGroup, err = oneOfQuery(r, "group", MemberGroupTeam, MemberGroupCustomer); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	if params.JoinedVia, err = oneOfQuery(r, "joined_via", JoinedViaInvite, JoinedViaDomain); err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}

	rows, err := h.queries.ListMembersPage(ctx, params)
	if httputil.ServiceError(w, err, "list", "members") {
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
	total := httputil.PageTotal(page.Cursor, len(rows), firstTotal)

	items := make([]MemberPageItem, len(rows))
	for i, m := range rows {
		items[i] = MemberPageItem{ID: m.ID, Email: m.Email, Name: m.Name, Role: NormalizeRole(m.Role), Roles: MemberRoles(m.Role, m.ExtraRoles), PortalHuman: m.PortalHuman, JoinedVia: m.JoinedVia, CreatedAt: m.CreatedAt, DisabledAt: m.DisabledAt, DisabledReason: m.DisabledReason, PreviousEmail: m.PreviousEmail, TwoStepEnabled: m.TwoStepEnabled, LanguagePairs: []MemberPair{},
			Status: ShownStatus(m.DisabledAt, IsArchived(m.DisabledReason), m.WorkStatus, m.OnHoldUntil, m.StatusNote)}
	}
	if !h.fillMembers(w, r, items) {
		return
	}
	httputil.Paginated(w, items, page.Cursor+int64(len(rows)), hasMore, total)
}

// HandleGetMember answers one active member of the org as the Members list
// shows them. Owner/admin; a member of another org reads as not found.
func (h *Handler) HandleGetMember(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	m, err := h.queries.GetMemberProfile(r.Context(), db.GetMemberProfileParams{TenantID: TenantIDFromContext(r.Context()), UserID: userID})
	if httputil.DBError(w, err, "member") {
		return
	}
	items := []MemberPageItem{{ID: m.ID, Email: m.Email, Name: m.Name, Role: NormalizeRole(m.Role), Roles: MemberRoles(m.Role, m.ExtraRoles), PortalHuman: m.PortalHuman, JoinedVia: m.JoinedVia, CreatedAt: m.CreatedAt, DisabledAt: m.DisabledAt, DisabledReason: m.DisabledReason, PreviousEmail: m.PreviousEmail, TwoStepEnabled: m.TwoStepEnabled, LanguagePairs: []MemberPair{},
		Status: ShownStatus(m.DisabledAt, IsArchived(m.DisabledReason), m.WorkStatus, m.OnHoldUntil, m.StatusNote)}}
	if !h.fillMembers(w, r, items) {
		return
	}
	httputil.Data(w, items[0])
}

// fillMembers adds each member's language pairs and limits. It answers the
// request and reports false when a read fails.
func (h *Handler) fillMembers(w http.ResponseWriter, r *http.Request, items []MemberPageItem) bool {
	ctx := r.Context()
	tenantID := TenantIDFromContext(ctx)
	ids := make([]int64, len(items))
	byID := make(map[int64]*MemberPageItem, len(items))
	for i := range items {
		ids[i] = items[i].ID
		byID[items[i].ID] = &items[i]
	}
	if len(ids) > 0 {
		pairs, err := h.queries.ListLanguagePairsForMembers(ctx, db.ListLanguagePairsForMembersParams{TenantID: tenantID, UserIds: ids})
		if httputil.ServiceError(w, err, "list", "language pairs") {
			return false
		}
		for _, p := range pairs {
			if m := byID[p.UserID]; m != nil {
				m.LanguagePairs = append(m.LanguagePairs, MemberPair{SourceLang: p.SourceLang, TargetLang: p.TargetLang, RowGroup: p.RowGroup})
			}
		}
	}
	limits, err := assignlimit.LoadLimits(ctx, h.queries, tenantID, ids, tenantID, nil)
	if httputil.ServiceError(w, err, "list", "member limits") {
		return false
	}
	for i := range items {
		items[i].Limits = limits.User(items[i].ID).View()
	}
	return true
}
