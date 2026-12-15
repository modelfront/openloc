package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// TestIntegrationGetVendorOrg: a vendor org's page reads one of the client's
// own vendor orgs, shaped like a Vendors list row; another client's vendor org
// is not found; owners and admins only.
func TestIntegrationGetVendorOrg(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	client := testutil.SeedTenant(t, q, "Client Corp")
	owner := testutil.SeedUser(t, q, client.ID, "owner@client.test", "pass123")
	pm := testutil.SeedUserWithRole(t, q, client.ID, "pm@client.test", "pass123", auth.RoleProjectManager)
	other := testutil.SeedTenant(t, q, "Other Client")

	acme := testutil.SeedVendorTenant(t, q, client.ID, "Acme Vendors")
	vadmin := testutil.SeedUserWithRole(t, q, acme.ID, "admin@acme.test", "pass123", auth.RoleAdmin)
	testutil.SeedLanguagePair(t, q, acme.ID, vadmin.ID, "en", "de")
	bolt := testutil.SeedVendorTenant(t, q, client.ID, "Bolt Lingua")
	foreign := testutil.SeedVendorTenant(t, q, other.ID, "Acme Elsewhere")

	path := func(id int64) string { return fmt.Sprintf("/api/vendor-orgs/%d", id) }

	rec := testutil.DoRequest(t, router, "GET", path(acme.ID), nil, owner.ID, client.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var got struct {
		Data vendorOrgView `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &got)
	if got.Data.ID != acme.ID || got.Data.Name != "Acme Vendors" {
		t.Errorf("vendor = %+v, want Acme Vendors (%d)", got.Data, acme.ID)
	}
	if len(got.Data.Admins) != 1 || got.Data.Admins[0].Email != "admin@acme.test" {
		t.Errorf("admins = %+v, want admin@acme.test", got.Data.Admins)
	}
	if len(got.Data.LanguagePairs) != 1 || got.Data.LanguagePairs[0] != (vendorOrgPair{"en", "de"}) {
		t.Errorf("pairs = %+v, want en→de", got.Data.LanguagePairs)
	}

	// Another client's vendor org: not found, as if it did not exist.
	rec = testutil.DoRequest(t, router, "GET", path(foreign.ID), nil, owner.ID, client.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)
	// The client org itself is no vendor org.
	rec = testutil.DoRequest(t, router, "GET", path(client.ID), nil, owner.ID, client.ID)
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	rec = testutil.DoRequestWithRole(t, router, "GET", path(acme.ID), nil, pm.ID, client.ID, auth.RoleProjectManager)
	testutil.AssertStatus(t, rec, http.StatusForbidden)

	// An archived vendor's page still opens, so the client can read it and
	// set it back.
	archived := "archived"
	if _, err := q.DisableVendorOrg(context.Background(), db.DisableVendorOrgParams{Kind: &archived, VendorTenantID: bolt.ID, ClientTenantID: &client.ID}); err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoRequest(t, router, "GET", path(bolt.ID), nil, owner.ID, client.ID)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var one struct {
		Data struct {
			ID     int64 `json:"id"`
			Status struct {
				Status string `json:"status"`
			} `json:"status"`
		} `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &one)
	if one.Data.ID != bolt.ID || one.Data.Status.Status != "archived" {
		t.Errorf("archived vendor = %+v, want Bolt Lingua (%d) with status archived", one.Data, bolt.ID)
	}
}
