package vendoridle_test

import (
	"context"
	"testing"

	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/vendoridle"
)

// A hold is planned absence, not disuse: a member on hold, and every member
// of a vendor org on hold, is neither warned nor disabled, and a warning sent
// before the hold is withdrawn. A member of the same vendor who is not on
// hold is disabled as usual.
func TestIntegrationSweep_SkipsHolds(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	client := testutil.SeedTenant(t, q, "Client Corp")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Acme Vendors")
	away := testutil.SeedUserWithRole(t, q, vendor.ID, "away@acme.test", "pw", "linguist")
	awayDue := testutil.SeedUserWithRole(t, q, vendor.ID, "away-due@acme.test", "pw", "linguist")
	idle := testutil.SeedUserWithRole(t, q, vendor.ID, "idle@acme.test", "pw", "linguist")
	held := testutil.SeedVendorTenant(t, q, client.ID, "Held Vendors")
	heldMember := testutil.SeedUserWithRole(t, q, held.ID, "member@held.test", "pw", "linguist")

	age(t, pool, vendor.ID, away.ID, 95, 8)
	age(t, pool, vendor.ID, awayDue.ID, 85, -1)
	age(t, pool, vendor.ID, idle.ID, 95, 8)
	age(t, pool, held.ID, heldMember.ID, 95, 8)
	for _, stmt := range []struct {
		sql string
		id  int64
	}{
		{`UPDATE memberships SET work_status = 'on_hold' WHERE user_id = $1`, away.ID},
		{`UPDATE memberships SET work_status = 'on_hold' WHERE user_id = $1`, awayDue.ID},
		{`UPDATE tenants SET vendor_work_status = 'on_hold' WHERE id = $1`, held.ID},
	} {
		if _, err := pool.Exec(ctx, stmt.sql, stmt.id); err != nil {
			t.Fatal(err)
		}
	}

	outbox := notification.NewOutbox(10)
	sweeper := vendoridle.New(pool, q, &notification.RecordingSender{Next: &notification.ConsoleSender{}, Outbox: outbox}, "https://app.example.com")
	if err := sweeper.Sweep(ctx); err != nil {
		t.Fatalf("Sweep: %v", err)
	}
	for name, who := range map[string]struct{ tenant, user int64 }{
		"the member on hold":                {vendor.ID, away.ID},
		"the member on hold, due a warning": {vendor.ID, awayDue.ID},
		"the member of a vendor on hold":    {held.ID, heldMember.ID},
	} {
		if got := stateOf(t, pool, who.tenant, who.user); got != (state{}) {
			t.Errorf("%s: %+v, want no warning and not disabled", name, got)
		}
	}
	if got := stateOf(t, pool, vendor.ID, idle.ID); !got.disabled {
		t.Errorf("the idle member not on hold: %+v, want disabled", got)
	}
}
