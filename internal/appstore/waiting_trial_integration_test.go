package appstore_test

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/auth"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// A trial staff give an organization from before the server was shared
// waits until an owner or admin of it starts it with one click, once the
// organization accepted the Store Terms. Nobody is held for it; a Store that
// cannot be reached keeps the trial waiting, and a Store that refuses ends
// the wait.
func TestIntegrationAppStore_WaitingTrial(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	store.plan = storeapi.PlanHosted
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"}, true, nil)
	ctx := testutil.Ctx()

	// fresh: has not accepted the Store Terms. before: accepted before.
	// refused: the Store refuses the start. paid: staff picked a paid plan.
	fresh := testutil.SeedTenant(t, q, "FreshCo")
	before := testutil.SeedTenant(t, q, "BeforeCo")
	refused := testutil.SeedTenant(t, q, "RefusedCo")
	paid := testutil.SeedTenant(t, q, "PaidCo")
	testOrg, err := auth.EnsureTestOrg(ctx, pool, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	owner := func(id int64, email string) int64 {
		return testutil.SeedUserWithRole(t, q, id, email, "pw", "owner").ID
	}
	freshOwner, beforeOwner, refusedOwner := owner(fresh.ID, "owner@fresh.example"), owner(before.ID, "owner@before.example"), owner(refused.ID, "owner@refused.example")
	beforeLinguist := testutil.SeedUserWithRole(t, q, before.ID, "ling@before.example", "pw", "linguist").ID
	freshLinguist := testutil.SeedUserWithRole(t, q, fresh.ID, "ling@fresh.example", "pw", "linguist").ID
	for _, tn := range []int64{before.ID, refused.ID} {
		testutil.Exec(t, pool, `INSERT INTO store_terms_acceptances (tenant_id, terms_version) VALUES ($1, '2026-12-01')`, tn)
	}

	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	store.trialsWaiting = []string{id(fresh.ID), id(before.ID), id(refused.ID), id(testOrg)}
	store.orgs = []storeapi.OrganizationAccess{{ID: id(paid.ID), Plan: "team", Access: storeapi.Access{State: storeapi.StateActive}}}
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	marked := func(tenantID int64) bool {
		return testutil.CountRows(t, pool, `SELECT count(*) FROM shared_trial_waiting WHERE tenant_id = $1`, tenantID) == 1
	}
	waiting := func(userID, tenantID int64) bool {
		rec := request(t, router, "GET", "/api/store-terms", userID, tenantID, "owner")
		testutil.AssertStatus(t, rec, http.StatusOK)
		var body struct{ Data storeterms.Status }
		testutil.DecodeJSON(t, rec, &body)
		return body.Data.TrialWaiting
	}
	for _, tn := range []int64{fresh.ID, before.ID, refused.ID} {
		if !marked(tn) {
			t.Fatalf("organization %d: no mark", tn)
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, tn); n != 0 {
			t.Fatalf("organization %d got a state while its trial waits", tn)
		}
	}
	if marked(testOrg) {
		t.Fatal("a test organization got a mark")
	}
	if !waiting(beforeOwner, before.ID) {
		t.Fatal("the status does not say the trial waits")
	}
	if row, err := q.GetSharedOrgAccess(ctx, paid.ID); err != nil || row.State != storeapi.StateActive {
		t.Fatalf("a paid plan for an organization from before: %+v, %v", row, err)
	}

	waitingSignups := func() int {
		n := 0
		for _, s := range store.signups {
			if s.Waiting {
				n++
			}
		}
		return n
	}
	start := func(userID, tenantID int64, role string) *httptest.ResponseRecorder {
		return testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/start-trial", nil, userID, tenantID, role)
	}

	// Nobody is held for it: only the Store Terms not accepted hold an
	// organization. A member cannot start it, nor an operator signed in as
	// the owner, and the Store Terms accept starts nothing.
	rec := request(t, router, "GET", "/api/about", freshLinguist, fresh.ID, "linguist")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), storeterms.CodeRequired) {
		t.Fatalf("an organization that has not accepted: %d %s, want held", rec.Code, rec.Body)
	}
	testutil.AssertStatus(t, request(t, router, "GET", "/api/about", beforeLinguist, before.ID, "linguist"), http.StatusOK)
	testutil.AssertStatus(t, request(t, router, "POST", "/api/store-terms/accept", beforeOwner, before.ID, "owner"), http.StatusOK)
	if waitingSignups() != 0 || !waiting(beforeOwner, before.ID) {
		t.Fatalf("the accept started the trial: %d sign-ups", waitingSignups())
	}
	testutil.AssertStatus(t, start(beforeLinguist, before.ID, "linguist"), http.StatusForbidden)
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, beforeOwner, before.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoRequestWithRawToken(t, router, "POST", "/api/store-terms/start-trial", map[string]any{}, imp)
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "store_terms_impersonated") || waitingSignups() != 0 {
		t.Fatalf("impersonated start: %d %s", rec.Code, rec.Body)
	}
	// The Store asks to wait: the trial still waits.
	store.signupFails = http.StatusTooManyRequests
	rec = start(beforeOwner, before.ID, "owner")
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), storeterms.CodeTrialNotStarted) || !marked(before.ID) {
		t.Fatalf("start while the Store asks to wait: %d %s, mark %v", rec.Code, rec.Body, marked(before.ID))
	}
	store.signupFails = 0

	// Accepted before: the owner's click starts it once.
	for range 2 {
		testutil.AssertStatus(t, start(beforeOwner, before.ID, "owner"), http.StatusOK)
	}
	if waitingSignups() != 2 || marked(before.ID) || waiting(beforeOwner, before.ID) {
		t.Fatalf("two starts: %d sign-ups (one refused), mark %v", waitingSignups(), marked(before.ID))
	}
	last := store.signups[len(store.signups)-1]
	if last.Organization != id(before.ID) || !last.TermsAccepted || last.InstanceID != hosted.InstanceID {
		t.Fatalf("waiting sign-up = %+v", last)
	}
	if row, err := q.GetSharedOrgAccess(ctx, before.ID); err != nil || row.State != storeapi.StateTrial {
		t.Fatalf("after the start: %+v, %v", row, err)
	}
	// An answer made just before the start puts the mark back: it does not
	// count as waiting, and a click starts nothing.
	testutil.Exec(t, pool, `INSERT INTO shared_trial_waiting (tenant_id) VALUES ($1)`, before.ID)
	testutil.AssertStatus(t, start(beforeOwner, before.ID, "owner"), http.StatusOK)
	if waiting(beforeOwner, before.ID) || waitingSignups() != 2 {
		t.Fatalf("a mark put back: %d sign-ups", waitingSignups())
	}

	// Not accepted: the accept comes first (WaitingTrialNeedsTheTick), then
	// the click starts it.
	testutil.AssertStatus(t, request(t, router, "POST", "/api/store-terms/accept", freshOwner, fresh.ID, "owner"), http.StatusOK)
	testutil.AssertStatus(t, start(freshOwner, fresh.ID, "owner"), http.StatusOK)
	if row, err := q.GetSharedOrgAccess(ctx, fresh.ID); err != nil || row.State != storeapi.StateTrial || marked(fresh.ID) {
		t.Fatalf("start after the accept: %+v, %v, mark %v", row, err, marked(fresh.ID))
	}

	// The Store refuses the start (the trial is gone or replaced): the wait
	// ends and the organization gets no state from it.
	store.signupRefuse = storeapi.ErrInvalidReport
	testutil.AssertStatus(t, start(refusedOwner, refused.ID, "owner"), http.StatusOK)
	if marked(refused.ID) || testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, refused.ID) != 0 {
		t.Fatalf("start the Store refuses: mark %v", marked(refused.ID))
	}
	store.signupRefuse = ""

	// The server set back to not shared: the marks go.
	testutil.Exec(t, pool, `INSERT INTO shared_trial_waiting (tenant_id) VALUES ($1)`, paid.ID)
	store.notShared = true
	if err := svc.Heartbeat(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_trial_waiting`); n != 0 {
		t.Fatalf("%d marks on a server no longer shared", n)
	}
}

// A waiting trial does not start before the organization accepted: the
// start-trial route sits outside the sign-in gate and takes no tick. Both
// kinds: the Store Terms not accepted on a server that gives no papers, and
// the papers due on a shared server. The trial still waits.
func TestIntegrationAppStore_WaitingTrialNeedsTheTick(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil
	store.plan = storeapi.PlanHosted
	router, svc := apptest.NewTestRouterWithAppStoreAndTerms(t, pool,
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"},
		true, nil)
	ctx := testutil.Ctx()
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner").ID
	store.trialsWaiting = []string{strconv.FormatInt(acme.ID, 10)}

	refused := func(kind string) {
		t.Helper()
		var st struct{ Data storeterms.Status }
		testutil.DecodeJSON(t, request(t, router, "GET", "/api/store-terms", owner, acme.ID, "owner"), &st)
		if !st.Data.TrialWaiting || st.Data.Accepted {
			t.Fatalf("%s: status before the start = %+v", kind, st.Data)
		}
		rec := testutil.DoRequestWithRole(t, router, "POST", "/api/store-terms/start-trial",
			rawJSON(`{"accept_store_terms": true, `+tickPapers+`}`), owner, acme.ID, "owner")
		if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), `"code":"papers_required"`) {
			t.Fatalf("%s: start before the tick = %d %s", kind, rec.Code, rec.Body)
		}
		testutil.DecodeJSON(t, request(t, router, "GET", "/api/store-terms", owner, acme.ID, "owner"), &st)
		if !st.Data.TrialWaiting || st.Data.Accepted || len(store.signups) != 0 {
			t.Fatalf("%s: after a refused start: %+v, %d sign-ups", kind, st.Data, len(store.signups))
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, acme.ID); n != 0 {
			t.Fatalf("%s: a refused start gave the organization a state", kind)
		}
	}

	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	refused("Store Terms not accepted")

	store.papers = testPapers
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	var st struct{ Data storeterms.Status }
	testutil.DecodeJSON(t, request(t, router, "GET", "/api/store-terms", owner, acme.ID, "owner"), &st)
	if len(st.Data.Papers) != len(testPapers) {
		t.Fatalf("papers due = %+v", st.Data.Papers)
	}
	refused("papers due")
}
