package auth_test

import (
	"context"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// A role change made while the test organization is being made waits for it,
// then reaches the test organization: the copy of the people and the mirror
// never miss each other.
func TestIntegrationTestOrg_MirrorWaitsForTheTestOrgBeingMade(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	home := testutil.SeedTenant(t, q, "Home Org")
	pm := testutil.SeedUserWithRole(t, q, home.ID, "pm@home.test", "pass", "project_manager")

	// The steps of EnsureTestOrg, held open.
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) // no-op after the commit
	tq := db.New(tx)
	if _, err := tq.LockTestOrgParent(ctx, home.ID); err != nil {
		t.Fatal(err)
	}
	test, err := tq.CreateTestTenant(ctx, db.CreateTestTenantParams{Name: home.Name, Slug: "home-org-test", TestOf: &home.ID})
	if err != nil {
		t.Fatal(err)
	}
	if err := tq.CopyTestMemberships(ctx, db.CopyTestMembershipsParams{TestTenantID: test.ID, TenantID: home.ID}); err != nil {
		t.Fatal(err)
	}

	done := make(chan error, 1)
	go func() {
		_, err := pool.Exec(ctx, `UPDATE memberships SET role = 'linguist' WHERE user_id = $1 AND tenant_id = $2`, pm.ID, home.ID)
		done <- err
	}()

	// The change waits on a lock while the test organization is not committed.
	deadline := time.After(10 * time.Second)
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for waiting := false; !waiting; {
		select {
		case err := <-done:
			t.Fatalf("the role change did not wait for the test organization being made (err %v)", err)
		case <-deadline:
			t.Fatal("the role change never waited on a lock")
		case <-tick.C:
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
				WHERE datname = current_database() AND wait_event_type = 'Lock' AND query LIKE 'UPDATE memberships SET role%'`).Scan(&n); err != nil {
				t.Fatal(err)
			}
			waiting = n == 1
		}
	}

	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("the role change did not go on after the commit")
	}
	if m, err := q.GetMembership(ctx, db.GetMembershipParams{UserID: pm.ID, TenantID: test.ID}); err != nil || m.Role != "linguist" {
		t.Errorf("the test organization's copy = %+v, %v; want the new role", m, err)
	}
}
