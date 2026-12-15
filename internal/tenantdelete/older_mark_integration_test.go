package tenantdelete_test

import (
	"context"
	"testing"

	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// An organization marked 'deleting' with the bare mark, as an older version
// does, has nobody listed. Its delete lists the people itself: a member of no
// other organization is erased, a member of another live organization and a
// platform admin keep their accounts, and a second run changes nothing.
func TestIntegrationDeleteTenant_OrgMarkedByAnOlderVersionErasesItsPeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	orgID, ownerID := seedOrg(t, pool, q, "old-mark", 0, 0, 0)
	otherID, _ := seedOrg(t, pool, q, "staying", 0, 0, 0)
	onlyHere := testutil.SeedIdentity(t, q, "only@example.com")
	testutil.SeedMembership(t, q, onlyHere.ID, orgID, "linguist")
	elsewhere := testutil.SeedIdentity(t, q, "both@example.com")
	testutil.SeedMembership(t, q, elsewhere.ID, orgID, "linguist")
	testutil.SeedMembership(t, q, elsewhere.ID, otherID, "linguist")
	ops := testutil.SeedIdentity(t, q, "ops@example.com")
	testutil.SeedMembership(t, q, ops.ID, orgID, "admin")
	if _, err := q.MarkTenantDeleting(ctx, orgID); err != nil {
		t.Fatal(err)
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Fatalf("%d people listed by the bare mark, want 0", n)
	}

	d := tenantdelete.New(pool, nil, []string{" OPS@example.com "})
	if err := d.Delete(ctx, orgID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !userGone(t, q, onlyHere.ID) || !userGone(t, q, ownerID) {
		t.Error("a member of no other organization kept the account")
	}
	for name, id := range map[string]int64{"member of another org": elsewhere.ID, "platform admin": ops.ID} {
		if u, err := q.GetUser(ctx, id); err != nil || !u.IsActive {
			t.Errorf("%s: expected the account kept (%+v, %v)", name, u, err)
		}
	}
	if err := d.Delete(ctx, orgID); err != nil {
		t.Fatalf("second Delete: %v", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM users WHERE id IN ($1, $2)`, elsewhere.ID, ops.ID); n != 2 {
		t.Errorf("the second run took kept accounts (%d of 2 left)", n)
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
}

// A delete of an organization an older version marked that stops half way,
// after one vendor organization is gone, still erases that vendor's people
// on the retry: the first run listed them before deleting anything.
func TestIntegrationDeleteTenant_OlderMarkResumedDeleteErasesEveryone(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	clientID, ownerID := seedOrg(t, pool, q, "client", 0, 0, 0)
	firstVendor := seedVendorOrg(t, pool, q, clientID, "vendor-a", 0)
	secondVendor := seedVendorOrg(t, pool, q, clientID, "vendor-b", 0)
	firstPerson := testutil.SeedIdentity(t, q, "a@vendor.example")
	testutil.SeedMembership(t, q, firstPerson.ID, firstVendor, "linguist")
	secondPerson := testutil.SeedIdentity(t, q, "b@vendor.example")
	testutil.SeedMembership(t, q, secondPerson.ID, secondVendor, "linguist")
	if _, err := q.MarkTenantDeleting(ctx, clientID); err != nil {
		t.Fatal(err)
	}
	// The second vendor org's delete is running elsewhere: the first run
	// deletes the first vendor org, then fails.
	conn := testutil.SessionConn(t, pool)
	var locked bool
	if err := conn.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('tenant-delete:' || $1::bigint, 0))`, secondVendor).Scan(&locked); err != nil || !locked {
		t.Fatalf("take the second vendor org's delete lock: %v %v", locked, err)
	}
	d := tenantdelete.New(pool, nil, nil)
	if err := d.Delete(ctx, clientID); err == nil {
		t.Fatal("the first run succeeded while the second vendor org's delete held the lock")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1`, firstVendor); n != 0 {
		t.Fatal("the first run did not delete the first vendor org")
	}
	if _, err := conn.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended('tenant-delete:' || $1::bigint, 0))`, secondVendor); err != nil {
		t.Fatal(err)
	}

	if err := d.Delete(ctx, clientID); err != nil {
		t.Fatalf("retried Delete: %v", err)
	}
	for name, id := range map[string]int64{"owner": ownerID, "first vendor's person": firstPerson.ID, "second vendor's person": secondPerson.ID} {
		if !userGone(t, q, id) {
			t.Errorf("%s kept the account", name)
		}
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
}
