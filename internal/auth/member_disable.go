package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// CheckDisableMember validates turning a member's access to the actor's org
// off by hand without doing it, and returns the org's client when it is a
// vendor org (0 in an ordinary org). Nobody disables themselves; the rank rule
// is checkAccessRank. DisableMember also requires the actor still an enabled
// admin, so the org always keeps one.
func CheckDisableMember(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (int64, error) {
	t, err := checkDisable(ctx, q, actor, userID)
	if err != nil || t.ClientTenantID == nil {
		return 0, err
	}
	return *t.ClientTenantID, nil
}

// checkDisable is CheckDisableMember's rule; it returns the actor's org.
func checkDisable(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (db.Tenant, error) {
	if actor.UserID == userID {
		return db.Tenant{}, MemberRuleError{http.StatusBadRequest, "cannot disable yourself"}
	}
	t, target, err := accessTarget(ctx, q, actor, userID)
	if err != nil {
		return db.Tenant{}, err
	}
	return t, checkAccessRank(t.Kind, actor.Role, target.Role, "disable")
}

// lockForAccessChange takes lockActorAndTarget's locks, then runs the rank
// rule again on the locked rows: a role change that committed after the first
// read decides, not the role read before the lock.
func lockForAccessChange(ctx context.Context, q db.Querier, kind string, actor MemberActor, userID int64, verb string) error {
	roles, err := lockActorAndTarget(ctx, q, actor, userID)
	if err != nil {
		return err
	}
	return checkAccessRank(kind, roles.actor, roles.target, verb)
}

// accessTarget returns the actor's org and the target's membership in it,
// refusing an org kind that has no disabled members (a demo org).
func accessTarget(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (db.Tenant, db.Membership, error) {
	t, err := q.GetTenant(ctx, actor.TenantID)
	if err != nil {
		return db.Tenant{}, db.Membership{}, fmt.Errorf("get tenant: %w", err)
	}
	vendor := t.Kind == TenantKindVendor && t.ClientTenantID != nil
	if !vendor && t.Kind != TenantKindCustomer {
		return db.Tenant{}, db.Membership{}, MemberRuleError{http.StatusBadRequest, "this organization does not disable members"}
	}
	target, err := membership(ctx, q, actor.TenantID, userID)
	if err != nil {
		return db.Tenant{}, db.Membership{}, err
	}
	return t, target, nil
}

// checkAccessRank is who may turn a member's access off or on: an owner or
// admin, and in an ordinary org only for a member whose role ranks strictly
// below theirs (so nobody disables an owner, and an admin never disables
// another admin). A vendor org has no owner, so there its admins act on
// anyone up to admin. verb is "disable" or "enable", for the message.
func checkAccessRank(kind, actorRole, targetRole, verb string) error {
	if !IsAdminRole(actorRole) {
		return MemberRuleError{http.StatusForbidden, "only an owner or admin can " + verb + " a member"}
	}
	if kind == TenantKindVendor {
		if !RoleAtLeast(actorRole, targetRole) {
			return MemberRuleError{http.StatusForbidden, "cannot " + verb + " a member who outranks you"}
		}
		return nil
	}
	if !RoleAbove(actorRole, targetRole) {
		return MemberRuleError{http.StatusForbidden, "you can " + verb + " only a member whose role is below yours"}
	}
	return nil
}

// DisableMember turns a member's access off without removing them: their
// membership is disabled ('offboarded') and, in the same transaction, their
// work goes back: in a vendor org ReleaseVendorMemberWork, in an ordinary org
// what removing them would release (segment holds, open tasks, default
// assignee). They keep their account, their other orgs and the record of what
// they did; the org's admins enable them again. Returns how many of their
// tasks went back to a queue.
func DisableMember(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64) (int64, error) {
	var returned int64
	err := database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		t, err := checkDisable(ctx, q, actor, userID)
		if err != nil {
			return err
		}
		returned, err = disableLocked(ctx, q, t, actor, userID, DisabledOffboarded, nil)
		return err
	})
	return returned, err
}

// disableLocked is DisableMember after checkDisable: it locks the rows, runs
// the rank rule on them, disables the membership for reason with note, and
// releases the person's work. t is the actor's org.
func disableLocked(ctx context.Context, q db.Querier, t db.Tenant, actor MemberActor, userID int64, reason string, note *string) (int64, error) {
	if err := lockForAccessChange(ctx, q, t.Kind, actor, userID, "disable"); err != nil {
		return 0, err
	}
	if _, err := q.DisableMembership(ctx, db.DisableMembershipParams{TenantID: actor.TenantID, UserID: userID, Reason: &reason, Note: note}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotMember
		}
		return 0, fmt.Errorf("disable membership: %w", err)
	}
	if t.ClientTenantID != nil {
		return ReleaseVendorMemberWork(ctx, q, actor.TenantID, *t.ClientTenantID, userID)
	}
	return releaseMemberWork(ctx, q, actor.TenantID, userID)
}

// HandleDisableMember — POST /api/members/{userID}/disable: DisableMember.
// Owner/admin (in a vendor org, its admins). Answers how many tasks went back
// to a queue.
func (h *Handler) HandleDisableMember(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	ctx := r.Context()
	n, err := DisableMember(ctx, h.pool, ActorFromContext(ctx), userID)
	if err != nil {
		WriteMemberError(w, err)
		return
	}
	logging.Info(ctx, "disabled a member by hand", "member-disabled", logging.UserID(userID), logging.Count(int(n)))
	httputil.Data(w, map[string]int64{"returned_tasks": n})
}
