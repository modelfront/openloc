package auth

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/dashboarddefaults"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// Membership materialization + landing — shared by every sign-in path (OAuth
// callback, password login, invite accept, password reset, dev login).

// landingOrg is the org a sign-in opens without the org picker: the only one,
// or, with several, the one the identity entered last while its access there
// is still on. nil: the picker.
func landingOrg(orgs []db.ListMembershipsWithTenantRow, lastTenantID *int64) *db.ListMembershipsWithTenantRow {
	if len(orgs) == 1 {
		return &orgs[0]
	}
	if lastTenantID == nil {
		return nil
	}
	for i := range orgs {
		if orgs[i].TenantID == *lastTenantID && !orgs[i].DisabledAt.Valid {
			return &orgs[i]
		}
	}
	return nil
}

// orgsForLanding lists the identity's orgs and the one a sign-in opens (nil:
// the picker). It reads the last org fresh, after signInMemberships may have
// moved it to an invited org.
func (h *Handler) orgsForLanding(ctx context.Context, userID int64) ([]db.ListMembershipsWithTenantRow, *db.ListMembershipsWithTenantRow, error) {
	user, err := h.queries.GetUser(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	orgs, err := h.queries.ListMembershipsWithTenant(ctx, userID)
	if err != nil {
		return nil, nil, err
	}
	return orgs, landingOrg(orgs, user.LastTenantID), nil
}

// tokenForLanding returns the token to set plus the SPA path to land on: a
// tenant token and the app ("/") when orgsForLanding names an org, else a
// short-lived identity token and the org picker.
func (h *Handler) tokenForLanding(ctx context.Context, userID int64, method string) (token, redirect string, err error) {
	_, org, err := h.orgsForLanding(ctx, userID)
	if err != nil {
		return "", "", err
	}
	if org != nil {
		token, err = GenerateTokenSince(NewSession(method), userID, org.TenantID, org.Role, h.jwtSecret, tokenExpiry)
		if err != nil {
			return "", "", err
		}
		if err = h.queries.SetLastTenant(ctx, db.SetLastTenantParams{ID: userID, LastTenantID: &org.TenantID}); err != nil {
			return "", "", err
		}
		return token, "/", nil
	}
	token, err = GenerateIdentityTokenSince(NewSession(method), userID, h.jwtSecret)
	if err != nil {
		return "", "", err
	}
	return token, "/select-org", nil
}

// hasJoinableOrg reports whether an unknown email is entitled to join at least
// one org — a pending invite (by token or email) or an open-registration email
// domain. Gates identity creation so we never leave orphan (0-org) accounts for
// random Google sign-ins.
func (h *Handler) hasJoinableOrg(ctx context.Context, email, inviteToken string) bool {
	if inviteToken != "" {
		// Token links honor expiry and the invited address — same
		// rules as materializeMemberships' explicit-token branch.
		if inv, err := h.queries.GetPendingUnexpiredInviteByToken(ctx, inviteToken); err == nil && inv.Email == email {
			return true
		}
	}
	if invites, err := h.queries.GetPendingInvitesByEmail(ctx, email); err == nil {
		for _, inv := range invites {
			if !inv.AcceptedAt.Valid {
				return true
			}
		}
	}
	if parts := strings.SplitN(email, "@", 2); len(parts) == 2 {
		if _, err := h.queries.GetTenantByDomainOpenReg(ctx, &parts[1]); err == nil {
			return true
		}
	}
	return false
}

// materializeMemberships idempotently grants a user every org their identity is
// entitled to: pending invites (accepted here) and email-domain auto-join.
// Best-effort — a single failing grant is logged and skipped so it
// never blocks login. Safe to call on every login / org-list.
//
// The explicit invite token (from the emailed /invite/{token} link) is held to
// stricter rules than the email-matched pass: it must be unexpired AND its
// invited email must match the signed-in identity — a forwarded or leaked link
// must never attach an org to somebody else's account. Email-matched invites
// skip both checks by design (see GetPendingInvitesByEmail in
// invite/queries.sql).
//
// It returns the org of an invite it accepted (0: none); the explicit token's
// org wins over email-matched ones.
func (h *Handler) materializeMemberships(ctx context.Context, userID int64, email, inviteToken string) int64 {
	seen := map[int64]bool{}
	var tokenOrg, emailOrg int64
	if inviteToken != "" {
		if inv, err := h.queries.GetPendingUnexpiredInviteByToken(ctx, inviteToken); err == nil {
			if inv.Email == email {
				tokenOrg = h.acceptInviteAsMembership(ctx, userID, inv)
				seen[inv.ID] = true
			} else {
				logging.Warn(ctx, nil, "invite token presented by a different email; skipped", "auth-invite-email-mismatch", logging.InviteID(inv.ID))
			}
		}
	}
	if invites, err := h.queries.GetPendingInvitesByEmail(ctx, email); err == nil {
		for _, inv := range invites {
			if inv.AcceptedAt.Valid || seen[inv.ID] {
				continue
			}
			if org := h.acceptInviteAsMembership(ctx, userID, inv); org != 0 {
				emailOrg = org
			}
		}
	}
	h.ensureDomainMembership(ctx, userID, email)
	return cmp.Or(tokenOrg, emailOrg)
}

// signInMemberships is materializeMemberships for a sign-in: the org of an
// invite it accepts becomes the identity's last org, so the sign-in opens it.
// Listing orgs inside the app accepts invites too but keeps the last org.
func (h *Handler) signInMemberships(ctx context.Context, userID int64, email, inviteToken string) {
	opened := h.materializeMemberships(ctx, userID, email, inviteToken)
	if opened == 0 {
		return
	}
	if err := h.queries.SetLastTenant(ctx, db.SetLastTenantParams{ID: userID, LastTenantID: &opened}); err != nil {
		logging.Error(ctx, err, "invited org not set as last org", "auth-invite-last-org-failed", logging.TenantID(opened))
	}
}

// acceptInviteAsMembership grants what the invite grants and marks it
// accepted, and returns the org it opened the person to (0: none). A member
// invite adds a membership in the inviting org; ON CONFLICT keeps an existing
// role, so re-running is safe. A vendor-org invite creates a vendor org
// instead and never a membership in the inviting (client) org.
func (h *Handler) acceptInviteAsMembership(ctx context.Context, userID int64, inv db.Invite) int64 {
	if inv.Kind == InviteKindVendorOrg {
		vendorID, err := h.acceptVendorOrgInvite(ctx, userID, inv.ID)
		if err != nil {
			logging.Error(ctx, err, "vendor org not created from invite", "auth-vendor-org-invite-accept-failed", logging.InviteID(inv.ID))
		}
		return vendorID
	}
	via := JoinedViaInvite
	if err := h.queries.CreateMembershipVia(ctx, db.CreateMembershipViaParams{
		UserID:    userID,
		TenantID:  inv.TenantID,
		Role:      inv.Role,
		JoinedVia: &via,
	}); err != nil {
		logging.Error(ctx, err, "invite membership not created", "auth-invite-membership-failed", logging.InviteID(inv.ID))
		return 0
	}
	if _, err := h.queries.AcceptInvite(ctx, inv.ID); err != nil {
		logging.Error(ctx, err, "invite not marked accepted", "auth-invite-accept-failed", logging.InviteID(inv.ID))
	}
	return inv.TenantID
}

// acceptVendorOrgInvite creates the vendor org a vendor-org invite asks for,
// linked to the inviting client org, with userID as its admin, and marks the
// invite accepted, all in one transaction. The invite row is locked first, so
// of two concurrent accepts one creates the org and the other finds the
// invite accepted and does nothing. A vendor org gets no MT, dashboard or
// workflow defaults: it creates no projects. It returns the new vendor org's
// id, 0 when another accept got there first.
func (h *Handler) acceptVendorOrgInvite(ctx context.Context, userID, inviteID int64) (int64, error) {
	var vendorID int64
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		inv, err := q.LockPendingInviteForAccept(ctx, inviteID)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lock invite: %w", err)
		}
		if inv.Kind != InviteKindVendorOrg || inv.VendorOrgName == nil {
			return fmt.Errorf("invite %d is not a vendor-org invite", inv.ID)
		}
		name := *inv.VendorOrgName
		vendor, err := createTenantWithSlugRetry(ctx, name, func(slug string) (db.Tenant, error) {
			return q.CreateVendorTenant(ctx, db.CreateVendorTenantParams{Name: name, Slug: slug, ClientTenantID: inv.TenantID})
		})
		if err != nil {
			return fmt.Errorf("create vendor org: %w", err)
		}
		if err := q.CreateMembership(ctx, db.CreateMembershipParams{UserID: userID, TenantID: vendor.ID, Role: RoleAdmin}); err != nil {
			return fmt.Errorf("create vendor admin membership: %w", err)
		}
		if err := dashboarddefaults.Install(ctx, q, vendor.ID, &userID, dashboarddefaults.VendorDefaults); err != nil {
			return fmt.Errorf("install vendor dashboards: %w", err)
		}
		if _, err := q.AcceptInvite(ctx, inv.ID); err != nil {
			return fmt.Errorf("mark invite accepted: %w", err)
		}
		logging.Info(ctx, "vendor org created from invite", "auth-vendor-org-created",
			logging.TenantID(vendor.ID), logging.InviteID(inv.ID), logging.UserID(userID))
		vendorID = vendor.ID
		return nil
	})
	if err != nil {
		return 0, err
	}
	return vendorID, nil
}

// ensureDomainMembership makes the person a customer of the tenant whose
// email domain matches and which is open to its domain. Idempotent: an
// existing membership keeps its role.
func (h *Handler) ensureDomainMembership(ctx context.Context, userID int64, email string) {
	parts := strings.SplitN(email, "@", 2)
	if len(parts) != 2 {
		return
	}
	tenant, err := h.queries.GetTenantByDomainOpenReg(ctx, &parts[1])
	if err != nil {
		return
	}
	via := JoinedViaDomain
	if err := h.queries.CreateMembershipVia(ctx, db.CreateMembershipViaParams{
		UserID:    userID,
		TenantID:  tenant.ID,
		Role:      StoredRole(RoleCustomer),
		JoinedVia: &via,
	}); err != nil {
		logging.Error(ctx, err, "domain auto-join membership failed", "auth-domain-join-failed", logging.UserID(userID))
	}
}
