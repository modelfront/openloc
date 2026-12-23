package auth

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Member role changes and removal, shared by the REST handlers and the MCP
// tools. The callers gate both to owner/admin; the rules below add the role
// hierarchy and the last-admin guard.

// ErrNotMember means the target user has no membership in the caller's org.
// It is the same answer for "no such user" and "member of another org".
var ErrNotMember = errors.New("user is not a member of this organization")

// MemberRuleError is a refused change. Status is the HTTP status the REST
// handler answers with; Msg is written for the caller.
type MemberRuleError struct {
	Status int
	Msg    string
}

func (e MemberRuleError) Error() string { return e.Msg }

// assignableRoles is the role model: owner, admin, project_manager,
// linguist, customer.
var assignableRoles = map[string]bool{
	RoleOwner: true, RoleAdmin: true, RoleProjectManager: true, RoleLinguist: true, RoleCustomer: true,
}

// vendorAssignableRoles is assignableRoles without owner: a vendor org has none.
var vendorAssignableRoles = map[string]bool{
	RoleAdmin: true, RoleProjectManager: true, RoleLinguist: true,
}

// checkAssignableRole reports whether role exists in the org's kind.
func checkAssignableRole(ctx context.Context, q db.Querier, tenantID int64, role string) error {
	tenant, err := q.GetTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("get tenant: %w", err)
	}
	if tenant.Kind == TenantKindVendor {
		if !vendorAssignableRoles[role] {
			return MemberRuleError{http.StatusBadRequest, "invalid role: a vendor organization has admins, project managers and linguists"}
		}
		return nil
	}
	if !assignableRoles[role] {
		return MemberRuleError{http.StatusBadRequest, "invalid role"}
	}
	return nil
}

// MemberActor is who asks for a membership change.
type MemberActor struct {
	TenantID int64
	UserID   int64
	Role     string
	// NoOwnMembership marks a caller in the org without a membership of its
	// own (a platform operator in it as itself): no live row of theirs exists
	// to check, so their token's role stands.
	NoOwnMembership bool
}

// CheckRoleChange validates a role change without applying it and returns the
// target's current membership.
//
// The membership lookup runs before the role is validated, so a caller cannot
// tell "no such member" from "bad role" for a user in another org.
func CheckRoleChange(ctx context.Context, q db.Querier, actor MemberActor, userID int64, role string) (db.Membership, error) {
	role = NormalizeRole(role)
	if actor.UserID == userID {
		return db.Membership{}, MemberRuleError{http.StatusBadRequest, "cannot change your own role"}
	}
	target, err := membership(ctx, q, actor.TenantID, userID)
	if err != nil {
		return db.Membership{}, err
	}
	if err := checkAssignableRole(ctx, q, actor.TenantID, role); err != nil {
		return db.Membership{}, err
	}
	// Nobody grants a role above their own or touches a member who outranks
	// them: owner-only capabilities could otherwise be laundered through a
	// second account.
	if !RoleAtLeast(actor.Role, role) {
		return db.Membership{}, MemberRuleError{http.StatusForbidden, "only an owner can grant owner role"}
	}
	if !RoleAtLeast(actor.Role, target.Role) {
		return db.Membership{}, MemberRuleError{http.StatusForbidden, "only an owner can change another owner's role"}
	}
	// A disabled member's role changes only under the rank rule that guards
	// their access, before and after: otherwise an admin could demote an
	// admin an owner disabled and enable them, or an owner could make a
	// disabled member an owner nobody can enable.
	if target.DisabledAt.Valid {
		t, err := q.GetTenant(ctx, actor.TenantID)
		if err != nil {
			return db.Membership{}, fmt.Errorf("get tenant: %w", err)
		}
		for _, r := range []string{target.Role, role} {
			if err := checkAccessRank(t.Kind, actor.Role, r, "change the role of"); err != nil {
				return db.Membership{}, MemberRuleError{http.StatusForbidden, "you can change a disabled member's role only when your role is above both their role and the new one"}
			}
		}
	}
	if enabledAdmin(target) && !isAdminRole(role) {
		if err := requireAnotherAdmin(ctx, q, actor.TenantID, "cannot demote the last admin — at least one admin is required"); err != nil {
			return db.Membership{}, err
		}
	}
	return target, nil
}

// OwnMainRoleKept reports whether the actor changes their own membership and
// keeps their main role: the one change a member makes to themselves, which
// sets only the extra role. It returns their membership when it does.
func OwnMainRoleKept(ctx context.Context, q db.Querier, actor MemberActor, userID int64, role string) (db.Membership, bool, error) {
	if actor.UserID != userID {
		return db.Membership{}, false, nil
	}
	own, err := membership(ctx, q, actor.TenantID, userID)
	if err != nil {
		return db.Membership{}, false, err
	}
	return own, NormalizeRole(own.Role) == NormalizeRole(role), nil
}

// ChangeMemberRole gives the member this one role and no extra role. See
// ChangeMemberRoles.
func ChangeMemberRole(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64, role string) (db.Membership, error) {
	return ChangeMemberRoles(ctx, b, actor, userID, []string{role})
}

// ChangeMemberRoles applies a role change that CheckRoleChange accepts for the
// main role (SplitRoles) and returns the membership as it was before. A
// member may change their own extra role while their main role stays. It
// takes the locks a disable takes (LockMembersAndAdminsForUpdate) before the
// rules read anything, so a disable or another change at the same moment is
// seen first, and the actor acts with the role on their locked row.
func ChangeMemberRoles(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64, roles []string) (db.Membership, error) {
	role, extras, splitErr := SplitRoles(roles)
	var prev db.Membership
	err := database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		actor, err := lockLiveActor(ctx, q, actor, userID)
		if err != nil {
			return err
		}
		// A member's own change keeps their main role and sets only the extra
		// role: an owner who also translates adds linguist themselves.
		if splitErr == nil {
			own, kept, err := OwnMainRoleKept(ctx, q, actor, userID, role)
			if err != nil {
				return err
			}
			if kept {
				prev = own
				if err := q.SetMembershipExtraRoles(ctx, db.SetMembershipExtraRolesParams{UserID: userID, TenantID: actor.TenantID, ExtraRoles: extras}); err != nil {
					return fmt.Errorf("update extra roles: %w", err)
				}
				return nil
			}
		}
		if prev, err = CheckRoleChange(ctx, q, actor, userID, role); err != nil {
			return err
		}
		// After the membership lookup, so a caller cannot tell "no such
		// member" from "bad roles" for a user in another org.
		if splitErr != nil {
			return MemberRuleError{http.StatusBadRequest, splitErr.Error()}
		}
		// Only a customer has a portal right of their own: one who leaves the
		// role drops it, before the role changes (the query keys on it).
		// Their request to join the team is answered.
		if prev.Role == storedCustomerRole && StoredRole(role) != storedCustomerRole {
			if _, err := q.SetMembershipPortalHuman(ctx, db.SetMembershipPortalHumanParams{UserID: userID, TenantID: actor.TenantID}); err != nil {
				return fmt.Errorf("clear portal right: %w", err)
			}
			if err := q.CloseJoinRequest(ctx, db.CloseJoinRequestParams{TenantID: actor.TenantID, UserID: userID}); err != nil {
				return fmt.Errorf("close join request: %w", err)
			}
		}
		if err := q.UpdateMembershipRole(ctx, db.UpdateMembershipRoleParams{UserID: userID, TenantID: actor.TenantID, Role: StoredRole(role)}); err != nil {
			return fmt.Errorf("update membership role: %w", err)
		}
		if err := q.SetMembershipExtraRoles(ctx, db.SetMembershipExtraRolesParams{UserID: userID, TenantID: actor.TenantID, ExtraRoles: extras}); err != nil {
			return fmt.Errorf("update extra roles: %w", err)
		}
		return nil
	})
	if err != nil {
		return db.Membership{}, err
	}
	return prev, nil
}

// CheckRemoveMember validates removing a user from the org without doing it
// and returns the target's membership.
func CheckRemoveMember(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (db.Membership, error) {
	if actor.UserID == userID {
		return db.Membership{}, MemberRuleError{http.StatusBadRequest, "cannot remove yourself"}
	}
	target, err := membership(ctx, q, actor.TenantID, userID)
	if err != nil {
		return db.Membership{}, err
	}
	if !RoleAtLeast(actor.Role, target.Role) {
		return db.Membership{}, MemberRuleError{http.StatusForbidden, "only an owner can remove another owner"}
	}
	if enabledAdmin(target) {
		if err := requireAnotherAdmin(ctx, q, actor.TenantID, "cannot remove the last active admin/owner"); err != nil {
			return db.Membership{}, err
		}
	}
	return target, nil
}

// RemoveMember deletes the user's membership in this org and, in the same
// transaction, takes them off the org's work: every segment they hold there is
// released, their open tasks go back to the unassigned queue, no workflow step
// names them as default assignee (and, in a vendor org, their open client
// tasks go back to the vendor's queue). Their identity and
// memberships in other orgs stay. A membership is a link row, so the delete
// is hard.
func RemoveMember(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64) error {
	return database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		if _, err := CheckRemoveMember(ctx, q, actor, userID); err != nil {
			return err
		}
		if _, err := lockActorAndTarget(ctx, q, actor, userID); err != nil {
			return err
		}
		if _, err := releaseMemberWork(ctx, q, actor.TenantID, userID); err != nil {
			return err
		}
		if err := releaseVendorWork(ctx, q, actor.TenantID, userID); err != nil {
			return err
		}
		if err := q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: userID, TenantID: actor.TenantID}); err != nil {
			return fmt.Errorf("delete membership: %w", err)
		}
		return nil
	})
}

// releaseOrgWork takes a member who leaves or is disabled off the org's own
// workflows: their open tasks lose their person and no step names them as
// default assignee. Returns how many tasks, task parts and filtered view
// tasks went back to the queue.
func releaseOrgWork(ctx context.Context, q db.Querier, tenantID, userID int64) (int64, error) {
	n, err := q.UnassignMemberOpenTasks(ctx, db.UnassignMemberOpenTasksParams{TenantID: tenantID, UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("unassign open tasks: %w", err)
	}
	parts, err := q.UnassignMemberOpenParts(ctx, db.UnassignMemberOpenPartsParams{TenantID: tenantID, UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("unassign open parts: %w", err)
	}
	n += parts
	viewTasks, err := q.UnassignMemberOpenViewTasks(ctx, db.UnassignMemberOpenViewTasksParams{TenantID: tenantID, UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("unassign open view tasks: %w", err)
	}
	n += viewTasks
	if err := q.ClearMemberStepDefaults(ctx, db.ClearMemberStepDefaultsParams{TenantID: tenantID, UserID: &userID}); err != nil {
		return 0, fmt.Errorf("clear step default assignees: %w", err)
	}
	if err := q.ClearMemberLibraryDefaults(ctx, db.ClearMemberLibraryDefaultsParams{TenantID: tenantID, UserID: &userID}); err != nil {
		return 0, fmt.Errorf("clear library default assignees: %w", err)
	}
	return n, nil
}

// releaseVendorWork undoes what a vendor org's member held on its client's
// work (ReleaseVendorMemberWork). Nothing for an ordinary org.
func releaseVendorWork(ctx context.Context, q db.Querier, tenantID, userID int64) error {
	t, err := q.GetTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("get tenant: %w", err)
	}
	if t.Kind != TenantKindVendor || t.ClientTenantID == nil {
		return nil
	}
	_, err = ReleaseVendorMemberWork(ctx, q, tenantID, *t.ClientTenantID, userID)
	return err
}

// ReleaseVendorMemberWork is what a vendor org's member gives back when they
// leave it or lose access to it (removed, disabled by hand or for disuse):
// their open tasks go back to the vendor's queue, except a task they handed
// in, which waits for the vendor's delivery, and their segment holds in the
// client's projects are released. The caller runs it in the transaction that
// ends their access. Returns how many tasks went back to the queue.
func ReleaseVendorMemberWork(ctx context.Context, q db.Querier, vendorTenantID, clientTenantID, userID int64) (int64, error) {
	n, err := q.ReturnVendorTasksToQueue(ctx, db.ReturnVendorTasksToQueueParams{VendorTenantID: &vendorTenantID, UserID: &userID})
	if err != nil {
		return 0, fmt.Errorf("return vendor tasks to queue: %w", err)
	}
	if err := q.DeleteUserHoldsInTenant(ctx, db.DeleteUserHoldsInTenantParams{TenantID: clientTenantID, UserID: userID}); err != nil {
		return 0, fmt.Errorf("release client segment holds: %w", err)
	}
	return n, nil
}

// lockActorAndTarget locks the acting admin's and the target's memberships,
// with the org's other enabled admins, in user order, before a member change
// writes anything: two changes at the same moment both passed the tenant
// gate, and the lock lets the second one see the first. The actor's locked row decides
// on its live state (still there, enabled, an admin), so the org keeps an
// enabled admin. A caller without a membership of its own (a platform operator
// in the org as itself) has no such row; it may not take away the last
// enabled admin instead. Every way out takes the memberships before any task row,
// the order a reject reopening a member's step takes them in too.
func lockActorAndTarget(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (lockedRoles, error) {
	rows, err := q.LockMembersAndAdminsForUpdate(ctx, db.LockMembersAndAdminsForUpdateParams{
		TenantID: actor.TenantID, UserIds: []int64{actor.UserID, userID},
	})
	if err != nil {
		return lockedRoles{}, fmt.Errorf("lock memberships: %w", err)
	}
	roles := lockedRoles{actor: actor.Role}
	actorOK, targetFound, targetAdmin, otherAdmins := false, false, false, 0
	for _, m := range rows {
		canAct := canActAsAdmin(m.Role, m.DisabledAt)
		switch m.UserID {
		case actor.UserID:
			actorOK, roles.actor = canAct, m.Role
		case userID:
			targetFound, targetAdmin, roles.target = true, canAct, m.Role
			roles.targetReason = m.DisabledReason
		default:
			if canAct && m.ActiveUser {
				otherAdmins++
			}
		}
	}
	if !actorOK && !actor.NoOwnMembership {
		return lockedRoles{}, MemberRuleError{http.StatusConflict, "your own access to this organization has ended"}
	}
	if !targetFound {
		return lockedRoles{}, ErrNotMember
	}
	if actor.NoOwnMembership && targetAdmin && otherAdmins == 0 {
		return lockedRoles{}, MemberRuleError{http.StatusConflict, "the organization must keep an enabled admin"}
	}
	return roles, nil
}

// lockLiveActor takes lockActorAndTarget's locks and returns the actor with
// the role on their locked row. Refused when they are no longer an enabled
// admin. It does not check that the org keeps an admin: the caller does when
// its change could take one away.
func lockLiveActor(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (MemberActor, error) {
	rows, err := q.LockMembersAndAdminsForUpdate(ctx, db.LockMembersAndAdminsForUpdateParams{
		TenantID: actor.TenantID, UserIds: []int64{actor.UserID, userID},
	})
	if err != nil {
		return actor, fmt.Errorf("lock memberships: %w", err)
	}
	if actor.NoOwnMembership {
		return actor, nil
	}
	live, ok := lockedAdminRole(rows, actor.UserID)
	if !ok {
		return actor, MemberRuleError{http.StatusConflict, "your own access to this organization has ended"}
	}
	actor.Role = live
	return actor, nil
}

// lockedAdminRole is the role on userID's locked row, and whether that row is
// an enabled admin's: who may still change members.
func lockedAdminRole(rows []db.LockMembersAndAdminsForUpdateRow, userID int64) (string, bool) {
	for _, m := range rows {
		if m.UserID == userID {
			return m.Role, canActAsAdmin(m.Role, m.DisabledAt)
		}
	}
	return "", false
}

// lockedRoles are the actor's and the target's roles as their locked rows
// have them. An actor without a membership of its own keeps its token's role.
// lockedRoles is what the locked rows say: the actor's and the target's role,
// and why the target is disabled (nil while enabled).
type lockedRoles struct {
	actor, target string
	targetReason  *string
}

func membership(ctx context.Context, q db.Querier, tenantID, userID int64) (db.Membership, error) {
	m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: userID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.Membership{}, ErrNotMember
	}
	if err != nil {
		return db.Membership{}, fmt.Errorf("get membership: %w", err)
	}
	return m, nil
}

// ActorFromContext is the authenticated caller as a MemberActor.
func ActorFromContext(ctx context.Context) MemberActor {
	a := MemberActor{TenantID: TenantIDFromContext(ctx), UserID: UserIDFromContext(ctx), Role: RoleFromContext(ctx)}
	if c, ok := ClaimsFromContext(ctx); ok && !c.OwnMembership() {
		a.NoOwnMembership = true
	}
	return a
}

func isAdminRole(role string) bool { return role == RoleOwner || role == RoleAdmin }

// enabledAdmin reports an admin or owner whose access the org has not turned
// off: the members the last-admin guard keeps. Demoting or removing a
// disabled admin leaves the org as many admins who can act.
func enabledAdmin(m db.Membership) bool { return canActAsAdmin(m.Role, m.DisabledAt) }

// canActAsAdmin reports a membership that may change members: an admin or
// owner whose access the org has not turned off. It takes the two columns, as
// the membership rows the queries return are different types.
func canActAsAdmin(role string, disabledAt pgtype.Timestamptz) bool {
	return isAdminRole(role) && !disabledAt.Valid
}

// requireAnotherAdmin refuses when the org has at most one active, enabled
// admin/owner.
func requireAnotherAdmin(ctx context.Context, q db.Querier, tenantID int64, msg string) error {
	n, err := q.CountAdminsInTenant(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("count admins: %w", err)
	}
	if n <= 1 {
		return MemberRuleError{http.StatusConflict, msg}
	}
	return nil
}

// WriteMemberError answers a member-change error over HTTP.
func WriteMemberError(w http.ResponseWriter, err error) {
	var rule MemberRuleError
	switch {
	case errors.As(err, &rule):
		httputil.Error(w, rule.Status, rule.Msg)
	case errors.Is(err, ErrNotMember):
		httputil.NotFound(w, "user")
	default:
		// Records the cause on the request's log line.
		httputil.ServiceError(w, err, "update", "member")
	}
}

// MayHoldTask reports whether a person may get a task: an active user with
// an enabled membership, not on hold, of the org that gives them the task,
// the vendor org for a task in a vendor's queue (vendorTenantID set, and the
// vendor taking new work: VendorUsable), otherwise the job's org. Every path
// that puts a step's default or earlier assignee on a task checks it, so a
// person who left, lost access or is on hold gets no task and no notification.
func MayHoldTask(ctx context.Context, q db.Querier, tenantID int64, vendorTenantID *int64, userID int64) (bool, error) {
	_, ok, err := TaskHolder(ctx, q, tenantID, vendorTenantID, userID)
	return ok, err
}

// MayKeepTask is MayHoldTask for a task a manager already gave the person:
// being on hold (the person or their vendor org) does not take it away, only
// losing access does. A step's turn coming keeps such a task where it is.
func MayKeepTask(ctx context.Context, q db.Querier, tenantID int64, vendorTenantID *int64, userID int64) (bool, error) {
	_, ok, err := taskHolder(ctx, q, tenantID, vendorTenantID, userID, false)
	return ok, err
}

// TaskHolder is MayHoldTask that also returns the person when they may hold
// the task. A failed lookup is an error, never a "may not".
func TaskHolder(ctx context.Context, q db.Querier, tenantID int64, vendorTenantID *int64, userID int64) (db.User, bool, error) {
	return taskHolder(ctx, q, tenantID, vendorTenantID, userID, true)
}

// taskHolder is TaskHolder; newWork also refuses a person or vendor org on
// hold.
func taskHolder(ctx context.Context, q db.Querier, tenantID int64, vendorTenantID *int64, userID int64, newWork bool) (db.User, bool, error) {
	org := tenantID
	if vendorTenantID != nil {
		org = *vendorTenantID
		check := VendorReachable
		if newWork {
			check = VendorUsable
		}
		usable, err := check(ctx, q, org)
		if err != nil || !usable {
			return db.User{}, false, err
		}
	}
	m, err := membership(ctx, q, org, userID)
	if err != nil {
		if errors.Is(err, ErrNotMember) {
			return db.User{}, false, nil
		}
		return db.User{}, false, err
	}
	if m.DisabledAt.Valid || (newWork && m.WorkStatus == VendorStatusOnHold) {
		return db.User{}, false, nil
	}
	u, err := q.GetUser(ctx, userID)
	if errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, false, nil
	}
	if err != nil {
		return db.User{}, false, fmt.Errorf("get user: %w", err)
	}
	return u, u.IsActive, nil
}
