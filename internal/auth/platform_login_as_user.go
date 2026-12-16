package auth

import (
	"net/http"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// platformMembersPageMax caps one page of an org's members on the platform
// console's "Log in as user" picker.
const platformMembersPageMax = 50

// PlatformMember is one member of an org, as the platform console lists it.
type PlatformMember struct {
	ID             int64  `json:"id"`
	Email          string `json:"email"`
	Name           string `json:"name"`
	Role           string `json:"role"`
	Disabled       bool   `json:"disabled"`
	TwoStepEnabled bool   `json:"two_step_enabled"`
}

// HandlePlatformOrgMembers is GET /api/platform/orgs/{tenantID}/members: one
// page of an org's active members, the most powerful role first, then name;
// q matches name or email. Platform operators only.
func (h *Handler) HandlePlatformOrgMembers(w http.ResponseWriter, r *http.Request) {
	tenantID, err := httputil.ParseID(r, "tenantID")
	if err != nil {
		httputil.BadRequest(w, "invalid organization ID")
		return
	}
	if _, err := h.queries.GetTenant(r.Context(), tenantID); httputil.DBError(w, err, "organization") {
		return
	}
	list, err := parseListQuery(r, platformMembersPageMax)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	page := list.Page
	rows, err := h.queries.ListMembersPage(r.Context(), db.ListMembersPageParams{
		TenantID: tenantID, Off: list.Off(), Lim: page.Limit + 1, Q: list.Q,
	})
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
	items := make([]PlatformMember, len(rows))
	for i, m := range rows {
		items[i] = PlatformMember{ID: m.ID, Email: m.Email, Name: m.Name, Role: NormalizeRole(m.Role), Disabled: m.DisabledAt.Valid, TwoStepEnabled: m.TwoStepEnabled}
	}
	httputil.Paginated(w, items, page.Cursor+int64(len(rows)), hasMore, httputil.PageTotal(page.Cursor, len(rows), firstTotal))
}

// HandleLoginAsUser is POST /api/platform/orgs/{tenantID}/users/{userID}/login:
// a platform operator signs in as one member of an approved org, to see and
// do what that member does. The session is the member's: their live role,
// their access, and what it changes is recorded under their name. The token
// keeps the operator (RealUserID), whose sign-in it continues and whom the
// logs name. It stays inside that org: no org list, no other org, no profile
// change, no access key or app connection in the member's name.
func (h *Handler) HandleLoginAsUser(w http.ResponseWriter, r *http.Request) {
	tenantID, err := httputil.ParseID(r, "tenantID")
	if err != nil {
		httputil.BadRequest(w, "invalid organization ID")
		return
	}
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	operatorID := UserIDFromContext(r.Context())
	if userID == operatorID {
		httputil.ErrorCode(w, http.StatusConflict, "self", "that is your own account — use the org switcher")
		return
	}
	tenant, err := h.queries.GetTenant(r.Context(), tenantID)
	if httputil.DBError(w, err, "organization") {
		return
	}
	if tenant.Kind == TenantKindDemo {
		httputil.ErrorCode(w, http.StatusConflict, "demo_org", "open the Playground from the org switcher")
		return
	}
	if tenant.Status != statusApproved {
		httputil.ErrorCode(w, http.StatusConflict, "org_not_active", "enable the organization before opening it")
		return
	}
	m, err := h.queries.GetMembership(r.Context(), db.GetMembershipParams{UserID: userID, TenantID: tenantID})
	if httputil.DBError(w, err, "member") {
		return
	}
	user, err := h.queries.GetActiveUser(r.Context(), userID)
	if httputil.DBError(w, err, "member") {
		return
	}

	token, err := GenerateUserImpersonationToken(SessionOf(r.Context()), operatorID, userID, tenantID, m.Role, h.jwtSecret, tokenExpiry)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	h.setTokenCookie(w, r, token)
	logging.Info(r.Context(), "platform operator logged in as a member", "platform-user-login-as",
		logging.UserID(operatorID), logging.TenantID(tenantID), logging.Label("impersonated_user_id", strconv.FormatInt(userID, 10)), logging.UserRole(m.Role))
	httputil.Data(w, map[string]any{
		"token":  token,
		"tenant": map[string]any{"id": tenant.ID, "name": tenant.Name, "slug": tenant.Slug},
		"user":   map[string]any{"id": user.ID, "name": user.Name, "email": user.Email, "role": NormalizeRole(m.Role)},
	})
}

// HandleExitImpersonation is POST /api/auth/impersonation/exit: an operator
// leaves an org they logged in as, or a member they logged in as, and gets
// their own identity back, at the org picker.
func (h *Handler) HandleExitImpersonation(w http.ResponseWriter, r *http.Request) {
	claims, ok := ClaimsFromContext(r.Context())
	if !ok || claims == nil || !claims.Impersonated {
		httputil.ErrorCode(w, http.StatusConflict, "not_impersonating", "you are not logged in as anyone else")
		return
	}
	operatorID := claims.UserID
	if claims.AsUser() {
		operatorID = claims.RealUserID
	}
	token, err := GenerateIdentityTokenSince(SessionOf(r.Context()), operatorID, h.jwtSecret)
	if err != nil {
		httputil.ServerError(w, "generate", "token")
		return
	}
	h.setTokenCookie(w, r, token)
	httputil.Data(w, map[string]any{"token": token, "needs_org_selection": true})
}

// asUserIdentityAllowed lists the identity routes an operator signed in as a
// member may use: the rest (org list, org select, new org, profile) would act
// on the member's own account beyond this org.
func asUserIdentityAllowed(r *http.Request) bool {
	switch {
	case r.Method == http.MethodGet && r.URL.Path == "/api/auth/me":
		return true
	case r.Method == http.MethodPost && r.URL.Path == "/api/auth/impersonation/exit":
		return true
	}
	return false
}

func writeAsUserRefused(w http.ResponseWriter) {
	httputil.ErrorCode(w, http.StatusForbidden, "impersonating_user",
		"Not available while you are logged in as another user.")
}

// RefuseAsUser answers 403 and reports true when the request comes from an
// operator signed in as a member: for actions that would outlive the session
// in the member's name (access keys, app connections).
func RefuseAsUser(w http.ResponseWriter, r *http.Request) bool {
	if claims, ok := ClaimsFromContext(r.Context()); ok && claims != nil && claims.AsUser() {
		writeAsUserRefused(w)
		return true
	}
	return false
}
