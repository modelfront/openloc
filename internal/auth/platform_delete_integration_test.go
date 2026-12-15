package auth_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// platformDeleteEnv is a customer org with an owner, and a platform operator
// who belongs to none of it.
type platformDeleteEnv struct {
	r        chi.Router
	pool     *pgxpool.Pool
	q        db.Querier
	org      db.Tenant
	owner    db.User
	operator db.User
	opToken  string
}

func newPlatformDeleteEnv(t *testing.T) platformDeleteEnv {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	org := testutil.SeedTenant(t, q, "Acme Corp")
	owner := testutil.SeedIdentity(t, q, "owner@example.com")
	testutil.SeedMembership(t, q, owner.ID, org.ID, "owner")
	operator := testutil.SeedIdentity(t, q, "ops@example.com")
	return platformDeleteEnv{
		r: newSignupRouter(pool, []string{"ops@example.com"}, &fakeSender{}), pool: pool, q: q,
		org: org, owner: owner, operator: operator, opToken: testutil.IdentityJWT(operator.ID),
	}
}

func orgURL(tenantID int64) string {
	return "/api/platform/orgs/" + strconv.FormatInt(tenantID, 10)
}

func (e platformDeleteEnv) setStatus(t *testing.T, tenantID int64, status string) {
	t.Helper()
	if _, err := e.q.SetTenantStatus(context.Background(), db.SetTenantStatusParams{ID: tenantID, Status: status}); err != nil {
		t.Fatalf("set status %s: %v", status, err)
	}
}

func (e platformDeleteEnv) status(t *testing.T, tenantID int64) string {
	t.Helper()
	tenant, err := e.q.GetTenant(context.Background(), tenantID)
	if err != nil {
		t.Fatalf("get tenant %d: %v", tenantID, err)
	}
	return tenant.Status
}

func (e platformDeleteEnv) listed(t *testing.T, tenantID int64) bool {
	t.Helper()
	code, body := do(t, e.r, "GET", "/api/platform/orgs", e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("list orgs: %d (%v)", code, body)
	}
	rows, _ := body["data"].([]any)
	for _, row := range rows {
		if int64(row.(map[string]any)["tenant_id"].(float64)) == tenantID {
			return true
		}
	}
	return false
}

// A disabled org is deleted with its vendor org and its test org: the answer
// is 202, it leaves the operator's list, and its owner, in no other org, loses
// the membership and the account.
func TestPlatformDeleteOrg_Disabled(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	ctx := context.Background()
	e.setStatus(t, e.org.ID, "suspended")
	vendor := testutil.SeedVendorTenant(t, e.q, e.org.ID, "Acme Vendor")
	testOrg := testutil.SeedTenant(t, e.q, "Acme Corp Test")
	if _, err := e.pool.Exec(ctx, `UPDATE tenants SET test_of = $2 WHERE id = $1`, testOrg.ID, e.org.ID); err != nil {
		t.Fatal(err)
	}

	code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil)
	if code != http.StatusAccepted {
		t.Fatalf("delete: expected 202, got %d (%v)", code, body)
	}
	if data, _ := body["data"].(map[string]any); data["status"] != "deleting" || data["tenant_id"] != float64(e.org.ID) {
		t.Errorf("expected the org's deleting status in the answer, got %v", body)
	}
	if e.listed(t, e.org.ID) {
		t.Error("the deleted org is still in the list")
	}
	for name, id := range map[string]int64{"org": e.org.ID, "vendor org": vendor.ID, "test org": testOrg.ID} {
		if _, err := e.q.GetTenant(ctx, id); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("%s %d: expected it gone, got err=%v", name, id, err)
		}
	}
	if _, err := e.q.GetMembership(ctx, db.GetMembershipParams{UserID: e.owner.ID, TenantID: e.org.ID}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("owner membership: expected it gone, got err=%v", err)
	}
	if _, err := e.q.GetUser(ctx, e.owner.ID); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("owner account: expected it erased, got err=%v", err)
	}
}

// An org already being deleted is not found, and stays as it is.
func TestPlatformDeleteOrg_AlreadyDeleting(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	e.setStatus(t, e.org.ID, "suspended")
	if _, err := e.q.MarkTenantDeleting(context.Background(), e.org.ID); err != nil {
		t.Fatal(err)
	}
	if code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil); code != http.StatusNotFound {
		t.Errorf("expected 404, got %d (%v)", code, body)
	}
	if got := e.status(t, e.org.ID); got != "deleting" {
		t.Errorf("status changed to %q", got)
	}
}

// A second delete of the same org that runs at the same moment as the first
// one (a double click) waits for it and answers 404, as after it.
func TestPlatformDeleteOrg_SecondDeleteAtTheSameMoment(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	ctx := context.Background()
	e.setStatus(t, e.org.ID, "suspended")
	first, err := e.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = first.Rollback(ctx) }()
	if _, err := db.New(first).MarkDisabledTenantDeleting(ctx, e.org.ID); err != nil {
		t.Fatal(err)
	}
	type answer struct {
		code int
		body map[string]any
	}
	done := make(chan answer, 1)
	go func() {
		code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil)
		done <- answer{code, body}
	}()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := e.pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the second delete never waited for the first")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := first.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if a := <-done; a.code != http.StatusNotFound {
		t.Errorf("second delete: expected 404, got %d (%v)", a.code, a.body)
	}
}

func TestPlatformDeleteOrg_Rejected(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	e.setStatus(t, e.org.ID, "rejected")
	if code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil); code != http.StatusAccepted {
		t.Fatalf("delete: expected 202, got %d (%v)", code, body)
	}
	if e.listed(t, e.org.ID) {
		t.Error("the deleted org is still in the list")
	}
}

// An org that is not disabled first stays as it is.
func TestPlatformDeleteOrg_NotDisabled(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	for _, status := range []string{"approved", "pending"} {
		e.setStatus(t, e.org.ID, status)
		if code, body := do(t, e.r, "DELETE", orgURL(e.org.ID), e.opToken, nil); code != http.StatusConflict || errCode(body) != "org_not_disabled" {
			t.Errorf("%s: expected 409 org_not_disabled, got %d (%v)", status, code, body)
		}
		if got := e.status(t, e.org.ID); got != status {
			t.Errorf("%s: status changed to %q", status, got)
		}
	}
}

func TestPlatformDeleteOrg_Refusals(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	ctx := context.Background()
	e.setStatus(t, e.org.ID, "suspended")

	vendor := testutil.SeedVendorTenant(t, e.q, e.org.ID, "Acme Vendor")
	e.setStatus(t, vendor.ID, "suspended")
	testOrg := testutil.SeedTenant(t, e.q, "Acme Corp Test")
	if _, err := e.pool.Exec(ctx, `UPDATE tenants SET test_of = $2, status = 'suspended' WHERE id = $1`, testOrg.ID, e.org.ID); err != nil {
		t.Fatal(err)
	}
	demo := testutil.SeedTenant(t, e.q, "Playground")
	if _, err := e.pool.Exec(ctx, `UPDATE tenants SET kind = 'demo', status = 'suspended' WHERE id = $1`, demo.ID); err != nil {
		t.Fatal(err)
	}
	own := testutil.SeedTenant(t, e.q, "Ops Org")
	testutil.SeedMembership(t, e.q, e.operator.ID, own.ID, "owner")
	e.setStatus(t, own.ID, "suspended")

	for _, c := range []struct {
		name     string
		tenantID int64
		code     string
	}{
		{"vendor org", vendor.ID, "org_not_deletable"},
		{"test org", testOrg.ID, "org_not_deletable"},
		{"demo org", demo.ID, "demo_org"},
		{"own org", own.ID, "own_org"},
	} {
		if code, body := do(t, e.r, "DELETE", orgURL(c.tenantID), e.opToken, nil); code != http.StatusConflict || errCode(body) != c.code {
			t.Errorf("%s: expected 409 %s, got %d (%v)", c.name, c.code, code, body)
		}
		if got := e.status(t, c.tenantID); got != "suspended" {
			t.Errorf("%s: status changed to %q", c.name, got)
		}
	}

	if code, _ := do(t, e.r, "DELETE", orgURL(999999), e.opToken, nil); code != http.StatusNotFound {
		t.Errorf("unknown org: expected 404, got %d", code)
	}
}

// Only a platform operator's own sign-in may delete: not an org owner, and not
// the operator acting inside another org.
func TestPlatformDeleteOrg_AuthZ(t *testing.T) {
	e := newPlatformDeleteEnv(t)
	e.setStatus(t, e.org.ID, "suspended")

	other := testutil.SeedTenant(t, e.q, "Other Org")
	otherOwner := testutil.SeedIdentity(t, e.q, "owner@other.example.com")
	testutil.SeedMembership(t, e.q, otherOwner.ID, other.ID, "owner")
	ownerToken := testutil.TestJWTWithRole(otherOwner.ID, other.ID, "owner")
	if code, _ := do(t, e.r, "DELETE", orgURL(e.org.ID), ownerToken, nil); code != http.StatusForbidden {
		t.Errorf("non-operator owner: expected 403, got %d", code)
	}

	code, body := do(t, e.r, "POST", orgURL(other.ID)+"/login", e.opToken, nil)
	if code != http.StatusOK {
		t.Fatalf("login as org: %d (%v)", code, body)
	}
	impersonation, _ := body["token"].(string)
	if code, _ := do(t, e.r, "DELETE", orgURL(e.org.ID), impersonation, nil); code != http.StatusForbidden {
		t.Errorf("impersonation token: expected 403, got %d", code)
	}
	if got := e.status(t, e.org.ID); got != "suspended" {
		t.Errorf("status changed to %q", got)
	}
}
