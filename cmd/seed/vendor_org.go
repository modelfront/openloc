package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// ensureSeedUser returns the identity with this email, creating it (no
// password: dev login and Google only) when it is missing.
func ensureSeedUser(ctx context.Context, q *db.Queries, email, name string) (db.User, error) {
	user, err := q.GetUserByEmail(ctx, email)
	if err == nil {
		return user, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return db.User{}, fmt.Errorf("look up %s: %w", email, err)
	}
	user, err = q.CreateUser(ctx, db.CreateUserParams{Email: email, Name: name})
	if err != nil {
		return db.User{}, fmt.Errorf("create %s: %w", email, err)
	}
	return user, nil
}

// ensureSeedMember gives the user exactly this role in the tenant, written as
// the database stores it.
func ensureSeedMember(ctx context.Context, q *db.Queries, userID, tenantID int64, role string) error {
	role = auth.StoredRole(role)
	if err := q.CreateMembership(ctx, db.CreateMembershipParams{UserID: userID, TenantID: tenantID, Role: role}); err != nil {
		return err
	}
	return q.UpdateMembershipRole(ctx, db.UpdateMembershipRoleParams{UserID: userID, TenantID: tenantID, Role: role})
}

// seedPairs gives a member of the tenant these language pairs (source,
// target); a pair they have stays as it is.
func seedPairs(ctx context.Context, q *db.Queries, tenantID, userID int64, pairs [][2]string) error {
	for _, pair := range pairs {
		if err := q.InsertUserLanguagePair(ctx, db.InsertUserLanguagePairParams{
			UserID: userID, SourceLang: pair[0], TargetLang: pair[1], TenantID: tenantID,
		}); err != nil {
			return err
		}
	}
	return nil
}

// seedVendor is one person of a seed vendor org. pairs give the client's
// Vendors list a Languages column to show and filter; unusedDays dates the
// last use; disabled marks the membership disabled after the warning, as the
// inactivity sweep would.
type seedVendor struct {
	email, name, role string
	pairs             [][2]string
	unusedDays        int
	disabled          bool
}

// ensureVendorTenant returns the vendor org with this slug, a vendor of
// clientID, creating it when it is missing. Nil when the slug belongs to
// another org or the org could not be made.
func ensureVendorTenant(ctx context.Context, q *db.Queries, name, slug string, clientID int64) *db.Tenant {
	tenant, err := q.GetTenantBySlug(ctx, slug)
	if errors.Is(err, pgx.ErrNoRows) {
		tenant, err = q.CreateVendorTenant(ctx, db.CreateVendorTenantParams{Name: name, Slug: slug, ClientTenantID: clientID})
	}
	if err != nil {
		log.Printf("⚠ Failed to create the vendor org %s: %v", name, err)
		return nil
	}
	if tenant.Kind != auth.TenantKindVendor || tenant.ClientTenantID == nil || *tenant.ClientTenantID != clientID {
		log.Printf("⚠ Slug %q is taken by an org that is not a seed vendor org; skipped", slug)
		return nil
	}
	// Accepted, so its people are not held at sign-in.
	if err := auth.RecordStoreTerms(ctx, q, tenant.ID, 0, ""); err != nil {
		log.Printf("⚠ Failed to accept the Store Terms for %s: %v", name, err)
	}
	return &tenant
}

// seedVendorPeople adds the people to the vendor org with their roles,
// pairs and idle dates. Reseeding restores the dates, so the demo always
// shows the same states.
func seedVendorPeople(ctx context.Context, q *db.Queries, tenantID int64, people []seedVendor) {
	for _, p := range people {
		user, err := ensureSeedUser(ctx, q, p.email, p.name)
		if err == nil {
			err = ensureSeedMember(ctx, q, user.ID, tenantID, p.role)
		}
		if err == nil {
			err = seedPairs(ctx, q, tenantID, user.ID, p.pairs)
		}
		if err == nil {
			err = q.SeedMembershipIdle(ctx, seedIdle(tenantID, user.ID, p.unusedDays, p.disabled))
		}
		if err != nil {
			log.Printf("⚠ Failed to add %s to the vendor org: %v", p.email, err)
		}
	}
}

// seedVendorOrg makes "Acme Vendors" a vendor org of the seed organization
// (clientID), with an admin, a project manager and a linguist, plus idle
// people: a disabled admin, a disabled linguist and one about to be warned.
// A vendor org has no owner. Returns its id, 0 when it could not be made.
func seedVendorOrg(ctx context.Context, q *db.Queries, clientID int64) int64 {
	tenant := ensureVendorTenant(ctx, q, seedid.VendorOrgName, seedid.VendorOrgSlug, clientID)
	if tenant == nil {
		return 0
	}
	seedVendorPeople(ctx, q, tenant.ID, []seedVendor{
		{seedid.VendorAdminEmail, seedid.VendorAdminName, auth.RoleAdmin, nil, 0, false},
		{seedid.VendorPMEmail, seedid.VendorPMName, auth.RoleProjectManager, [][2]string{{"de", "en"}}, 0, false},
		{seedid.VendorLinguistEmail, seedid.VendorLinguistName, auth.RoleLinguist, [][2]string{{"en", "de"}, {"en", "ja"}}, 0, false},
		{seedid.VendorIdleAdminEmail, seedid.VendorIdleAdminName, auth.RoleAdmin, nil, 120, true},
		{seedid.VendorIdleLinguistEmail, seedid.VendorIdleLinguistName, auth.RoleLinguist, [][2]string{{"en", "fr"}}, 100, true},
		{seedid.VendorDueLinguistEmail, seedid.VendorDueLinguistName, auth.RoleLinguist, [][2]string{{"en", "es"}}, 85, false},
	})
	log.Printf("✓ Vendor org: %s (ID: %d), vendor of %s", tenant.Name, tenant.ID, seedid.OrgName)
	return tenant.ID
}

// seedIdle dates a membership unused for unusedDays; a disabled one was warned
// at 83 days and disabled at 90, as the inactivity sweep does.
func seedIdle(tenantID, userID int64, unusedDays int, disabled bool) db.SeedMembershipIdleParams {
	daysAgo := func(d int) pgtype.Timestamptz {
		return pgtype.Timestamptz{Time: time.Now().AddDate(0, 0, -d), Valid: true}
	}
	p := db.SeedMembershipIdleParams{TenantID: tenantID, UserID: userID, LastActiveAt: daysAgo(unusedDays)}
	if disabled {
		p.WarnedAt = daysAgo(unusedDays - 83)
		p.DisabledAt = daysAgo(unusedDays - 90)
	}
	return p
}
