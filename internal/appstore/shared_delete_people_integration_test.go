package appstore_test

import (
	"context"
	"errors"
	"strconv"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// A trial closed on its delete date takes the accounts of its people who
// belong to no other organization, as every organization delete does; a
// person in another organization and a platform admin keep theirs.
func TestIntegrationAppStore_SharedPassDeleteErasesPeople(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	store := newFakeStore(t)
	org := testutil.SeedTenant(t, q, "Unpaid Co")
	other := testutil.SeedTenant(t, q, "Paying Co")
	admin := testutil.SeedUserWithRole(t, q, org.ID, "admin@unpaid.example", "pw", "admin")
	elsewhere := testutil.SeedIdentity(t, q, "both@unpaid.example")
	testutil.SeedMembership(t, q, elsewhere.ID, org.ID, "linguist")
	testutil.SeedMembership(t, q, elsewhere.ID, other.ID, "linguist")
	ops := testutil.SeedIdentity(t, q, "ops@example.com")
	testutil.SeedMembership(t, q, ops.ID, org.ID, "linguist")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted},
		[]string{"ops@example.com"})
	svc.SetMailer(&fakeMailer{})

	ended, deleteAt := time.Now().Add(-30*24*time.Hour), time.Now().Add(-time.Hour)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(org.ID, 10),
		Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}, DeleteAt: &deleteAt}}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	for range 2 { // the delete warning, then the close
		if err := svc.SharedPass(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	if st := tenantStatusByID(t, q, org.ID); st != tenantdelete.StatusDeleting {
		t.Fatalf("org status = %q, want deleting", st)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenant_delete_people WHERE tenant_id = $1`, org.ID); n != 1 {
		t.Fatalf("%d people listed, want 1 (the admin)", n)
	}

	if err := tenantdelete.New(pool, nil, []string{"ops@example.com"}).Delete(ctx, org.ID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if _, err := q.GetUser(ctx, admin.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("the admin, in no other org, was not erased (err=%v)", err)
	}
	for name, u := range map[string]db.User{"member of another org": elsewhere, "platform admin": ops} {
		if got, err := q.GetUser(ctx, u.ID); err != nil || got.Email != u.Email || !got.IsActive {
			t.Errorf("%s: expected the account kept, got %+v (%v)", name, got, err)
		}
	}
}
