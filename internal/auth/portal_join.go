package auth

import (
	"context"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// HandleJoinPortal lets the signed-in person into the translation portal: POST
// /api/auth/portal/join, any signed-in identity. The portal's sign-in page
// calls it after each sign-in. It is the only way to join an organization
// through its email domain.
//
//   - A person on the domain of an approved organization that is open to its
//     domain, and not in it yet, becomes its customer and enters it.
//   - Anyone else with an organization enters the one any sign-in opens
//     (landingOrg), else their domain's, else picks one: needs_org_selection.
//   - Everyone else gets a coded refusal: portal_off, org_inactive,
//     free_email_domain or no_org.
//
// Entering answers like HandleSelectOrg.
func (h *Handler) HandleJoinPortal(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	userID := UserIDFromContext(ctx)
	failed := func(err error) {
		logging.Error(ctx, err, "portal not joined", "auth-portal-join-failed")
		httputil.ServerError(w, "join", "the portal")
	}
	user, err := h.queries.GetUser(ctx, userID)
	if err != nil {
		failed(err)
		return
	}
	// An invite sent since the sign-in counts too.
	h.materializeMemberships(ctx, userID, user.Email, "")

	tenantID, joined, refusal, err := h.joinDomainPortal(ctx, user)
	if err != nil {
		failed(err)
		return
	}
	if joined {
		h.selectOrg(w, r, userID, tenantID)
		return
	}
	orgs, landing, err := h.orgsForLanding(ctx, userID)
	if err != nil {
		failed(err)
		return
	}
	switch {
	case landing != nil:
		h.selectOrg(w, r, userID, landing.TenantID)
	case tenantID != 0:
		h.selectOrg(w, r, userID, tenantID)
	case len(orgs) > 0:
		httputil.JSON(w, http.StatusOK, map[string]any{"needs_org_selection": true})
	default:
		httputil.ErrorCode(w, http.StatusConflict, refusal, portalRefusals[refusal])
	}
}

// Why a person cannot join the portal of their email domain's organization.
const (
	portalOff         = "portal_off"
	portalOrgInactive = "org_inactive"
	portalFreeEmail   = "free_email_domain"
	portalNoOrg       = "no_org"
)

var portalRefusals = map[string]string{
	portalOff:         "The translation portal is off for your organization. Ask its admins for access.",
	portalOrgInactive: "The organization for your email domain is not active.",
	portalFreeEmail:   "Personal email addresses can't join a portal. Sign in with your work email, or ask for an invitation.",
	portalNoOrg:       "No organization uses your email domain.",
}

// joinDomainPortal returns the organization of the person's email domain once
// they are a member of it, making them its customer (joined) when it is open to
// its domain. With no way in it returns 0 and the refusal. A member whose access is
// disabled enters too: the app then shows them only that it is disabled.
func (h *Handler) joinDomainPortal(ctx context.Context, user db.User) (tenantID int64, joined bool, refusal string, err error) {
	domain := EmailDomain(user.Email)
	if IsFreeEmailDomain(domain) {
		return 0, false, portalFreeEmail, nil
	}
	tenant, err := h.queries.GetTenantByDomain(ctx, &domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return 0, false, portalNoOrg, nil
	}
	if err != nil {
		return 0, false, "", err
	}
	if tenant.Status != statusApproved {
		return 0, false, portalOrgInactive, nil
	}
	_, err = h.queries.GetMembership(ctx, db.GetMembershipParams{UserID: user.ID, TenantID: tenant.ID})
	if err == nil {
		return tenant.ID, false, "", nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return 0, false, "", err
	}
	if !tenant.OpenRegistration {
		return 0, false, portalOff, nil
	}
	via := JoinedViaDomain
	if err := h.queries.CreateMembershipVia(ctx, db.CreateMembershipViaParams{
		UserID: user.ID, TenantID: tenant.ID, Role: StoredRole(RoleCustomer), JoinedVia: &via,
	}); err != nil {
		return 0, false, "", err
	}
	logging.Info(ctx, "joined the portal through the email domain", "auth-portal-joined",
		logging.TenantID(tenant.ID), logging.UserID(user.ID))
	return tenant.ID, true, "", nil
}
