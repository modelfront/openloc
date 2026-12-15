package main

import (
	"context"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
	"openloc/internal/testutil"
)

// The Vendors list's example orgs: Globex Linguistics in Testing with three
// admins, two of them disabled, Initech Translations disabled by its client,
// Umbrella on hold and Hooli archived. A second run changes nothing.
func TestSeedVendorExamples(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)

	healLanguages(ctx, pool)
	clientID, _ := seedCoreData(ctx, q)
	healTenantFields(ctx, pool, clientID)

	seedVendorExamples(ctx, q, clientID)
	seedVendorExamples(ctx, q, clientID)

	var admins, disabled int
	if err := pool.QueryRow(ctx, `
		SELECT count(*), count(m.disabled_at)
		FROM memberships m JOIN tenants t ON t.id = m.tenant_id
		WHERE t.slug = $1 AND t.client_tenant_id = $2 AND m.role = 'admin'`,
		seedid.VendorPartlyIdleOrgSlug, clientID).Scan(&admins, &disabled); err != nil {
		t.Fatal(err)
	}
	if admins != 3 || disabled != 2 {
		t.Errorf("%s: %d admins, %d disabled; want 3 admins, 2 disabled", seedid.VendorPartlyIdleOrgName, admins, disabled)
	}

	var off bool
	if err := pool.QueryRow(ctx, `SELECT vendor_disabled_at IS NOT NULL FROM tenants WHERE slug = $1 AND client_tenant_id = $2`,
		seedid.VendorTurnedOffOrgSlug, clientID).Scan(&off); err != nil {
		t.Fatal(err)
	}
	if !off {
		t.Errorf("%s is not turned off", seedid.VendorTurnedOffOrgName)
	}

	for slug, want := range map[string]string{
		seedid.VendorPartlyIdleOrgSlug: "testing",
		seedid.VendorTurnedOffOrgSlug:  "disabled",
		seedid.VendorOnHoldOrgSlug:     "on_hold",
		seedid.VendorArchivedOrgSlug:   "archived",
	} {
		var got string
		if err := pool.QueryRow(ctx, `SELECT CASE WHEN vendor_disabled_at IS NOT NULL THEN vendor_disabled_kind ELSE vendor_work_status END
			FROM tenants WHERE slug = $1 AND client_tenant_id = $2`, slug, clientID).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: status %q, want %q", slug, got, want)
		}
	}
}
