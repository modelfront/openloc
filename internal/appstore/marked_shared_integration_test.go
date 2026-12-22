package appstore_test

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/extension"
	"openloc/internal/storeterms"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// A server connected with Connect is a server we host while the Store gives
// it the hosted plan and the deployment names platform admins, from the sync
// that brings the plan to the one that takes it away. The organizations from
// before keep the Store and its integrations, and none gets a trial.
func TestIntegrationAppStore_MarkedSharedByTheStore(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	ops := testutil.SeedUserWithRole(t, q, tenant.ID, "ops@openloc.example", "pw", "admin")
	cfg := appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, PlatformAdmins: true}
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, cfg, []string{"ops@openloc.example"})
	mail := &fakeMailer{}
	svc.SetMailer(mail)
	connectThroughStore(t, router, store, ops.ID, tenant.ID)
	ctx := testutil.Ctx()
	sync := func() {
		t.Helper()
		if rec := request(t, router, "POST", "/api/platform/app-store/sync", ops.ID, tenant.ID, "owner"); rec.Code != http.StatusOK {
			t.Fatalf("sync: %d %s", rec.Code, rec.Body)
		}
	}
	asksPapers := func() bool {
		t.Helper()
		papers, err := svc.SignupPapers(ctx)
		if err != nil {
			t.Fatal(err)
		}
		return len(papers) > 0
	}
	pass := func() []sentEmail {
		t.Helper()
		if err := svc.SharedPass(ctx, time.Now()); err != nil {
			t.Fatal(err)
		}
		return mail.take()
	}

	store.plan = storeapi.PlanHosted
	sync()
	if st := statusOf(t, router, ops.ID, tenant.ID); !st.Managed || st.Plan != storeapi.PlanHosted {
		t.Fatalf("marked server: managed %v, plan %q", st.Managed, st.Plan)
	}
	if !asksPapers() {
		t.Fatal("a marked server does not ask for the papers")
	}
	if rec := request(t, router, "DELETE", "/api/platform/app-store", ops.ID, tenant.ID, "owner"); rec.Code != http.StatusBadRequest {
		t.Fatalf("disconnect of a marked server: %d", rec.Code)
	}
	if rec := request(t, router, "POST", "/api/platform/app-store/connect", ops.ID, tenant.ID, "owner"); rec.Code != http.StatusBadRequest {
		t.Fatalf("connect on a marked server: %d", rec.Code)
	}
	exchanges := len(store.exchanged)
	if err := svc.Finish(ctx, appstore.Admin{UserID: ops.ID, Email: "ops@openloc.example", Company: "Other"}, "good-code", "verifier"); err == nil ||
		!strings.Contains(err.Error(), "cannot be changed here") || len(store.exchanged) != exchanges {
		t.Fatalf("connect callback on a marked server: %v, %d exchanges", err, len(store.exchanged)-exchanges)
	}
	if st := statusOf(t, router, ops.ID, tenant.ID); st.Company == "Other" {
		t.Fatalf("the callback changed the marked server's connection: %+v", st)
	}

	// A new organization asks for its trial with the saved credentials; the
	// Store's answer lists only it, and the daily pass emails it.
	if body := signUp(t, router, q, "owner@newco.example"); body["status"] != "approved" {
		t.Fatalf("sign-up on a marked server: %v", body)
	}
	if len(store.signups) != 1 || store.signups[0].InstanceID != "iid-1" || store.signups[0].Secret != "s3cret-value" {
		t.Fatalf("sign-ups = %+v", store.signups)
	}
	newco := tenantByDomain(t, q, "newco.example")
	trialEnd := time.Now().Add(36 * time.Hour)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(newco.ID, 10), Access: storeapi.Access{State: storeapi.StateTrial, AccessEndsAt: &trialEnd}}}
	sync()
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, tenant.ID); n != 0 {
		t.Fatal("an organization from before the mark got an answer of its own")
	}
	if err := svc.StoreGate(ctx, tenant.ID); err != nil {
		t.Fatalf("an organization from before the mark lost the Store's integrations: %v", err)
	}
	if sent := pass(); len(sent) != 1 || sent[0].to != "owner@newco.example" {
		t.Fatalf("trial emails on a marked server: %+v", sent)
	}

	// An organization the answer leaves out has no access; the ones from
	// before keep theirs.
	store.orgs = nil
	sync()
	var stopped *extension.StoreAccessError
	if err := svc.StoreGate(ctx, newco.ID); !errors.As(err, &stopped) {
		t.Fatalf("StoreGate of an organization the Store left out = %v, want a *StoreAccessError", err)
	}
	if err := svc.StoreGate(ctx, tenant.ID); err != nil {
		t.Fatalf("an organization from before the mark lost the Store's integrations: %v", err)
	}

	// The Store does not share the server after all: no trial, the usual approval.
	store.signupRefuse = storeapi.ErrNotShared
	signups := len(store.signups)
	if body := signUp(t, router, q, "owner@notshared.example"); body["status"] != "pending" || body["trial_refused"] != "" || len(store.signups) != signups+1 {
		t.Fatalf("sign-up refused as not shared: %v, %d sign-ups asked", body, len(store.signups)-signups)
	}

	// The mark taken away: the server stays one we host, and no longer
	// asks for the Store Terms or a trial. The daily pass still ends the
	// saved trials.
	store.notShared = true
	sync()
	if st := statusOf(t, router, ops.ID, tenant.ID); !st.Managed {
		t.Fatal("a hosted server no longer shared lost its hosted state")
	}
	if asksPapers() {
		t.Fatal("an unmarked server still asks for the papers")
	}
	signups = len(store.signups)
	if body := signUp(t, router, q, "owner@later.example"); body["status"] != "pending" || len(store.signups) != signups {
		t.Fatalf("sign-up on an unmarked server: %v, %d sign-ups asked", body, len(store.signups)-signups)
	}
	if sent := pass(); len(sent) != 1 || sent[0].to != "owner@newco.example" {
		t.Fatalf("trial-end email after the mark went: %+v", sent)
	}
	// The answer still updates the organizations that signed up while it
	// was shared.
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(newco.ID, 10), Access: storeapi.Access{State: storeapi.StateActive}}}
	sync()
	if row, err := q.GetSharedOrgAccess(ctx, newco.ID); err != nil || row.State != storeapi.StateActive {
		t.Fatalf("an organization saved while shared after the mark went: %+v, %v", row, err)
	}

	// Another plan ends the hosting: Connect and Disconnect come back, and
	// the answer updates only the organizations saved while shared.
	store.plan = storeapi.PlanOwnContent
	store.orgs = []storeapi.OrganizationAccess{
		{ID: strconv.FormatInt(newco.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired}},
		{ID: strconv.FormatInt(tenant.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired}},
	}
	sync()
	if st := statusOf(t, router, ops.ID, tenant.ID); st.Managed {
		t.Fatal("a server on another plan is still managed")
	}
	if row, err := q.GetSharedOrgAccess(ctx, newco.ID); err != nil || row.State != storeapi.StateExpired {
		t.Fatalf("an organization saved while shared, on another plan: %+v, %v", row, err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, tenant.ID); n != 0 {
		t.Fatal("a server no longer hosted saved an answer for an organization it never shared")
	}
	if rec := request(t, router, "POST", "/api/platform/app-store/connect", ops.ID, tenant.ID, "owner"); rec.Code != http.StatusOK {
		t.Fatalf("connect on a server no longer hosted: %d", rec.Code)
	}
	if rec := request(t, router, "DELETE", "/api/platform/app-store", ops.ID, tenant.ID, "owner"); rec.Code >= 300 {
		t.Fatalf("disconnect of a server no longer hosted: %d", rec.Code)
	}
}

// A server that does not share its organizations, never marked or marked
// with no platform admins, keeps no answer for them: no email, no close, no
// trial that waits.
func TestIntegrationAppStore_AnswerOnAServerNotShared(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	mail := &fakeMailer{}
	svc.SetMailer(mail)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	ctx := testutil.Ctx()
	gone := time.Now().Add(-48 * time.Hour)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(tenant.ID, 10), DeleteAt: &gone,
		Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &gone}}}
	store.trialsWaiting = []string{strconv.FormatInt(tenant.ID, 10)}

	for _, plan := range []string{storeapi.PlanOwnContent, storeapi.PlanHosted} {
		store.plan = plan
		if rec := request(t, router, "POST", "/api/platform/app-store/sync", owner.ID, tenant.ID, "owner"); rec.Code != http.StatusOK {
			t.Fatalf("sync on plan %s: %d %s", plan, rec.Code, rec.Body)
		}
		for range 2 {
			if err := svc.SharedPass(ctx, time.Now()); err != nil {
				t.Fatal(err)
			}
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access`); n != 0 {
			t.Fatalf("plan %s: a server not shared saved %d answers", plan, n)
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_trial_waiting`); n != 0 {
			t.Fatalf("plan %s: a server not shared keeps %d waiting trials", plan, n)
		}
		if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE id = $1 AND status = 'deleting'`, tenant.ID); n != 0 {
			t.Fatalf("plan %s: a server not shared closed an organization", plan)
		}
		if sent := mail.take(); len(sent) != 0 {
			t.Fatalf("plan %s: a server not shared emailed %+v", plan, sent)
		}
	}
	// The ignored mark shows on the page, which says what it needs, after
	// the state.
	store.access = &storeapi.Access{State: storeapi.StateExpired}
	if rec := request(t, router, "POST", "/api/platform/app-store/sync", owner.ID, tenant.ID, "owner"); rec.Code != http.StatusOK {
		t.Fatalf("sync: %d %s", rec.Code, rec.Body)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); st.Managed || !st.Warn || !strings.Contains(st.Line, "A license is needed.") ||
		!strings.Contains(st.Line, "PLATFORM_ADMIN_EMAILS") {
		t.Fatalf("a mark ignored for want of platform admins: %+v", st)
	}
}

// Sync now runs to the end when the admin leaves, sends again a report of
// the last hour unless an organization was added, and says so when the Store cannot take the report.
func TestIntegrationAppStore_SyncNow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)

	left, cancel := context.WithCancel(testutil.Ctx())
	cancel()
	store.plan = storeapi.PlanHosted
	if err := svc.Sync(left); err != nil {
		t.Fatalf("sync after the admin left: %v", err)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); st.Plan != storeapi.PlanHosted {
		t.Fatalf("sync after the admin left saved plan %q", st.Plan)
	}

	last := func() storeapi.Report { return store.reports[len(store.reports)-1].Report }
	orgs, users := len(last().Organizations), last().Organizations[0].Total.Users
	sent := len(store.reports)
	testutil.SeedUserWithRole(t, q, tenant.ID, "pm@acme.example", "pw", "manager")
	if err := svc.Sync(testutil.Ctx()); err != nil || len(store.reports) != sent+1 || last().Organizations[0].Total.Users != users {
		t.Fatalf("a second sync within the hour: %v, %d reports sent, %d users, want one with the last report's %d",
			err, len(store.reports)-sent, last().Organizations[0].Total.Users, users)
	}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil || last().Organizations[0].Total.Users != users+1 {
		t.Fatalf("the daily report: %v, %d users, want %d", err, last().Organizations[0].Total.Users, users+1)
	}
	testutil.SeedTenant(t, q, "Newco")
	if err := svc.Sync(testutil.Ctx()); err != nil || len(last().Organizations) != orgs+1 {
		t.Fatalf("a sync after an organization was added: %v, %d organizations, want %d", err, len(last().Organizations), orgs+1)
	}

	store.heartbeatStatus = http.StatusInternalServerError
	rec := request(t, router, "POST", "/api/platform/app-store/sync", owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusBadGateway || !strings.Contains(rec.Body.String(), "The sync with the Store failed") {
		t.Fatalf("sync with the Store down: %d %s", rec.Code, rec.Body)
	}
}

// A server with deployment credentials offers trials until its first report,
// then as each report says.
func TestIntegrationAppStore_HostedServerNotShared(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})
	ctx := testutil.Ctx()
	if _, err := svc.SignupPapers(ctx); !errors.Is(err, storeterms.ErrPapersNotLoaded) {
		t.Fatalf("before the first report: %v, want the papers not loaded", err)
	}

	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.SignupPapers(ctx); err != nil || len(p) == 0 {
		t.Fatalf("after a first report that says shared: papers %v, %v", p, err)
	}
	if body := signUp(t, router, q, "owner@first.example"); body["status"] != "approved" || len(store.signups) != 1 {
		t.Fatalf("sign-up on a shared server: %v, %d asked", body, len(store.signups))
	}

	store.notShared = true
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.SignupPapers(ctx); err != nil || p != nil {
		t.Fatalf("a hosted server the Store does not share asks for the papers: %v, %v", p, err)
	}
	if body := signUp(t, router, q, "owner@later.example"); body["status"] != "pending" || len(store.signups) != 1 {
		t.Fatalf("sign-up on a hosted server not shared: %v, %d asked", body, len(store.signups))
	}

	store.notShared = false
	if err := svc.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if p, err := svc.SignupPapers(ctx); err != nil || len(p) == 0 {
		t.Fatalf("shared again: papers %v, %v", p, err)
	}
}
