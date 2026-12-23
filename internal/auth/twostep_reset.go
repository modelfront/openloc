package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// An admin's reset of a person's two-step sign-in, for someone who lost both
// the authenticator app and the backup codes. The password alone signs them
// in again; an organization that requires two-step sign-in then asks them to
// set it up. Sessions the person has open stay as they are.

var errAccountElsewhere = errors.New("auth: the account is used outside this organization")

// turnTwoStepOff clears a person's authenticator secret and backup codes. The
// caller runs it in a transaction.
func turnTwoStepOff(ctx context.Context, q db.Querier, userID int64) error {
	if err := q.DisableTOTP(ctx, userID); err != nil {
		return err
	}
	return q.DeleteRecoveryCodes(ctx, userID)
}

// resetTwoStep turns off two-step sign-in of userID without a code and emails
// them. actor is the organization admin who asks, held to
// checkTwoStepReset and checkAccountOnlyHere; nil for a platform admin.
// errTwoStepOff when it is off already.
func (h *Handler) resetTwoStep(ctx context.Context, actor *MemberActor, userID int64) error {
	var u db.User
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		if actor != nil {
			if err := checkTwoStepReset(ctx, q, *actor, userID); err != nil {
				return err
			}
		}
		// Memberships are locked before the person, the order an email change
		// takes. The person's locked row also holds back a new membership, so
		// checkAccountOnlyHere sees every organization they are in.
		var err error
		u, err = q.LockActiveUser(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotMember
		}
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if actor != nil {
			if err := h.checkAccountOnlyHere(ctx, q, actor.TenantID, u); err != nil {
				return err
			}
		}
		if !twoStepEnabled(u) {
			return errTwoStepOff
		}
		return turnTwoStepOff(ctx, q, userID)
	})
	if err != nil {
		return err
	}
	// user.id on the line is the admin who did it.
	logging.Info(ctx, "an admin turned a person's two-step sign-in off", "two-step-reset",
		logging.Label("reset_user_id", strconv.FormatInt(userID, 10)))
	h.notifyTwoStepReset(ctx, u)
	return nil
}

// checkTwoStepReset is who may reset a member's two-step sign-in: whoever may
// turn their access off (checkAccessRank), never the person themselves. It
// reads both roles on locked rows.
func checkTwoStepReset(ctx context.Context, q db.Querier, actor MemberActor, userID int64) error {
	if actor.UserID == userID {
		return MemberRuleError{http.StatusBadRequest, "Change your own two-step sign-in in Settings."}
	}
	actor, err := lockLiveActor(ctx, q, actor, userID)
	if err != nil {
		return err
	}
	t, target, err := accessTarget(ctx, q, actor, userID)
	if err != nil {
		return err
	}
	return checkAccessRank(t.Kind, actor.Role, target.Role, "reset two-step sign-in for")
}

// checkAccountOnlyHere refuses a person whose account opens more than the
// organization tenantID: a member of any other organization, whatever its
// kind and even with their access there turned off, or a platform admin. One
// organization's admin must not weaken an account others rely on.
func (h *Handler) checkAccountOnlyHere(ctx context.Context, q db.Querier, tenantID int64, u db.User) error {
	if h.IsPlatformAdmin(u.Email) {
		return errAccountElsewhere
	}
	elsewhere, err := q.HasOtherMembership(ctx, db.HasOtherMembershipParams{UserID: u.ID, TenantID: tenantID})
	if err != nil {
		return fmt.Errorf("check other memberships: %w", err)
	}
	if elsewhere {
		return errAccountElsewhere
	}
	return nil
}

func writeTwoStepResetError(w http.ResponseWriter, err error) {
	switch {
	case errors.Is(err, errTwoStepOff):
		httputil.ErrorCode(w, http.StatusConflict, "two_step_off", "Two-step sign-in is off for this person.")
	case errors.Is(err, errAccountElsewhere):
		httputil.ErrorCode(w, http.StatusConflict, "account_used_elsewhere",
			"This person also uses their account outside your organization. Ask the server administrator to reset their two-step sign-in.")
	default:
		WriteMemberError(w, err)
	}
}

// HandleResetMemberTwoStep is POST /api/members/{userID}/two-step/reset: an
// owner or admin (in a vendor org, its admins) turns off two-step sign-in of a
// member whose role is below theirs and who is in no other organization.
func (h *Handler) HandleResetMemberTwoStep(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	actor := ActorFromContext(r.Context())
	if err := h.resetTwoStep(r.Context(), &actor, userID); err != nil {
		writeTwoStepResetError(w, err)
		return
	}
	httputil.NoContent(w)
}

// HandlePlatformResetTwoStep is
// POST /api/platform/orgs/{tenantID}/users/{userID}/two-step/reset: a platform
// admin turns off two-step sign-in of any member of that org, also one who is
// in other orgs. Not their own: that takes a code, in Settings.
func (h *Handler) HandlePlatformResetTwoStep(w http.ResponseWriter, r *http.Request) {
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
	ctx := r.Context()
	if userID == UserIDFromContext(ctx) {
		httputil.ErrorCode(w, http.StatusConflict, "self", "Change your own two-step sign-in in Settings.")
		return
	}
	if _, err := membership(ctx, h.queries, tenantID, userID); err != nil {
		writeTwoStepResetError(w, err)
		return
	}
	if err := h.resetTwoStep(ctx, nil, userID); err != nil {
		writeTwoStepResetError(w, err)
		return
	}
	httputil.NoContent(w)
}

func (h *Handler) notifyTwoStepReset(ctx context.Context, u db.User) {
	if h.sender == nil {
		return
	}
	origin := h.accountOrigin(ctx, u.ID)
	content := emaillayout.Content{
		Heading: "Two-step sign-in is off",
		Body: emaillayout.Join(
			emaillayout.P("An admin turned off two-step sign-in for your OpenLoc account. When you sign in with your password, we no longer ask for a code."),
			emaillayout.P("You can set it up again in Settings."),
		),
		Button: &emaillayout.Button{Label: "Open Settings", URL: emaillayout.AppURL(origin, "/settings")},
		Notes:  emaillayout.Note("If you did not ask for this, tell your admin and change your password."),
	}
	h.sendLayoutEmail(ctx, origin, u.Email, "Two-step sign-in was turned off for your account", content, "two-step-reset")
}

// accountOrigin is where a person opens their own account settings: the
// Portal's own host for someone who is only a customer, else the app's.
func (h *Handler) accountOrigin(ctx context.Context, userID int64) string {
	if !h.hosts.Two() {
		return h.hosts.App
	}
	orgs, err := h.queries.ListMembershipsWithTenant(ctx, userID)
	if err != nil {
		logging.Warn(ctx, err, "memberships not loaded for an email's link", "account-origin-lookup-failed", logging.UserID(userID))
	}
	team := slices.ContainsFunc(orgs, func(o db.ListMembershipsWithTenantRow) bool { return NormalizeRole(o.Role) != RoleCustomer })
	return h.hosts.ForCustomer(len(orgs) > 0 && !team)
}
