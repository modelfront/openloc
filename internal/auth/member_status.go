package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// SetMemberStatus sets the status of a member of the actor's vendor org, in
// one transaction. Disabled and Archived turn the membership off as
// DisableMember does and give the person's work back. Testing, Active and On
// hold enable a membership that was off (checkEnableRank), then set the
// status; On hold keeps the person's tasks. Only a vendor org has member statuses; nobody sets their
// own, and the rank rule is checkAccessRank. Returns how many tasks went back
// to the queue.
func SetMemberStatus(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64, c ValidStatusChange) (int64, error) {
	var returned int64
	err := database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		if actor.UserID == userID {
			return MemberRuleError{http.StatusBadRequest, "cannot change your own status"}
		}
		t, target, err := accessTarget(ctx, q, actor, userID)
		if err != nil {
			return err
		}
		if t.ClientTenantID == nil {
			return MemberRuleError{http.StatusBadRequest, "only a vendor organization sets member statuses"}
		}
		if c.EndsAccess() {
			if err := checkAccessRank(t.Kind, actor.Role, target.Role, "disable"); err != nil {
				return err
			}
			reason := DisabledOffboarded
			if c.Status == VendorStatusArchived {
				reason = DisabledArchived
			}
			returned, err = disableLocked(ctx, q, t, actor, userID, reason, c.Note)
			return err
		}
		returned, err = setWorkStatusLocked(ctx, q, t, actor, target, c)
		return err
	})
	return returned, err
}

// setWorkStatusLocked is SetMemberStatus for Testing, Active and On hold.
func setWorkStatusLocked(ctx context.Context, q db.Querier, t db.Tenant, actor MemberActor, target db.Membership, c ValidStatusChange) (int64, error) {
	if err := statusRank(t.Kind, actor.Role, target.Role, target.DisabledAt.Valid, target.DisabledReason); err != nil {
		return 0, err
	}
	// The rule again on the locked rows: a role change or a disable that
	// committed after the first read decides.
	roles, err := lockActorAndTarget(ctx, q, actor, target.UserID)
	if err != nil {
		return 0, err
	}
	disabled := target.DisabledAt.Valid || roles.targetReason != nil
	if err := statusRank(t.Kind, roles.actor, roles.target, disabled, roles.targetReason); err != nil {
		return 0, err
	}
	if disabled {
		// ErrNoRows: enabled meanwhile, which is what this wants.
		if _, err := q.EnableMembership(ctx, db.EnableMembershipParams{TenantID: actor.TenantID, UserID: target.UserID}); err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return 0, fmt.Errorf("enable membership: %w", err)
		}
	}
	if _, err := q.SetMembershipWorkStatus(ctx, db.SetMembershipWorkStatusParams{
		TenantID: actor.TenantID, UserID: target.UserID, WorkStatus: c.Status,
		OnHoldUntil: c.OnHoldUntil, Note: c.Note,
	}); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return 0, ErrNotMember
		}
		return 0, fmt.Errorf("set member status: %w", err)
	}
	return 0, nil
}

// statusRank is who may set a member to Testing, Active or On hold: the
// enable rule (checkEnableRank) when the membership is off, otherwise
// checkAccessRank.
func statusRank(kind, actorRole, targetRole string, disabled bool, reason *string) error {
	if disabled {
		return checkEnableRank(kind, actorRole, targetRole, reason)
	}
	return checkAccessRank(kind, actorRole, targetRole, "change the status of")
}

// HandleSetMemberStatus — PUT /api/members/{userID}/status: SetMemberStatus.
// A vendor org's admins. Answers how many tasks went back to the queue.
func (h *Handler) HandleSetMemberStatus(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	var in StatusChange
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	c, err := in.Validate(time.Now())
	if err != nil {
		httputil.ServiceError(w, err, "update", "member status")
		return
	}
	ctx := r.Context()
	n, err := SetMemberStatus(ctx, h.pool, ActorFromContext(ctx), userID, c)
	if err != nil {
		WriteMemberError(w, err)
		return
	}
	logging.Info(ctx, "set a vendor member's status", "vendor-member-status-set",
		logging.UserID(userID), logging.Status(c.Status), logging.Count(int(n)))
	httputil.Data(w, map[string]int64{"returned_tasks": n})
}

// KeepsAnAdminWithout reports whether the org keeps an enabled admin when
// userID is turned off, for a change with no acting admin (the hold sweep).
// It locks the memberships as lockActorAndTarget does, so a member change at
// the same moment waits for it, or it for the change.
func KeepsAnAdminWithout(ctx context.Context, q db.Querier, tenantID, userID int64) (bool, error) {
	rows, err := q.LockMembersAndAdminsForUpdate(ctx, db.LockMembersAndAdminsForUpdateParams{
		TenantID: tenantID, UserIds: []int64{userID},
	})
	if err != nil {
		return false, fmt.Errorf("lock memberships: %w", err)
	}
	targetAdmin, otherAdmins := false, 0
	for _, m := range rows {
		canAct := canActAsAdmin(m.Role, m.DisabledAt)
		if m.UserID == userID {
			targetAdmin = canAct
		} else if canAct && m.ActiveUser {
			otherAdmins++
		}
	}
	return !targetAdmin || otherAdmins > 0, nil
}
