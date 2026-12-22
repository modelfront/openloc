package auth_test

import (
	"context"
	"errors"
	"net/http"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// First-run setup: on a server with no organization, the first visitor
// creates the organization and its owner, and is signed in.

func setupNeeded(t *testing.T, pool *pgxpool.Pool) bool {
	t.Helper()
	status, body := do(t, newSignupRouter(pool, nil, nil), "GET", "/api/auth/config", "", nil)
	if status != http.StatusOK {
		t.Fatalf("auth config: expected 200, got %d (%v)", status, body)
	}
	needed, ok := body["setup_needed"].(bool)
	if !ok {
		t.Fatalf("auth config has no setup_needed flag: %v", body)
	}
	return needed
}

func countAll(t *testing.T, pool *pgxpool.Pool, query string) int64 {
	t.Helper()
	return testutil.CountRows(t, pool, query)
}

const customerOrgs = "SELECT count(*) FROM tenants WHERE kind <> 'demo'"

func TestSetup_FirstVisitorCreatesOrgAndIsSignedIn(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := newSignupRouter(pool, nil, nil)

	// The shared demo organization every server builds at start does not count.
	if _, err := pool.Exec(ctx, `INSERT INTO tenants (name, slug, kind, status) VALUES ('Demo', 'demo-setup-test', 'demo', 'approved')`); err != nil {
		t.Fatalf("insert demo tenant: %v", err)
	}
	if !setupNeeded(t, pool) {
		t.Fatal("a server with only the demo organization must need setup")
	}

	status, body := do(t, router, "POST", "/api/auth/setup", "", map[string]any{
		"accept_store_terms": true, "org_name": " Acme Translations ", "name": "Ada Owner", "email": "Ada@Acme.example.com", "password": "first-run-pass",
	})
	if status != http.StatusOK {
		t.Fatalf("setup: expected 200, got %d (%v)", status, body)
	}
	if body["needs_org_selection"] != false {
		t.Fatalf("the owner of the only org lands in it, got %v", body)
	}
	user, _ := body["user"].(map[string]any)
	if user["role"] != auth.RoleOwner || user["email"] != "ada@acme.example.com" || user["name"] != "Ada Owner" {
		t.Fatalf("expected the signed-in owner, got %v", user)
	}

	// The returned session works on a signed-in route.
	token, _ := body["token"].(string)
	if s, me := do(t, router, "GET", "/api/auth/me", token, nil); s != http.StatusOK {
		t.Fatalf("me with the setup session: expected 200, got %d (%v)", s, me)
	}

	var orgName, orgStatus, role string
	if err := pool.QueryRow(ctx, `
		SELECT t.name, t.status, m.role FROM tenants t
		JOIN memberships m ON m.tenant_id = t.id
		JOIN users u ON u.id = m.user_id
		WHERE t.kind <> 'demo' AND u.email = 'ada@acme.example.com'`).Scan(&orgName, &orgStatus, &role); err != nil {
		t.Fatalf("load created org: %v", err)
	}
	if orgName != "Acme Translations" || orgStatus != "approved" || role != auth.RoleOwner {
		t.Fatalf("expected approved org %q owned by the visitor, got name=%q status=%q role=%q", "Acme Translations", orgName, orgStatus, role)
	}

	// The password works through the normal sign-in.
	if s, b := do(t, router, "POST", "/api/auth/login", "", map[string]string{
		"email": "ada@acme.example.com", "password": "first-run-pass",
	}); s != http.StatusOK {
		t.Fatalf("login after setup: expected 200, got %d (%v)", s, b)
	}

	// Setup is over: the flag is off and a second visitor is refused.
	if setupNeeded(t, pool) {
		t.Fatal("setup_needed must be false once an organization exists")
	}
	status, body = do(t, router, "POST", "/api/auth/setup", "", map[string]any{
		"accept_store_terms": true, "org_name": "Intruder Org", "name": "Mallory", "email": "mallory@example.com", "password": "intruder-pass",
	})
	if status != http.StatusConflict || errCode(body) != "setup_done" {
		t.Fatalf("second setup: expected 409 setup_done, got %d (%v)", status, body)
	}
	if n := countAll(t, pool, customerOrgs); n != 1 {
		t.Fatalf("expected 1 organization after a refused setup, got %d", n)
	}
	if n := countAll(t, pool, "SELECT count(*) FROM users WHERE email = 'mallory@example.com'"); n != 0 {
		t.Fatalf("a refused setup must not create the user, got %d", n)
	}
}

func TestSetup_RefusedOnceAnOrgExistsFromTheCommandLine(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	if _, _, err := auth.CreateOrgWithOwner(context.Background(), pool, "CLI Org", "cli@example.com", "cli-password"); err != nil {
		t.Fatalf("CreateOrgWithOwner: %v", err)
	}
	if setupNeeded(t, pool) {
		t.Fatal("setup_needed must be false once create-org made an organization")
	}
	status, body := do(t, newSignupRouter(pool, nil, nil), "POST", "/api/auth/setup", "", map[string]any{
		"accept_store_terms": true, "org_name": "Second", "name": "Eve", "email": "eve@example.com", "password": "second-pass",
	})
	if status != http.StatusConflict || errCode(body) != "setup_done" {
		t.Fatalf("expected 409 setup_done, got %d (%v)", status, body)
	}
}

func TestSetup_InvalidInputCreatesNothing(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := newSignupRouter(pool, nil, nil)

	cases := map[string]map[string]any{
		"no org name":    {"accept_store_terms": true, "org_name": "  ", "name": "A", "email": "a@example.com", "password": "long-enough-pass"},
		"bad email":      {"accept_store_terms": true, "org_name": "Org", "name": "A", "email": "not-an-email", "password": "long-enough-pass"},
		"short password": {"accept_store_terms": true, "org_name": "Org", "name": "A", "email": "a@example.com", "password": "short"},
	}
	for name, req := range cases {
		t.Run(name, func(t *testing.T) {
			if status, body := do(t, router, "POST", "/api/auth/setup", "", req); status != http.StatusBadRequest {
				t.Fatalf("expected 400, got %d (%v)", status, body)
			}
		})
	}
	if n := countAll(t, pool, customerOrgs); n != 0 {
		t.Fatalf("refused input must create no organization, got %d", n)
	}
	if !setupNeeded(t, pool) {
		t.Fatal("setup is still needed after refused input")
	}
}

// Two visitors submitting at once: exactly one becomes the owner.
func TestSetUpFirstOrg_ConcurrentVisitorsOnlyOneWins(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	const visitors = 5
	errs := make([]error, visitors)
	var wg sync.WaitGroup
	for i := range visitors {
		wg.Add(1)
		go func() {
			defer wg.Done()
			_, _, errs[i] = auth.SetUpFirstOrg(context.Background(), pool, auth.NewOrg{
				OrgName:          "Race Org",
				Email:            "visitor" + string(rune('a'+i)) + "@example.com",
				Password:         "race-password",
				AcceptStoreTerms: true,
			})
		}()
	}
	wg.Wait()

	won := 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case !errors.Is(err, auth.ErrSetupDone):
			t.Fatalf("a losing visitor must get ErrSetupDone, got %v", err)
		}
	}
	if won != 1 {
		t.Fatalf("expected exactly one visitor to win, got %d", won)
	}
	if n := countAll(t, pool, customerOrgs); n != 1 {
		t.Fatalf("expected 1 organization, got %d", n)
	}
}
