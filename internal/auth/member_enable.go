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

// CheckEnableMember validates giving a disabled member their access back
// without doing it: checkEnableRank.
func CheckEnableMember(ctx context.Context, q db.Querier, actor MemberActor, userID int64) error {
	_, err := checkEnable(ctx, q, actor, userID)
	return err
}

// checkEnable is CheckEnableMember's rule; it returns the actor's org.
func checkEnable(ctx context.Context, q db.Querier, actor MemberActor, userID int64) (db.Tenant, error) {
	t, target, err := accessTarget(ctx, q, actor, userID)
	if err != nil {
		return db.Tenant{}, err
	}
	return t, checkEnableRank(t.Kind, actor.Role, target.Role, target.DisabledReason)
}

// EnableMember enables a member this org disabled, for disuse or by hand.
// Their earlier tasks do not come back. ErrNotMember when the person has no
// disabled membership here.
func EnableMember(ctx context.Context, b database.TxBeginner, actor MemberActor, userID int64) error {
	return database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
		t, err := checkEnable(ctx, q, actor, userID)
		if err != nil {
			return err
		}
		// The rule again on the locked rows: a role change or a new disable
		// that committed after the first read decides.
		roles, err := lockActorAndTarget(ctx, q, actor, userID)
		if err != nil {
			return err
		}
		if err := checkEnableRank(t.Kind, roles.actor, roles.target, roles.targetReason); err != nil {
			return err
		}
		if _, err := q.EnableMembership(ctx, db.EnableMembershipParams{TenantID: actor.TenantID, UserID: userID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotMember
			}
			return fmt.Errorf("enable membership: %w", err)
		}
		return nil
	})
}

// HandleEnableMember — POST /api/members/{userID}/enable: EnableMember.
// Owner/admin; a project manager or linguist enables nobody. 404 when the
// person has no disabled membership here.
func (h *Handler) HandleEnableMember(w http.ResponseWriter, r *http.Request) {
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	ctx := r.Context()
	if err := EnableMember(ctx, h.pool, ActorFromContext(ctx), userID); err != nil {
		WriteMemberError(w, err)
		return
	}
	logging.Info(ctx, "enabled a disabled member", "member-enabled", logging.UserID(userID))
	httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

// HandleEnableVendorAdmin lets a client org enable an admin that one of its
// vendor orgs disabled for disuse, whether or not the vendor has another
// admin. Owner/admin of the client; a vendor org never reaches it (the
// barrier refuses the route). 404 unless the person is a disabled admin of a
// vendor of this client.
func (h *Handler) HandleEnableVendorAdmin(w http.ResponseWriter, r *http.Request) {
	vendorID, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return
	}
	userID, err := httputil.ParseID(r, "userID")
	if err != nil {
		httputil.BadRequest(w, "invalid user ID")
		return
	}
	ctx := r.Context()
	clientID := TenantIDFromContext(ctx)
	m, err := h.queries.EnableVendorAdmin(ctx, db.EnableVendorAdminParams{ClientTenantID: &clientID, VendorTenantID: vendorID, UserID: userID})
	if httputil.DBError(w, err, "disabled vendor admin") {
		return
	}
	logging.Info(ctx, "enabled a disabled vendor admin", "vendor-admin-enabled",
		logging.TenantID(vendorID), logging.UserID(m.UserID))
	httputil.JSON(w, http.StatusOK, map[string]string{"status": "ok"})
}
