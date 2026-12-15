package dashboarddefaults_test

import (
	"context"
	"slices"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/dashboarddefaults"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// liveDashboards lists an org's live dashboard names, sorted.
func liveDashboards(t *testing.T, pool *pgxpool.Pool, tenantID int64) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(),
		`SELECT name FROM dashboards WHERE tenant_id = $1 AND deleted_at IS NULL ORDER BY name`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var names []string
	for rows.Next() {
		var n string
		if err := rows.Scan(&n); err != nil {
			t.Fatal(err)
		}
		names = append(names, n)
	}
	return names
}

var vendorSet = []string{"Productivity"}

// A vendor org that never had a dashboard gets the vendor set, once. One whose
// admin deleted its dashboards, and a client org, are left alone.
func TestIntegrationBackfillVendorOrgs(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	client := testutil.SeedTenant(t, q, "Client")
	old := testutil.SeedVendorTenant(t, q, client.ID, "Old Vendor")
	cleared := testutil.SeedVendorTenant(t, q, client.ID, "Cleared Vendor")
	d, err := q.CreateDashboard(ctx, db.CreateDashboardParams{TenantID: cleared.ID, Name: "Productivity"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `UPDATE dashboards SET deleted_at = now() WHERE id = $1`, d.ID); err != nil {
		t.Fatal(err)
	}

	n, err := dashboarddefaults.BackfillVendorOrgs(ctx, pool, q)
	if err != nil || n != 1 {
		t.Fatalf("backfill = %d, %v; want 1 org", n, err)
	}
	if got := liveDashboards(t, pool, old.ID); !slices.Equal(got, vendorSet) {
		t.Errorf("old vendor's dashboards = %v, want %v", got, vendorSet)
	}
	if got := liveDashboards(t, pool, cleared.ID); len(got) != 0 {
		t.Errorf("a vendor whose dashboards were deleted got %v back", got)
	}
	if got := liveDashboards(t, pool, client.ID); len(got) != 0 {
		t.Errorf("the client org got %v", got)
	}

	n, err = dashboarddefaults.BackfillVendorOrgs(ctx, pool, q)
	if err != nil || n != 0 {
		t.Fatalf("second backfill = %d, %v; want nothing", n, err)
	}
	if got := liveDashboards(t, pool, old.ID); !slices.Equal(got, vendorSet) {
		t.Errorf("after a second run: %v, want %v", got, vendorSet)
	}
}

// Servers that start together fill an org once.
func TestIntegrationBackfillVendorOrgsConcurrently(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	ctx := context.Background()
	client := testutil.SeedTenant(t, q, "Client")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Vendor")

	const servers = 4
	var wg sync.WaitGroup
	filled := make([]int, servers)
	errs := make([]error, servers)
	for i := range servers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			filled[i], errs[i] = dashboarddefaults.BackfillVendorOrgs(ctx, pool, db.New(pool))
		}()
	}
	wg.Wait()
	total := 0
	for i := range servers {
		if errs[i] != nil {
			t.Errorf("server %d: %v", i, errs[i])
		}
		total += filled[i]
	}
	if total != 1 {
		t.Errorf("orgs filled across servers = %d, want 1", total)
	}
	if got := liveDashboards(t, pool, vendor.ID); !slices.Equal(got, vendorSet) {
		t.Errorf("vendor dashboards = %v, want %v", got, vendorSet)
	}
}
