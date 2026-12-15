package invite_test

import (
	"context"
	"net/http"
	"testing"
	"time"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// TestIntegrationListPendingInvites: ?status=pending returns only the invites
// nobody accepted yet, so the Members tab does not load the whole invite
// history to show them; a status the server does not know is a 400.
func TestIntegrationListPendingInvites(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "Invite Org")
	owner := testutil.SeedUser(t, q, org.ID, "owner@invites.test", "pw")
	pending := seedInvite(t, q, org.ID, owner.ID, "pending@team.test", "linguist")
	accepted := seedInvite(t, q, org.ID, owner.ID, "joined@team.test", "linguist")
	if _, err := pool.Exec(ctx, `UPDATE invites SET accepted_at = $1 WHERE id = $2`, time.Now(), accepted.ID); err != nil {
		t.Fatal(err)
	}

	get := func(query string) []int64 {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/invites"+query, nil, owner.ID, org.ID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct {
			Data []struct{ ID int64 } `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &body)
		ids := []int64{}
		for _, i := range body.Data {
			ids = append(ids, i.ID)
		}
		return ids
	}
	if got := get(""); len(got) != 2 {
		t.Errorf("all invites = %v, want both", got)
	}
	if got := get("?status=pending"); len(got) != 1 || got[0] != pending.ID {
		t.Errorf("pending invites = %v, want only %d", got, pending.ID)
	}
	rec := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/invites?status=bogus", nil, owner.ID, org.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
}

// Another org's invites never show in the list, with or without the pending
// filter. The other org's owner seeing its own invite is the positive control.
func TestIntegrationListInvitesIsTenantScoped(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	orgA := testutil.SeedTenant(t, q, "Invite Org A")
	ownerA := testutil.SeedUser(t, q, orgA.ID, "owner-a@invites.test", "pw")
	orgB := testutil.SeedTenant(t, q, "Invite Org B")
	ownerB := testutil.SeedUser(t, q, orgB.ID, "owner-b@invites.test", "pw")
	inviteB := seedInvite(t, q, orgB.ID, ownerB.ID, "pending-b@team.test", "linguist")

	ids := func(query string, userID, tenantID int64) []int64 {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet, "/api/invites"+query, nil, userID, tenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct {
			Data []struct{ ID int64 } `json:"data"`
		}
		testutil.DecodeJSON(t, rec, &body)
		out := []int64{}
		for _, i := range body.Data {
			out = append(out, i.ID)
		}
		return out
	}
	for _, query := range []string{"", "?status=pending"} {
		if got := ids(query, ownerB.ID, orgB.ID); len(got) != 1 || got[0] != inviteB.ID {
			t.Errorf("org B list %q = %v, want its own invite %d", query, got, inviteB.ID)
		}
		if got := ids(query, ownerA.ID, orgA.ID); len(got) != 0 {
			t.Errorf("org A list %q = %v, want none of org B's invites", query, got)
		}
	}
}
