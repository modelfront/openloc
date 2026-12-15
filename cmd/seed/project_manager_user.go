package main

import (
	"context"
	"log"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
)

// seedProjectManager gives the seed organization an in-house project manager,
// so the manager role (assigning work, sending it to a vendor) can be tried
// as someone other than the owner.
func seedProjectManager(ctx context.Context, q *db.Queries, tenantID int64) {
	pm, err := ensureSeedUser(ctx, q, seedid.ProjectManagerEmail, seedid.ProjectManagerName)
	if err == nil {
		err = ensureSeedMember(ctx, q, pm.ID, tenantID, auth.RoleProjectManager)
	}
	if err != nil {
		log.Printf("⚠ Failed to seed the project manager: %v", err)
	}
}

// seedDisabledLinguist gives the seed organization a linguist whose access an
// admin turned off, so the Disabled chip and Enable access can be tried.
func seedDisabledLinguist(ctx context.Context, q *db.Queries, tenantID int64) {
	u, err := ensureSeedUser(ctx, q, seedid.DisabledLinguistEmail, seedid.DisabledLinguistName)
	if err == nil {
		err = ensureSeedMember(ctx, q, u.ID, tenantID, auth.RoleLinguist)
	}
	if err == nil {
		_, err = q.DisableMembership(ctx, db.DisableMembershipParams{TenantID: tenantID, UserID: u.ID, Reason: ptr.To(auth.DisabledOffboarded)})
	}
	if err != nil {
		log.Printf("⚠ Failed to seed the disabled linguist: %v", err)
	}
}
