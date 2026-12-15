package invite_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// joinFixture is an org with a pending linguist invite for invitee@test.com.
type joinFixture struct {
	pool     *pgxpool.Pool
	q        db.Querier
	router   http.Handler
	tenantID int64
	token    string
}

func newJoinFixture(t *testing.T) joinFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "JoinCorp")
	owner := testutil.SeedUser(t, q, tenant.ID, "owner@test.com", "pass")
	rec := testutil.DoRequestWithRole(t, router, "POST", "/api/invites", map[string]string{
		"email": "invitee@test.com", "role": "linguist",
	}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	var token string
	if err := pool.QueryRow(context.Background(),
		`SELECT token FROM invites WHERE tenant_id = $1 AND email = 'invitee@test.com'`, tenant.ID).Scan(&token); err != nil {
		t.Fatalf("invite token: %v", err)
	}
	return joinFixture{pool: pool, q: q, router: router, tenantID: tenant.ID, token: token}
}

func (f joinFixture) isMember(t *testing.T, userID int64) bool {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM memberships WHERE user_id = $1 AND tenant_id = $2`, userID, f.tenantID).Scan(&n); err != nil {
		t.Fatalf("membership: %v", err)
	}
	return n > 0
}

// assertEntered checks that body is a session in the fixture's org with the
// invited role, and that the membership holds that role.
func (f joinFixture) assertEntered(t *testing.T, body []byte, userID int64) {
	t.Helper()
	var got struct {
		Token string `json:"token"`
		User  struct {
			Role string `json:"role"`
		} `json:"user"`
		Tenant struct {
			ID int64 `json:"id"`
		} `json:"tenant"`
	}
	if err := json.Unmarshal(body, &got); err != nil {
		t.Fatalf("answer: %v: %s", err, body)
	}
	if got.Token == "" || got.Tenant.ID != f.tenantID || got.User.Role != "linguist" {
		t.Fatalf("session = tenant %d role %q token set %v, want tenant %d linguist", got.Tenant.ID, got.User.Role, got.Token != "", f.tenantID)
	}
	var role string
	if err := f.pool.QueryRow(context.Background(),
		`SELECT role FROM memberships WHERE user_id = $1 AND tenant_id = $2`, userID, f.tenantID).Scan(&role); err != nil {
		t.Fatalf("membership: %v", err)
	}
	if role != "linguist" {
		t.Fatalf("membership role = %q, want linguist", role)
	}
}

func (f joinFixture) join(t *testing.T, userID int64, token string) *http.Response {
	t.Helper()
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/invites/"+token+"/join", nil, testutil.IdentityJWT(userID))
	return rec.Result()
}

// A person signed in with the invited address joins from the link with no
// second sign-in, and gets a session in the org.
func TestIntegrationJoinInvite_SignedInWithInvitedAddress(t *testing.T) {
	f := newJoinFixture(t)
	user := testutil.SeedIdentity(t, f.q, "invitee@test.com")

	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/invites/"+f.token+"/join", nil, testutil.IdentityJWT(user.ID))
	testutil.AssertStatus(t, rec, http.StatusOK)
	f.assertEntered(t, rec.Body.Bytes(), user.ID)
	var accepted bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT accepted_at IS NOT NULL FROM invites WHERE token = $1`, f.token).Scan(&accepted); err != nil {
		t.Fatal(err)
	}
	if !accepted {
		t.Fatal("invite not marked accepted")
	}

	// The link is used up: a second join reads as an invalid link.
	if got := f.join(t, user.ID, f.token).StatusCode; got != http.StatusNotFound {
		t.Fatalf("second join = %d, want 404", got)
	}
}

// A person signed in with another address does not join from a forwarded link.
func TestIntegrationJoinInvite_WrongAddressRefused(t *testing.T) {
	f := newJoinFixture(t)
	other := testutil.SeedIdentity(t, f.q, "someone-else@test.com")

	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/invites/"+f.token+"/join", nil, testutil.IdentityJWT(other.ID))
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), "email_mismatch") {
		t.Fatalf("body = %s, want email_mismatch", rec.Body.String())
	}
	if f.isMember(t, other.ID) {
		t.Fatal("a different address joined the org")
	}
}

func TestIntegrationJoinInvite_UnknownTokenAndNoSession(t *testing.T) {
	f := newJoinFixture(t)
	user := testutil.SeedIdentity(t, f.q, "invitee@test.com")

	if got := f.join(t, user.ID, "not-a-token").StatusCode; got != http.StatusNotFound {
		t.Fatalf("unknown token = %d, want 404", got)
	}
	rec := testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/invites/"+f.token+"/join", nil, "")
	testutil.AssertStatus(t, rec, http.StatusUnauthorized)
	if f.isMember(t, user.ID) {
		t.Fatal("joined without a session")
	}
}

// The link joins its own org even when the address has a newer pending
// invite elsewhere; that one waits for the org picker.
func TestIntegrationJoinInvite_EntersTheLinksOrg(t *testing.T) {
	f := newJoinFixture(t)
	user := testutil.SeedIdentity(t, f.q, "invitee@test.com")
	other := testutil.SeedTenant(t, f.q, "OtherCorp")
	otherOwner := testutil.SeedUser(t, f.q, other.ID, "other-owner@test.com", "pass")
	rec := testutil.DoRequestWithRole(t, f.router, "POST", "/api/invites", map[string]string{
		"email": "invitee@test.com", "role": "project_manager",
	}, otherOwner.ID, other.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)

	rec = testutil.DoRequestWithRawToken(t, f.router, "POST", "/api/auth/invites/"+f.token+"/join", nil, testutil.IdentityJWT(user.ID))
	testutil.AssertStatus(t, rec, http.StatusOK)
	f.assertEntered(t, rec.Body.Bytes(), user.ID)
	var pending bool
	if err := f.pool.QueryRow(context.Background(),
		`SELECT accepted_at IS NULL FROM invites WHERE tenant_id = $1 AND email = 'invitee@test.com'`, other.ID).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if !pending {
		t.Fatal("the other org's invite was accepted by this link")
	}
}

// A join whose accept fails (here: the database refuses the membership) is a
// server error, not a used link: the invite stays pending for a retry.
func TestIntegrationJoinInvite_FailedAcceptIsAServerError(t *testing.T) {
	f := newJoinFixture(t)
	user := testutil.SeedIdentity(t, f.q, "invitee@test.com")
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `
		CREATE FUNCTION test_refuse_membership() RETURNS trigger LANGUAGE plpgsql AS $$
		BEGIN RAISE EXCEPTION 'membership refused by test'; END $$;
		CREATE TRIGGER test_refuse_membership BEFORE INSERT ON memberships
		FOR EACH ROW EXECUTE FUNCTION test_refuse_membership();`); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		if _, err := f.pool.Exec(context.Background(), `
			DROP TRIGGER IF EXISTS test_refuse_membership ON memberships;
			DROP FUNCTION IF EXISTS test_refuse_membership();`); err != nil {
			t.Errorf("drop test trigger: %v", err)
		}
	})

	if got := f.join(t, user.ID, f.token).StatusCode; got != http.StatusInternalServerError {
		t.Fatalf("join with a refused membership = %d, want 500", got)
	}
	var pending bool
	if err := f.pool.QueryRow(ctx, `SELECT accepted_at IS NULL FROM invites WHERE token = $1`, f.token).Scan(&pending); err != nil {
		t.Fatal(err)
	}
	if !pending || f.isMember(t, user.ID) {
		t.Fatalf("pending = %v, member = %v; want the invite still pending and no membership", pending, f.isMember(t, user.ID))
	}
}

// A vendor-org invite accepted elsewhere while this join waits for it reads
// as a used link (404), not as a server error: here another transaction
// holds the invite row, the join blocks on it, and the other side accepts
// first.
func TestIntegrationJoinInvite_AcceptedMeanwhileIsAUsedLink(t *testing.T) {
	f := newJoinFixture(t)
	user := testutil.SeedIdentity(t, f.q, "invitee@test.com")
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx,
		`UPDATE invites SET kind = 'vendor_org', vendor_org_name = 'Vendor Co', role = 'admin' WHERE token = $1`, f.token); err != nil {
		t.Fatal(err)
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := tx.Rollback(ctx); err != nil && !errors.Is(err, pgx.ErrTxClosed) {
			t.Errorf("rollback: %v", err)
		}
	}()
	if _, err := tx.Exec(ctx, `SELECT 1 FROM invites WHERE token = $1 FOR UPDATE`, f.token); err != nil {
		t.Fatal(err)
	}

	status := make(chan int, 1)
	go func() { status <- f.join(t, user.ID, f.token).StatusCode }()

	// Wait until the join is blocked on the invite row this transaction holds.
	testutil.WaitBlockedBy(t, f.pool, tx.Conn().PgConn().PID())
	if _, err := tx.Exec(ctx, `UPDATE invites SET accepted_at = now() WHERE token = $1`, f.token); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if got := <-status; got != http.StatusNotFound {
		t.Fatalf("join of an invite accepted meanwhile = %d, want 404", got)
	}
	var vendors int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM tenants WHERE name = 'Vendor Co'`).Scan(&vendors); err != nil {
		t.Fatal(err)
	}
	if vendors != 0 {
		t.Fatalf("%d vendor orgs created, want 0", vendors)
	}
}
