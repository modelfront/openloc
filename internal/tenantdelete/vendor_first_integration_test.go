package tenantdelete_test

import (
	"context"
	"testing"

	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// A client's delete that stopped after it marked its vendor org 'deleting'
// leaves both for the sweep, which may delete the vendor org first. A vendor
// linguist whose work is in the client's project is still fully erased once
// the client is gone, not left as a "Deleted user" stub, also when an older
// version marked the client without listing anyone; deleting the client alone
// does the same.
func TestIntegrationDeleteTenant_VendorDeletedBeforeItsClientErasesItsPeople(t *testing.T) {
	for _, c := range []struct {
		name               string
		olderMark, vendor1 bool
	}{
		{"client only", false, false},
		{"vendor first, then client", false, true},
		{"older mark, vendor first, then client", true, true},
	} {
		vendorFirst := c.vendor1
		t.Run(c.name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()
			clientID, _ := seedOrg(t, pool, q, "client", 1, 0, 0)
			vendorID := seedVendorOrg(t, pool, q, clientID, "vendor", 0)
			linguist := testutil.SeedIdentity(t, q, "linguist@vendor.example")
			testutil.SeedMembership(t, q, linguist.ID, vendorID, "linguist")
			// Their work in the client's project refuses the delete of their
			// row while it is there.
			tag, err := pool.Exec(ctx, `
				UPDATE translations tr SET edited_by = $1 FROM segments s, files f, projects p
				WHERE s.id = tr.segment_id AND f.id = s.file_id AND p.id = f.project_id AND p.tenant_id = $2`, linguist.ID, clientID)
			if err != nil || tag.RowsAffected() == 0 {
				t.Fatalf("seed the linguist's translations: %v (%d rows)", err, tag.RowsAffected())
			}
			if c.olderMark {
				if _, err := q.MarkTenantDeleting(ctx, clientID); err != nil {
					t.Fatal(err)
				}
			} else {
				markWithPeople(t, pool, clientID)
				if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenant_delete_people WHERE tenant_id = $1 AND user_id = $2`, clientID, linguist.ID); n != 1 {
					t.Fatalf("the linguist is not listed with the client (%d rows)", n)
				}
			}

			d := tenantdelete.New(pool, nil, nil)
			if vendorFirst {
				// What the stopped client delete leaves: the vendor org marked,
				// nothing of it deleted, no lock held.
				if _, err := q.MarkTenantDeleting(ctx, vendorID); err != nil {
					t.Fatal(err)
				}
				if err := d.Delete(ctx, vendorID); err != nil {
					t.Fatalf("Delete vendor: %v", err)
				}
			}
			if err := d.Delete(ctx, clientID); err != nil {
				t.Fatalf("Delete client: %v", err)
			}
			if n := testutil.CountRows(t, pool, `SELECT count(*) FROM users WHERE id = $1`, linguist.ID); n != 0 {
				t.Errorf("the linguist's users row is still there (%d rows): kept or a stub", n)
			}
			if n := listedPeople(t, pool); n != 0 {
				t.Errorf("%d people still listed, want 0", n)
			}
		})
	}
}
