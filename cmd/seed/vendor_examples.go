package main

import (
	"context"
	"log"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/ptr"
	"openloc/internal/seedid"
)

// seedVendorExamples adds more vendor orgs of the seed organization, so its
// Vendors list shows each status: one in Testing with three admins, two of
// them disabled for disuse; one the client disabled; one on hold, disabled
// in two weeks; one archived. They get no tasks.
func seedVendorExamples(ctx context.Context, q *db.Queries, clientID int64) {
	if t := ensureVendorTenant(ctx, q, seedid.VendorPartlyIdleOrgName, seedid.VendorPartlyIdleOrgSlug, clientID); t != nil {
		seedVendorPeople(ctx, q, t.ID, []seedVendor{
			{"globex-admin@" + seedid.VendorOrgEmailDomain, "Gail Active", auth.RoleAdmin, [][2]string{{"en", "it"}}, 0, false},
			{"globex-admin-idle-1@" + seedid.VendorOrgEmailDomain, "Gus Idle", auth.RoleAdmin, nil, 110, true},
			{"globex-admin-idle-2@" + seedid.VendorOrgEmailDomain, "Greta Idle", auth.RoleAdmin, nil, 130, true},
		})
		seedVendorStatus(ctx, q, clientID, t, auth.VendorStatusTesting, nil, pgtype.Timestamptz{})
	}
	if t := ensureVendorTenant(ctx, q, seedid.VendorTurnedOffOrgName, seedid.VendorTurnedOffOrgSlug, clientID); t != nil {
		seedVendorPeople(ctx, q, t.ID, []seedVendor{
			{"initech-admin@" + seedid.VendorOrgEmailDomain, "Ian Offline", auth.RoleAdmin, [][2]string{{"en", "pt"}}, 0, false},
		})
		seedVendorStatus(ctx, q, clientID, t, auth.VendorStatusDisabled, ptr.To("Contract ended"), pgtype.Timestamptz{})
	}
	if t := ensureVendorTenant(ctx, q, seedid.VendorOnHoldOrgName, seedid.VendorOnHoldOrgSlug, clientID); t != nil {
		seedVendorPeople(ctx, q, t.ID, []seedVendor{
			{"umbrella-admin@" + seedid.VendorOrgEmailDomain, "Uma Away", auth.RoleAdmin, [][2]string{{"en", "nl"}}, 0, false},
		})
		disableAt := pgtype.Timestamptz{Time: time.Now().UTC().AddDate(0, 0, 14).Truncate(time.Hour), Valid: true}
		seedVendorStatus(ctx, q, clientID, t, auth.VendorStatusOnHold, ptr.To("Office closed for the holidays"), disableAt)
	}
	if t := ensureVendorTenant(ctx, q, seedid.VendorArchivedOrgName, seedid.VendorArchivedOrgSlug, clientID); t != nil {
		seedVendorPeople(ctx, q, t.ID, []seedVendor{
			{"hooli-admin@" + seedid.VendorOrgEmailDomain, "Hal Former", auth.RoleAdmin, [][2]string{{"en", "sv"}}, 0, false},
		})
		seedVendorStatus(ctx, q, clientID, t, auth.VendorStatusArchived, nil, pgtype.Timestamptz{})
	}
}

// seedVendorStatus sets a seed vendor org's status, as its client would.
func seedVendorStatus(ctx context.Context, q *db.Queries, clientID int64, t *db.Tenant, status string, note *string, until pgtype.Timestamptz) {
	var err error
	if status == auth.VendorStatusDisabled || status == auth.VendorStatusArchived {
		_, err = q.DisableVendorOrg(ctx, db.DisableVendorOrgParams{VendorTenantID: t.ID, ClientTenantID: &clientID, Kind: &status, Note: note})
	} else {
		_, err = q.SetVendorWorkStatus(ctx, db.SetVendorWorkStatusParams{VendorTenantID: t.ID, ClientTenantID: &clientID, WorkStatus: status, OnHoldUntil: until, Note: note})
	}
	if err != nil {
		log.Printf("⚠ Failed to set the status of the vendor org %s: %v", t.Name, err)
		return
	}
	log.Printf("✓ Vendor org: %s (ID: %d), %s", t.Name, t.ID, status)
}
