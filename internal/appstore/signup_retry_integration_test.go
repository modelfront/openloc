package appstore_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// An organization without the mark that its trial waits for a click asked for
// the trial at sign-up. With no answer it waits; the retry asks the Store
// again with the creator's tick, starts the trial, approves the
// organization and emails its owner. A refusal keeps it waiting with the
// Store's message, and an organization with an answer is not asked again.
func TestIntegrationAppStore_RetrySignupsAfterTheStoreFailed(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})
	mail := &fakeMailer{}
	svc.SetMailer(mail)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}

	store.signupFails = http.StatusServiceUnavailable
	for _, email := range []string{"owner@downco.example", "owner@usedlater.example"} {
		if body := signUp(t, router, q, email); body["start_failed"] != http.StatusServiceUnavailable {
			t.Fatalf("sign-up %s with the Store down: %v", email, body)
		}
	}
	ageSignups(t, pool, 10*time.Minute, "downco.example", "usedlater.example")
	// The Store is still down: nothing changes, and the retry says so.
	if err := svc.RetrySignups(testutil.Ctx()); err == nil {
		t.Fatal("a retry that reached nobody returned no error")
	}
	if st := tenantByDomain(t, q, "downco.example").Status; st != "pending" {
		t.Fatalf("status with the Store still down = %q", st)
	}
	asked := len(store.signups)

	// The Store is back. One company already had its trial.
	store.signupFails = 0
	store.signupRefusalFor = map[string]string{"usedlater.example": storeapi.ErrTrialUsed}
	if err := svc.RetrySignups(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.signups) != asked+2 {
		t.Fatalf("the retry asked the Store %d times, want 2", len(store.signups)-asked)
	}
	for _, s := range store.signups[asked:] {
		if !s.TermsAccepted || len(s.Papers) != len(testPapers) || s.Company == "" {
			t.Fatalf("a retried sign-up lost the tick or the company: %+v", s)
		}
	}
	down := tenantByDomain(t, q, "downco.example")
	if down.Status != "approved" || testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1 AND state = 'trial'`, down.ID) != 1 {
		t.Fatalf("the retried trial did not start: status %q", down.Status)
	}
	if !mail.sentTo("owner@downco.example", "approved") {
		t.Fatalf("the owner was not told: %+v", mail.sent)
	}
	used := tenantByDomain(t, q, "usedlater.example")
	if used.Status != "pending" || testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1 AND state = 'trial_refused'`, used.ID) != 1 {
		t.Fatalf("the refused retry: status %q, or no refusal saved", used.Status)
	}
	if mail.sentTo("owner@usedlater.example", "approved") {
		t.Fatal("a refused organization was told it is approved")
	}

	// Both have an answer now: the next retry asks nothing.
	asked = len(store.signups)
	if err := svc.RetrySignups(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.signups) != asked {
		t.Fatalf("organizations with an answer were asked again: %+v", store.signups[asked:])
	}
}

// The click started the trial in the Store, but the organization could not be
// approved: the retry approves it without asking the Store again, however old
// the organization is.
func TestIntegrationAppStore_RetrySignupsApprovesAStartedTrial(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	token := createOrg(t, router, q, "owner@halfway.example")["token"].(string)
	tn := tenantByDomain(t, q, "halfway.example")
	failing, _ := apptest.NewTestRouterWithAppStore(t, testutil.FailingPool(t, "ApproveWaitingSharedTenant"),
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	testutil.AssertStatus(t, startSignupTrial(t, failing, token), http.StatusServiceUnavailable)
	testutil.Exec(t, pool, `UPDATE tenants SET created_at = now() - interval '30 days' WHERE id = $1`, tn.ID)
	asked := len(store.signups)
	if asked != 1 || tenantStatusByID(t, q, tn.ID) != "pending" {
		t.Fatalf("after the click: %d trials asked for, status %q", asked, tenantStatusByID(t, q, tn.ID))
	}
	if err := svc.RetrySignups(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st := tenantStatusByID(t, q, tn.ID); st != "approved" {
		t.Fatalf("status = %q, want approved", st)
	}
	if len(store.signups) != asked {
		t.Fatal("a started trial was asked for again")
	}
}

// The retry leaves alone a sign-up that may still wait for its own Store
// call, one older than a week, an organization whose creator never ticked
// the papers, one whose trial waits for its owner's click, a test
// organization and a vendor organization.
func TestIntegrationAppStore_RetrySignupsSkipsTheOthers(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	mail := &fakeMailer{}
	svc.SetMailer(mail)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	store.signupFails = http.StatusServiceUnavailable
	signUp(t, router, q, "owner@fresh.example")
	signUp(t, router, q, "owner@old.example")
	ageSignups(t, pool, 8*24*time.Hour, "old.example")
	ageSignups(t, pool, 0, "fresh.example")
	createOrg(t, router, q, "owner@noclick.example")
	testutil.Exec(t, pool, `UPDATE tenants SET created_at = now() - interval '1 hour' WHERE domain = 'noclick.example'`)
	ticked := tenantByDomain(t, q, "fresh.example")

	unticked := testutil.SeedTenant(t, q, "Unticked")
	testOrg := testutil.SeedTestOrg(t, q, pool, ticked.ID, "Test org")
	vendor := testutil.SeedVendorTenant(t, q, ticked.ID, "Vendor")
	for _, id := range []int64{testOrg.ID, vendor.ID} {
		testutil.Exec(t, pool, `INSERT INTO hosted_papers_acceptances (tenant_id, papers) SELECT $1, papers FROM hosted_papers_acceptances WHERE tenant_id = $2`, id, ticked.ID)
	}
	others := []int64{unticked.ID, testOrg.ID, vendor.ID}
	for _, id := range others {
		testutil.Exec(t, pool, `UPDATE tenants SET status = 'pending', created_at = now() - interval '1 hour' WHERE id = $1`, id)
	}

	store.signupFails = 0
	asked := len(store.signups)
	if err := svc.RetrySignups(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.signups) != asked {
		t.Fatalf("the retry asked the Store for %+v", store.signups[asked:])
	}
	for _, id := range append(others, ticked.ID, tenantByDomain(t, q, "old.example").ID, tenantByDomain(t, q, "noclick.example").ID) {
		if st := tenantStatusByID(t, q, id); st != "pending" {
			t.Errorf("organization %d: status %q, want pending", id, st)
		}
	}
	if len(mail.sent) != 0 {
		t.Fatalf("emails sent: %+v", mail.sent)
	}
}

// A batch takes the newest sign-ups first, so older ones that keep failing
// never hold back a new one.
func TestIntegrationAppStore_RetrySignupsNewestFirst(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	store.signupFails = http.StatusServiceUnavailable
	signUp(t, router, q, "owner@older.example")
	signUp(t, router, q, "owner@newer.example")
	ageSignups(t, pool, time.Hour, "older.example", "newer.example")
	store.signupFails = 0
	if err := svc.RetrySignupsUpTo(testutil.Ctx(), 1); err != nil {
		t.Fatal(err)
	}
	if st := tenantByDomain(t, q, "newer.example").Status; st != "approved" {
		t.Errorf("the newer sign-up: status %q, want approved", st)
	}
	if st := tenantByDomain(t, q, "older.example").Status; st != "pending" {
		t.Errorf("the older sign-up: status %q, want pending until the next batch", st)
	}
}

// ageSignups moves the creation of the organizations of these domains back
// by d, and removes the mark that their trial waits for a click: without it,
// the trial was asked for at sign-up.
func ageSignups(t *testing.T, pool *pgxpool.Pool, d time.Duration, domains ...string) {
	t.Helper()
	testutil.Exec(t, pool, `UPDATE tenants SET created_at = created_at - $2::float8 * interval '1 second' WHERE domain = ANY($1)`, domains, d.Seconds())
	testutil.Exec(t, pool, `UPDATE hosted_papers_acceptances SET trial_waits = false
		WHERE tenant_id IN (SELECT id FROM tenants WHERE domain = ANY($1))`, domains)
}

// sentTo reports whether an email whose subject contains word went to addr.
func (m *fakeMailer) sentTo(addr, word string) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, e := range m.sent {
		if e.to == addr && strings.Contains(e.subject, word) {
			return true
		}
	}
	return false
}
