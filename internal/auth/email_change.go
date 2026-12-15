package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/mail"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// DisabledEmailChanged is the disabled_reason of a membership the person's
// own email change turned off.
const DisabledEmailChanged = "email_changed"

// maxEmailLen is the longest address SMTP carries (RFC 5321 path limit).
const maxEmailLen = 254

var (
	// ErrEmailTaken: the new address belongs to another account. Accounts
	// are never merged.
	ErrEmailTaken = errors.New("auth: email belongs to another account")
	// ErrSameEmail: the new address is the current one.
	ErrSameEmail = errors.New("auth: email unchanged")
	// ErrEmailChangeAccount: the account is gone or deactivated.
	ErrEmailChangeAccount = errors.New("auth: account not active")
)

// EmailChangeOrg is one org an email change touches.
type EmailChangeOrg struct {
	TenantID int64  `json:"tenant_id"`
	Name     string `json:"name"`
	Role     string `json:"role"`
	// Needs, on a blocking org, is the role another member must have first:
	// "admin" or "owner".
	Needs string `json:"needs,omitempty"`
}

// EmailChangeBlockedError lists the orgs where nobody else could enable the
// person again after the change.
type EmailChangeBlockedError struct{ Orgs []EmailChangeOrg }

func (e EmailChangeBlockedError) Error() string {
	return fmt.Sprintf("auth: email change blocked in %d organization(s)", len(e.Orgs))
}

// mayEnableAfterEmailChange is who enables a member whose own email change
// disabled them: any enabled owner or admin of the org, except that only an
// owner enables an owner. A vendor org has no owner: any of its admins.
func mayEnableAfterEmailChange(kind, actorRole, targetRole string) bool {
	if !isAdminRole(actorRole) {
		return false
	}
	if kind == TenantKindVendor {
		return RoleAtLeast(actorRole, targetRole)
	}
	return targetRole != RoleOwner || actorRole == RoleOwner
}

// checkEnableRank is the rule for enabling a disabled member: the rank rule
// (checkAccessRank), or mayEnableAfterEmailChange when their own email change
// disabled them.
func checkEnableRank(kind, actorRole, targetRole string, reason *string) error {
	if reason == nil || *reason != DisabledEmailChanged {
		return checkAccessRank(kind, actorRole, targetRole, "enable")
	}
	if mayEnableAfterEmailChange(kind, actorRole, targetRole) {
		return nil
	}
	if !isAdminRole(actorRole) {
		return MemberRuleError{http.StatusForbidden, "only an owner or admin can enable a member"}
	}
	return MemberRuleError{http.StatusForbidden, "only an owner can enable an owner"}
}

// emailChangePlan is what an email change does, read from the locked rows:
// the orgs whose membership it disables, the orgs whose enablers are told
// (those, and the orgs still waiting to enable the person after an earlier
// change), who may enable the person in each, and the orgs that block it.
type emailChangePlan struct {
	disable  []EmailChangeOrg
	notify   []EmailChangeOrg
	enablers map[int64][]int64 // tenant → user ids who may enable the person
	blocked  []EmailChangeOrg
}

// planEmailChange reads LockEmailChangeMembers' rows for userID. A membership
// already disabled is left as it is and blocks nothing; its enablers are told
// again when an earlier change disabled it. An enabled one is disabled; it
// blocks when no other active, enabled member may enable the person there
// afterwards.
func planEmailChange(userID int64, rows []db.LockEmailChangeMembersRow) emailChangePlan {
	plan := emailChangePlan{enablers: map[int64][]int64{}}
	own := map[int64]db.LockEmailChangeMembersRow{}
	var order []int64
	for _, r := range rows {
		if r.UserID == userID {
			own[r.TenantID] = r
			order = append(order, r.TenantID)
		}
	}
	for _, r := range rows {
		me, ok := own[r.TenantID]
		if !ok || r.UserID == userID || !r.ActiveUser || !canActAsAdmin(r.Role, r.DisabledAt) {
			continue
		}
		if mayEnableAfterEmailChange(r.TenantKind, r.Role, me.Role) {
			plan.enablers[r.TenantID] = append(plan.enablers[r.TenantID], r.UserID)
		}
	}
	for _, tenantID := range order {
		me := own[tenantID]
		org := EmailChangeOrg{TenantID: tenantID, Name: me.TenantName, Role: NormalizeRole(me.Role)}
		if me.DisabledAt.Valid {
			if me.DisabledReason != nil && *me.DisabledReason == DisabledEmailChanged {
				plan.notify = append(plan.notify, org)
			}
			continue
		}
		plan.disable = append(plan.disable, org)
		plan.notify = append(plan.notify, org)
		if len(plan.enablers[tenantID]) == 0 {
			org.Needs = RoleAdmin
			if me.Role == RoleOwner && me.TenantKind != TenantKindVendor {
				org.Needs = RoleOwner
			}
			plan.blocked = append(plan.blocked, org)
		}
	}
	return plan
}

// emailChanged is a committed email change: what the notices after it need.
type emailChanged struct {
	user     db.User // with the new email
	oldEmail string
	plan     emailChangePlan
}

// changeEmail moves userID to newEmail (normalized, already proven theirs)
// in one transaction: the rule on locked rows, the email, every enabled
// membership disabled ('email_changed', the old address kept for whoever
// enables), connected apps and open email-change links ended. Sessions
// issued before the change end through users.email_changed_at.
func changeEmail(ctx context.Context, b database.TxBeginner, userID int64, newEmail string) (emailChanged, error) {
	var out emailChanged
	err := database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		u, err := q.LockUserForEmailChange(ctx, userID)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrEmailChangeAccount
		}
		if err != nil {
			return fmt.Errorf("lock user: %w", err)
		}
		if u.Email == newEmail {
			return ErrSameEmail
		}
		rows, err := q.LockEmailChangeMembers(ctx, userID)
		if err != nil {
			return fmt.Errorf("lock memberships: %w", err)
		}
		plan := planEmailChange(userID, rows)
		if len(plan.blocked) > 0 {
			return EmailChangeBlockedError{Orgs: plan.blocked}
		}
		switch _, err := q.GetUserByEmail(ctx, newEmail); {
		case err == nil:
			return ErrEmailTaken
		case !errors.Is(err, pgx.ErrNoRows):
			return fmt.Errorf("look up new email: %w", err)
		}
		// The app's clock, not the database's: the session minted after the
		// change must not look older than it.
		now := pgtype.Timestamptz{Time: time.Now(), Valid: true}
		if err := q.SetUserEmail(ctx, db.SetUserEmailParams{ID: userID, Email: newEmail, EmailChangedAt: now}); err != nil {
			if httputil.IsUniqueViolation(err) {
				return ErrEmailTaken
			}
			return fmt.Errorf("set email: %w", err)
		}
		tenantIDs := make([]int64, len(plan.disable))
		for i, o := range plan.disable {
			tenantIDs[i] = o.TenantID
		}
		old := u.Email
		if _, err := q.DisableMembershipsForEmailChange(ctx, db.DisableMembershipsForEmailChangeParams{
			UserID: userID, TenantIds: tenantIDs, PreviousEmail: &old,
		}); err != nil {
			return fmt.Errorf("disable memberships: %w", err)
		}
		if err := q.RevokeUserOAuthTokens(ctx, userID); err != nil {
			return fmt.Errorf("revoke connected apps: %w", err)
		}
		if err := q.DeleteUserOAuthCodes(ctx, userID); err != nil {
			return fmt.Errorf("drop authorization codes: %w", err)
		}
		if err := q.DeleteEmailChangeTokensForUser(ctx, userID); err != nil {
			return fmt.Errorf("drop email change links: %w", err)
		}
		if u.Name == u.Email {
			u.Name = newEmail
		}
		u.Email, u.EmailChangedAt = newEmail, now
		out = emailChanged{user: u, oldEmail: old, plan: plan}
		return nil
	})
	return out, err
}

// parseNewEmail normalizes a typed address and checks it is one plain
// address ("a@b.example", no display name).
func parseNewEmail(raw string) (string, bool) {
	email := normalizeEmail(raw)
	if email == "" || len(email) > maxEmailLen {
		return "", false
	}
	addr, err := mail.ParseAddress(email)
	if err != nil || addr.Address != email {
		return "", false
	}
	return email, true
}
