package auth_test

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// peopleEnv is a disabled org with people in every situation its delete
// meets.
type peopleEnv struct {
	platformDeleteEnv
	other, vendor              db.Tenant
	alsoElsewhere, vendorOnly  db.User
	leaver, demoToo, opsVendor db.User
}

func newPeopleEnv(t *testing.T) peopleEnv {
	t.Helper()
	e := peopleEnv{platformDeleteEnv: newPlatformDeleteEnv(t)}
	ctx := context.Background()
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := e.pool.Exec(ctx, sql, args...); err != nil {
			t.Fatalf("seed: %v", err)
		}
	}
	e.setStatus(t, e.org.ID, "suspended")
	e.other = testutil.SeedTenant(t, e.q, "Other Org")
	e.vendor = testutil.SeedVendorTenant(t, e.q, e.org.ID, "Acme Vendor")
	demo := testutil.SeedTenant(t, e.q, "Playground")
	exec(`UPDATE tenants SET kind = 'demo' WHERE id = $1`, demo.ID)

	// Also a member of an org that stays.
	e.alsoElsewhere = testutil.SeedIdentity(t, e.q, "both@example.com")
	testutil.SeedMembership(t, e.q, e.alsoElsewhere.ID, e.org.ID, "linguist")
	testutil.SeedMembership(t, e.q, e.alsoElsewhere.ID, e.other.ID, "linguist")
	// Only in the vendor org, which goes with the org.
	e.vendorOnly = testutil.SeedIdentity(t, e.q, "vendor@example.com")
	testutil.SeedMembership(t, e.q, e.vendorOnly.ID, e.vendor.ID, "admin")
	// Left the other org earlier; an invite they sent there stays.
	e.leaver = testutil.SeedIdentity(t, e.q, "leaver@example.com")
	testutil.SeedMembership(t, e.q, e.leaver.ID, e.org.ID, "linguist")
	exec(`INSERT INTO invites (tenant_id, email, role, invited_by, token, expires_at)
	      VALUES ($1, 'test@test.com', 'linguist', $2, 'leaver-invite', now() + interval '1 day')`, e.other.ID, e.leaver.ID)
	exec(`INSERT INTO user_recovery_codes (user_id, code_hash) VALUES ($1, 'x')`, e.leaver.ID)
	exec(`INSERT INTO user_appearance (user_id) VALUES ($1)`, e.leaver.ID)
	// A member of the demo org too, which does not count.
	e.demoToo = testutil.SeedIdentity(t, e.q, "demo@example.com")
	testutil.SeedMembership(t, e.q, e.demoToo.ID, e.org.ID, "linguist")
	testutil.SeedMembership(t, e.q, e.demoToo.ID, demo.ID, "linguist")
	// The platform admin, in the vendor org only: their account always stays.
	e.opsVendor = e.operator
	testutil.SeedMembership(t, e.q, e.operator.ID, e.vendor.ID, "linguist")
	return e
}

func (e peopleEnv) userGone(t *testing.T, u db.User) bool {
	t.Helper()
	_, err := e.q.GetUser(context.Background(), u.ID)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("get user %d: %v", u.ID, err)
	}
	return errors.Is(err, pgx.ErrNoRows)
}

func (e peopleEnv) count(t *testing.T, sql string, args ...any) int {
	t.Helper()
	var n int
	if err := e.pool.QueryRow(context.Background(), sql, args...).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	return n
}

func TestPlatformDeleteOrg_ErasesPeople(t *testing.T) {
	e := newPeopleEnv(t)
	code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil)
	if code != http.StatusAccepted {
		t.Fatalf("delete: expected 202, got %d (%v)", code, body)
	}
	// owner, vendorOnly, leaver, demoToo.
	if data, _ := body["data"].(map[string]any); data["people"] != float64(4) {
		t.Errorf("expected 4 people to go, got %v", body)
	}

	for name, u := range map[string]db.User{"owner": e.owner, "vendor-only": e.vendorOnly, "demo member": e.demoToo} {
		if !e.userGone(t, u) {
			t.Errorf("%s: expected the account deleted", name)
		}
	}
	for name, u := range map[string]db.User{"member elsewhere": e.alsoElsewhere, "platform admin": e.opsVendor} {
		got, err := e.q.GetUser(context.Background(), u.ID)
		if err != nil || got.Email != u.Email || !got.IsActive {
			t.Errorf("%s: expected the account kept as it was, got %+v (%v)", name, got, err)
		}
	}
	if _, err := e.q.GetMembership(context.Background(), db.GetMembershipParams{UserID: e.alsoElsewhere.ID, TenantID: e.other.ID}); err != nil {
		t.Errorf("member elsewhere: expected the other membership kept, got %v", err)
	}

	// The leaver's old invite still points at them: a stub with nothing personal.
	stub, err := e.q.GetUser(context.Background(), e.leaver.ID)
	if err != nil {
		t.Fatalf("leaver: expected a stub row, got %v", err)
	}
	if stub.Email != "deleted-"+itoa(e.leaver.ID)+"@deleted.invalid" || stub.Name != "Deleted user" || stub.IsActive || (stub.PasswordHash != nil && *stub.PasswordHash != "") {
		t.Errorf("leaver: expected an empty inactive stub, got email=%q name=%q active=%v", stub.Email, stub.Name, stub.IsActive)
	}
	for _, table := range []string{"user_recovery_codes", "user_appearance"} {
		if n := e.count(t, `SELECT count(*) FROM `+table+` WHERE user_id = $1`, e.leaver.ID); n != 0 {
			t.Errorf("leaver: %d rows left in %s", n, table)
		}
	}
	if n := e.count(t, `SELECT count(*) FROM invites WHERE invited_by = $1`, e.leaver.ID); n != 1 {
		t.Errorf("leaver: expected the old invite kept, got %d", n)
	}
	if n := e.count(t, `SELECT count(*) FROM tenant_delete_people`); n != 0 {
		t.Errorf("expected the list of people cleared, %d rows left", n)
	}
}

// A refused delete lists nobody.
func TestPlatformDeleteOrg_NotDisabledListsNobody(t *testing.T) {
	e := newPeopleEnv(t)
	e.setStatus(t, e.org.ID, "approved")
	if code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil); code != http.StatusConflict || errCode(body) != "org_not_disabled" {
		t.Fatalf("expected 409 org_not_disabled, got %d (%v)", code, body)
	}
	if n := e.count(t, `SELECT count(*) FROM tenant_delete_people`); n != 0 {
		t.Errorf("expected nobody listed, got %d", n)
	}
}
