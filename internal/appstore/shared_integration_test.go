package appstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

var hosted = &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}

type sentEmail struct{ to, subject, body string }

type fakeMailer struct {
	mu   sync.Mutex
	sent []sentEmail
	fail map[string]bool // addresses whose sends fail
}

func (m *fakeMailer) SendEmail(_ context.Context, to, subject string, body emaillayout.Email) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.fail[to] {
		return errors.New("550 <" + to + "> rejected")
	}
	m.sent = append(m.sent, sentEmail{to, subject, body.HTML()})
	return nil
}

func (m *fakeMailer) take() []sentEmail {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := m.sent
	m.sent = nil
	return out
}

// signUp creates an organization and, when its trial waits, starts it as the
// creator does on the next page. It returns the status and the refusal; a
// start that failed leaves "pending" and its code in "start_failed".
func signUp(t *testing.T, router http.Handler, q db.Querier, email string) map[string]any {
	t.Helper()
	body := createOrg(t, router, q, email)
	if body["trial_waiting"] != true {
		return map[string]any{"status": body["status"], "trial_refused": ""}
	}
	rec := startSignupTrial(t, router, body["token"].(string))
	if rec.Code != http.StatusOK {
		return map[string]any{"status": "pending", "trial_refused": "", "start_failed": rec.Code}
	}
	var out struct{ Data map[string]any }
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

func startSignupTrial(t *testing.T, router http.Handler, token string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRawToken(t, router, "POST", "/api/auth/start-trial", nil, token)
}

// createOrg creates an organization with the papers ticked, or on a server
// that lists none the Store Terms; its trial has not started.
func createOrg(t *testing.T, router http.Handler, q db.Querier, email string) map[string]any {
	t.Helper()
	rec := postSignUp(t, router, q, email, `{`+tickPapers+`, "accept_store_terms": true}`)
	var body map[string]any
	if rec.Code != http.StatusCreated || json.Unmarshal(rec.Body.Bytes(), &body) != nil {
		t.Fatalf("sign-up %s: %d %s", email, rec.Code, rec.Body)
	}
	return body
}

func postSignUp(t *testing.T, router http.Handler, q db.Querier, email, body string) *httptest.ResponseRecorder {
	t.Helper()
	user := testutil.SeedIdentity(t, q, email)
	req := httptest.NewRequest("POST", "/api/auth/orgs", strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+testutil.IdentityJWT(user.ID))
	req.Header.Set("Content-Type", "application/json")
	// Each person has their own address: the sign-in limit counts per address.
	req.RemoteAddr = fmt.Sprintf("203.0.113.%d:1234", user.ID%250+1)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func tenantByDomain(t *testing.T, q db.Querier, domain string) db.Tenant {
	t.Helper()
	tn, err := q.GetTenantByDomain(testutil.Ctx(), &domain)
	if err != nil {
		t.Fatalf("tenant of %s: %v", domain, err)
	}
	return tn
}

func tenantStatusByID(t *testing.T, q db.Querier, id int64) string {
	t.Helper()
	tn, err := q.GetTenant(testutil.Ctx(), id)
	if err != nil {
		t.Fatal(err)
	}
	return tn.Status
}

// The connect hand-off: the Store refuses a second server for one connection,
// and the admin is told why instead of a plain failure.
func TestIntegrationAppStore_ConnectRefusesSecondServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.exchangeRefuse = storeapi.ErrSecondServer
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)

	rec := request(t, router, "POST", "/api/platform/app-store/connect", owner.ID, tenant.ID, "owner")
	var start struct {
		Data struct {
			RedirectURL string `json:"redirect_url"`
		} `json:"data"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &start) != nil {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	u, _ := url.Parse(start.Data.RedirectURL)
	pending := rec.Result().Cookies()
	v := url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {u.Query().Get("state")}}
	rec = request(t, router, "GET", appstore.CallbackPath+"?"+v.Encode(), owner.ID, tenant.ID, "owner", pending...)
	if loc := rec.Header().Get("Location"); loc != "/integrations-store?result=second_server" {
		t.Fatalf("callback: %d %s", rec.Code, loc)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("a refused connection was saved: %d rows", n)
	}
}

// On a server we host and share, a new organization's owner asks the Store
// for its trial: a trial approves it, a company that had one waits with the
// store's reason, and a later report that lists it as bought lets it in.
func TestIntegrationAppStore_SharedSignupTrial(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})

	// Until the first report brings the papers, nobody signs up.
	if rec := postSignUp(t, router, q, "owner@early.example", `{`+tickPapers+`}`); rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "papers_not_loaded") {
		t.Fatalf("sign-up before the papers: %d %s", rec.Code, rec.Body)
	}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	cfg := httptest.NewRecorder()
	router.ServeHTTP(cfg, httptest.NewRequest("GET", "/api/auth/config", nil))
	var config struct{ Papers []storeapi.Paper }
	testutil.DecodeJSON(t, cfg, &config)
	if len(config.Papers) != len(testPapers) || config.Papers[0].URL != testPapers[0].URL {
		t.Fatalf("sign-in options give papers %+v", config.Papers)
	}
	// The creator ticks the papers for the whole organization, as the page
	// showed them.
	if rec := postSignUp(t, router, q, "owner@noterms.example", `{}`); rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "papers_required") {
		t.Fatalf("sign-up without the tick: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE domain = 'noterms.example'`); n != 0 {
		t.Fatalf("an organization was created without the tick")
	}
	if rec := postSignUp(t, router, q, "owner@oldterms.example", `{"accept_papers": [{"id": "store-terms", "version": "2026-01-01"}, {"id": "hosted-terms", "version": "2026-12-11"}, {"id": "hosted-privacy", "version": "2026-12-11"}]}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "papers_changed") {
		t.Fatalf("sign-up with another version: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenants WHERE domain IN ('early.example', 'oldterms.example')`); n != 0 {
		t.Fatalf("an organization was created without a valid tick")
	}
	body := signUp(t, router, q, "owner@trialco.example")
	if body["status"] != "approved" {
		t.Fatalf("a trial did not start: %v", body)
	}
	if len(store.signups) != 1 || store.signups[0].EmailDomain != "trialco.example" || store.signups[0].Secret != "hosted-secret" || !store.signups[0].TermsAccepted ||
		len(store.signups[0].Papers) != len(testPapers) || store.signups[0].Papers[1].ID != storeapi.PaperHostedTerms || store.signups[0].Papers[1].Version != "2026-12-11" {
		t.Fatalf("sign-ups = %+v", store.signups)
	}
	trialco := tenantByDomain(t, q, "trialco.example")
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM hosted_papers_acceptances h JOIN users u ON u.id = h.user_id
		JOIN store_terms_acceptances a ON a.tenant_id = h.tenant_id AND a.user_id = h.user_id AND a.terms_version = '2026-11-27'
		WHERE h.tenant_id = $1 AND u.email = 'owner@trialco.example' AND jsonb_array_length(h.papers) = 3`, trialco.ID); n != 1 {
		t.Fatalf("the tick is not recorded")
	}
	if st := tenantByDomain(t, q, "trialco.example").Status; st != "approved" {
		t.Fatalf("trial org status = %q", st)
	}

	store.signupRefuse = storeapi.ErrTrialUsed
	body = signUp(t, router, q, "owner@usedco.example")
	if body["status"] != "pending" || body["trial_refused"] != "Your company already had its trial." {
		t.Fatalf("refused sign-up: %v", body)
	}
	// A blocked company and a personal email domain wait with the Store's message too.
	for _, c := range []struct{ code, email string }{{storeapi.ErrBlocked, "owner@blocked.example"}, {storeapi.ErrInvalidReport, "owner@personal.example"}} {
		store.signupRefuse = c.code
		if body := signUp(t, router, q, c.email); body["status"] != "pending" || body["trial_refused"] != "Refused: "+c.code {
			t.Fatalf("sign-up with %s: %v", c.code, body)
		}
	}
	used := tenantByDomain(t, q, "usedco.example")
	if used.Status != "pending" {
		t.Fatalf("refused org status = %q", used.Status)
	}

	// A store that does not share this server, or fails, leaves the usual approval.
	for _, c := range []struct{ code, email string }{{storeapi.ErrNotShared, "owner@notshared.example"}, {"unavailable", "owner@storedown.example"}} {
		store.signupRefuse = c.code
		if body := signUp(t, router, q, c.email); body["status"] != "pending" || body["trial_refused"] != "" {
			t.Fatalf("sign-up with %s: %v", c.code, body)
		}
		tn := tenantByDomain(t, q, strings.TrimPrefix(c.email, "owner@"))
		if tn.Status != "pending" || testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1`, tn.ID) != 0 {
			t.Fatalf("sign-up with %s: status %q or an access row", c.code, tn.Status)
		}
	}
	store.signupRefuse = storeapi.ErrTrialUsed

	// The Store lists a refused company with its trial ended: it keeps waiting
	// with its reason. An organization the answer leaves out has no access.
	ended := time.Now().Add(-time.Hour)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(used.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access
		WHERE tenant_id = $1 AND state = 'trial_refused' AND reason = 'Your company already had its trial.'`, used.ID); n != 1 {
		t.Fatal("the refusal and its reason were overwritten")
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1 AND state = 'expired'`, trialco.ID); n != 1 {
		t.Fatal("an organization the Store left out kept its trial")
	}
	// A sign-up saved after the report was sent is not in its answer yet.
	testutil.Exec(t, pool, `UPDATE shared_org_access SET state = 'trial', updated_at = now() + interval '1 minute' WHERE tenant_id = $1`, trialco.ID)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access WHERE tenant_id = $1 AND state = 'trial'`, trialco.ID); n != 1 {
		t.Fatal("a sign-up made while the report was sent lost its trial")
	}

	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(used.ID, 10), Plan: "team", Access: storeapi.Access{State: storeapi.StateActive}}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st := tenantStatusByID(t, q, used.ID); st != "approved" {
		t.Fatalf("bought org status = %q, want approved", st)
	}
}

// A shared-hosting organization whose trial ended is read-only: it reads,
// exports and deletes, and every other write is refused.
func TestIntegrationAppStore_ExpiredOrgIsReadOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	p := testutil.SeedProject(t, q, tenant.ID, "P", "en", []string{"de"})
	vendor := testutil.SeedVendorTenant(t, q, tenant.ID, "Acme Vendor")
	vendorOwner := testutil.SeedUserWithRole(t, q, vendor.ID, "owner@vendor.example", "pw", "owner")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.example", "pw", "owner")
	otherProject := testutil.SeedProject(t, q, other.ID, "O", "en", []string{"de"})
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)

	writes := func() int {
		return request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(p.ID, 10), owner.ID, tenant.ID, "owner").Code
	}
	readOnly := func(rec *httptest.ResponseRecorder) bool {
		return rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "org_read_only")
	}
	setState := func(state string) {
		t.Helper()
		store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(tenant.ID, 10), Access: storeapi.Access{State: state}}}
		if err := svc.Heartbeat(testutil.Ctx()); err != nil {
			t.Fatal(err)
		}
	}
	if code := writes(); code == http.StatusForbidden {
		t.Fatalf("a trial org cannot write: %d", code)
	}

	ended := time.Now().Add(-time.Hour)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(tenant.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	rec := request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(p.ID, 10), owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "org_read_only") ||
		!strings.Contains(rec.Body.String(), "to buy managed hosting and support.") {
		t.Fatalf("write in an expired org: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, router, "GET", "/api/projects/"+strconv.FormatInt(p.ID, 10), owner.ID, tenant.ID, "owner"); rec.Code != 200 {
		t.Fatalf("read in an expired org: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, router, "POST", "/api/projects/"+strconv.FormatInt(p.ID, 10)+"/download", owner.ID, tenant.ID, "owner"); strings.Contains(rec.Body.String(), "org_read_only") {
		t.Fatalf("export in an expired org: %d %s", rec.Code, rec.Body)
	}
	rec = request(t, router, "GET", "/api/auth/me", owner.ID, tenant.ID, "owner")
	if !strings.Contains(rec.Body.String(), `"shared_access":{`) || !strings.Contains(rec.Body.String(), `"state":"expired"`) {
		t.Fatalf("me does not tell the org's state: %s", rec.Body)
	}
	if rec := request(t, router, "GET", "/mcp", owner.ID, tenant.ID, "owner"); !readOnly(rec) {
		t.Fatalf("MCP in an expired org: %d %s", rec.Code, rec.Body)
	}
	// Its vendor organizations follow it; another organization keeps writing.
	if rec := request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(p.ID, 10), vendorOwner.ID, vendor.ID, "owner"); !readOnly(rec) {
		t.Fatalf("write in the vendor org of an expired org: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(otherProject.ID, 10), otherOwner.ID, other.ID, "owner"); rec.Code == http.StatusForbidden {
		t.Fatalf("another org cannot write: %d %s", rec.Code, rec.Body)
	}
	// A license lets it write again; a revoked one locks it too.
	setState(storeapi.StateActive)
	if code := writes(); code == http.StatusForbidden {
		t.Fatalf("a licensed org cannot write: %d", code)
	}
	// A refused company that an operator approved has no access either.
	testutil.Exec(t, pool, `UPDATE shared_org_access SET state = 'trial_refused' WHERE tenant_id = $1`, tenant.ID)
	setState(storeapi.StateExpired)
	if rec := request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(p.ID, 10), owner.ID, tenant.ID, "owner"); !readOnly(rec) {
		t.Fatalf("write in a refused org: %d %s", rec.Code, rec.Body)
	}
	setState(storeapi.StateRevoked)
	if rec := request(t, router, "PATCH", "/api/projects/"+strconv.FormatInt(p.ID, 10), owner.ID, tenant.ID, "owner"); !readOnly(rec) {
		t.Fatalf("write in a revoked org: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, router, "DELETE", "/api/tenants/current", owner.ID, tenant.ID, "owner"); rec.Code >= 400 {
		t.Fatalf("delete in an expired org: %d %s", rec.Code, rec.Body)
	}
}

// The daily pass: each trial email once, the delete warning a week before,
// and the organization closed on its delete date, never before the warning,
// without a mailer or on a store answer older than today.
func TestIntegrationAppStore_SharedPassEmailsAndDeletes(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	trial := testutil.SeedTenant(t, q, "Trial Co")
	testutil.SeedUserWithRole(t, q, trial.ID, "owner@trial.example", "pw", "owner")
	testutil.SeedUserWithRole(t, q, trial.ID, "linguist@trial.example", "pw", "linguist")
	gone := testutil.SeedTenant(t, q, "Gone Co")
	testutil.SeedUserWithRole(t, q, gone.ID, "admin@gone.example", "pw", "admin")
	late := testutil.SeedTenant(t, q, "Late Co")
	testutil.SeedUserWithRole(t, q, late.ID, "admin@late.example", "pw", "admin")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	mail := &fakeMailer{}
	svc.SetMailer(mail)

	now := time.Now()
	trialEnd, ended, deleteAt, lateDelete := now.Add(5*24*time.Hour+12*time.Hour), now.Add(-30*24*time.Hour), now.Add(12*24*time.Hour), now.Add(-time.Hour)
	store.orgs = []storeapi.OrganizationAccess{
		{ID: strconv.FormatInt(trial.ID, 10), Access: storeapi.Access{State: storeapi.StateTrial, AccessEndsAt: &trialEnd}},
		{ID: strconv.FormatInt(gone.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}, DeleteAt: &deleteAt},
		{ID: strconv.FormatInt(late.ID, 10), Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}, DeleteAt: &lateDelete},
	}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	pass := func(at time.Time) []sentEmail {
		t.Helper()
		if err := svc.SharedPass(testutil.Ctx(), at); err != nil {
			t.Fatal(err)
		}
		got := mail.take()
		slices.SortStableFunc(got, func(a, b sentEmail) int { return strings.Compare(a.to, b.to) })
		return got
	}
	is := func(got []sentEmail, want ...string) {
		t.Helper()
		if len(got) != len(want) {
			t.Fatalf("emails = %+v, want %v", got, want)
		}
		for i, w := range want {
			to, subj, _ := strings.Cut(w, " | ")
			if got[i].to != to || !strings.Contains(got[i].subject, subj) {
				t.Fatalf("email %d = %+v, want %s", i, got[i], w)
			}
		}
	}

	// Day 0: the trial's week notice (owners only) and the ended trials' last
	// ones; an organization past its delete date is told before it closes.
	is(pass(now), "admin@gone.example | trial of \"Gone Co\" ended", "admin@late.example | trial of \"Late Co\" ended",
		"admin@late.example | will be deleted", "owner@trial.example | trial of \"Trial Co\" ends")
	if st := tenantStatusByID(t, q, late.ID); st == "deleting" {
		t.Fatal("closed before its admins were told")
	}
	is(pass(now)) // each once
	if st := tenantStatusByID(t, q, late.ID); st != "deleting" {
		t.Fatalf("late org status = %q, want deleting", st)
	}
	is(pass(now.Add(4*24*time.Hour)), "owner@trial.example | ends on")
	is(pass(now.Add(4*24*time.Hour + 12*time.Hour))) // the delete warning waits for its week
	warned := pass(now.Add(5 * 24 * time.Hour))
	is(warned, "admin@gone.example | will be deleted")
	if !strings.Contains(warned[0].body, "The trial of") {
		t.Fatalf("an ended trial's delete warning = %q, want the trial named", warned[0].body)
	}
	if st := tenantStatusByID(t, q, gone.ID); st == "deleting" {
		t.Fatal("closed before its delete date")
	}
	// Without a mailer, or on a store answer older than today, nothing closes.
	svc.SetMailer(nil)
	if err := svc.SharedPass(testutil.Ctx(), deleteAt.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	svc.SetMailer(mail)
	testutil.Exec(t, pool, `UPDATE shared_org_access SET updated_at = now() - interval '1 day' WHERE tenant_id = $1`, gone.ID)
	is(pass(deleteAt.Add(time.Minute)), "owner@trial.example | ended")
	if st := tenantStatusByID(t, q, gone.ID); st == "deleting" {
		t.Fatal("closed without a mailer or on an old store answer")
	}
	// After its delete date the Store no longer lists an ended trial; it still closes.
	store.orgs = store.orgs[:1]
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	is(pass(deleteAt.Add(time.Minute)))
	if st := tenantStatusByID(t, q, gone.ID); st != "deleting" {
		t.Fatalf("gone org status = %q, want deleting", st)
	}
	if st := tenantStatusByID(t, q, trial.ID); st == "deleting" {
		t.Fatal("an org with no delete date was closed")
	}
}

// A failed send records nothing: the organization is not closed, the
// others still get theirs, and the next pass tries it again.
func TestIntegrationAppStore_SharedPassFailedSend(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	down := testutil.SeedTenant(t, q, "Down Co")
	testutil.SeedUserWithRole(t, q, down.ID, "admin@down.example", "pw", "admin")
	up := testutil.SeedTenant(t, q, "Up Co")
	testutil.SeedUserWithRole(t, q, up.ID, "admin@up.example", "pw", "admin")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	mail := &fakeMailer{fail: map[string]bool{"admin@down.example": true}}
	svc.SetMailer(mail)

	ended, deleteAt := time.Now().Add(-30*24*time.Hour), time.Now().Add(-time.Hour)
	store.orgs = nil
	for _, tn := range []db.Tenant{down, up} {
		store.orgs = append(store.orgs, storeapi.OrganizationAccess{ID: strconv.FormatInt(tn.ID, 10),
			Access: storeapi.Access{State: storeapi.StateExpired, AccessEndsAt: &ended}, DeleteAt: &deleteAt})
	}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	pass := func() int {
		t.Helper()
		if err := svc.SharedPass(testutil.Ctx(), time.Now()); err != nil {
			t.Fatal(err)
		}
		return len(mail.take())
	}
	if n := pass(); n != 2 { // up: trial ended, data deleted
		t.Fatalf("first pass sent %d emails, want 2", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM shared_org_access
		WHERE tenant_id = $1 AND trial_notice = '' AND delete_warned_at IS NULL`, down.ID); n != 1 {
		t.Fatal("a failed send was recorded as sent")
	}
	pass()
	if st := tenantStatusByID(t, q, down.ID); st == "deleting" {
		t.Fatal("closed although its admins were never told")
	}
	if st := tenantStatusByID(t, q, up.ID); st != "deleting" {
		t.Fatalf("up org status = %q, want deleting", st)
	}

	mail.fail = nil
	if n := pass(); n != 2 {
		t.Fatalf("retry sent %d emails, want 2", n)
	}
	pass()
	if st := tenantStatusByID(t, q, down.ID); st != "deleting" {
		t.Fatalf("down org status = %q, want deleting", st)
	}
}

// A license on shared hosting: its admins hear 3, 2 and 1 months and 7 days
// before it ends, each email once, the latest due when the pass missed some.
func TestIntegrationAppStore_SharedPassLicenseEmails(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Paid Co")
	testutil.SeedUserWithRole(t, q, tenant.ID, "owner@paid.example", "pw", "owner")
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	mail := &fakeMailer{}
	svc.SetMailer(mail)

	now := time.Now()
	end := now.AddDate(0, 0, 80)
	store.orgs = []storeapi.OrganizationAccess{{ID: strconv.FormatInt(tenant.ID, 10), Plan: "team",
		Access: storeapi.Access{State: storeapi.StateActive, LicenseEndsAt: &end}}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	for i, step := range []struct {
		at   time.Time
		sent int
	}{
		{now, 1},                    // within 3 months
		{now, 0},                    // once
		{end.AddDate(0, 0, -25), 1}, // 1 month: 2 months was missed, one email
		{end.AddDate(0, 0, -6), 1},  // 7 days
		{end.Add(-time.Hour), 0},    // no more
	} {
		if err := svc.SharedPass(testutil.Ctx(), step.at); err != nil {
			t.Fatal(err)
		}
		got := mail.take()
		if len(got) != step.sent || (step.sent == 1 && !strings.Contains(got[0].subject, "license of \"Paid Co\" ends")) {
			t.Fatalf("step %d: emails = %+v, want %d", i, got, step.sent)
		}
	}

	// The license expired: one email that says so, never the trial's.
	store.orgs[0].Access = storeapi.Access{State: storeapi.StateExpired, LicenseEndsAt: &end, AccessEndsAt: &end}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	for i, sent := range []int{1, 0} {
		if err := svc.SharedPass(testutil.Ctx(), end.Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
		got := mail.take()
		if len(got) != sent || (sent == 1 && got[0].subject != `The license of "Paid Co" ended`) {
			t.Fatalf("expired pass %d: emails = %+v, want %d", i, got, sent)
		}
	}

	// Its delete date: the warning names the license, never a trial.
	deleteAt := end.AddDate(0, 0, 30)
	store.orgs[0].DeleteAt = &deleteAt
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if err := svc.SharedPass(testutil.Ctx(), deleteAt.AddDate(0, 0, -6)); err != nil {
		t.Fatal(err)
	}
	got := mail.take()
	if len(got) != 1 || !strings.Contains(got[0].subject, "will be deleted") ||
		!strings.Contains(got[0].body, "The license of") || strings.Contains(got[0].body, "trial") {
		t.Fatalf("delete warning of an ended license = %+v, want one that names the license", got)
	}
}

// The Usage page: owners and admins see their own organization's months.
func TestIntegrationAppStore_UsagePage(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.papers = nil // a Store that gives no papers holds nobody
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	pm := testutil.SeedUserWithRole(t, q, tenant.ID, "pm@acme.example", "pw", "project_manager")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	usage := func(userID, tenantID int64) appstore.Usage {
		t.Helper()
		rec := request(t, router, "GET", "/api/org/usage", userID, tenantID, "owner")
		var got struct{ Data appstore.Usage }
		if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &got) != nil {
			t.Fatalf("usage: %d %s", rec.Code, rec.Body)
		}
		return got.Data
	}

	// A server that does not share its organizations: the server's plan.
	store.access = &storeapi.Access{State: storeapi.StateActive, Limits: &storeapi.Limits{Period: storeapi.LimitsPerYear, StorageBytes: 9}}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if got := usage(owner.ID, tenant.ID); got.Plan != storeapi.PlanOwnContent || got.Limits == nil || got.Limits.StorageBytes != 9 {
		t.Fatalf("server plan = %q %+v", got.Plan, got.Limits)
	}
	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily`)

	this := time.Now().UTC()
	last := time.Date(this.Year(), this.Month(), 1, 0, 0, 0, 0, time.UTC).AddDate(0, -1, 0)
	for _, r := range []struct {
		day                 time.Time
		tenant, nhw, pw, sb int64
	}{
		{last, tenant.ID, 10, 100, 1000},
		{last.AddDate(0, 0, 3), tenant.ID, 5, 50, 1500},
		{this, tenant.ID, 7, 70, 2000},
		{this, other.ID, 999, 999, 999},
		{last.AddDate(-2, 0, 0), tenant.ID, 999, 999, 999}, // older than the page shows
	} {
		testutil.Exec(t, pool, `INSERT INTO app_store_usage_daily (day, tenant_id, new_human_words, processed_words, storage_bytes)
			VALUES ($1, $2, $3, $4, $5)`, r.day.Format(time.DateOnly), r.tenant, r.nhw, r.pw, r.sb)
	}
	testutil.Exec(t, pool, `INSERT INTO shared_org_access (tenant_id, plan, state, limits)
		VALUES ($1, 'team', 'trial', '{"period": "year", "processed_words": 500000}')`, tenant.ID)

	if rec := request(t, router, "GET", "/api/org/usage", pm.ID, tenant.ID, "project_manager"); rec.Code != http.StatusForbidden {
		t.Fatalf("a project manager: %d", rec.Code)
	}
	// A shared server: an organization with no plan of its own has none.
	if got := usage(otherOwner.ID, other.ID); got.Plan != "" || got.Limits != nil {
		t.Fatalf("an org with no plan of its own: %q %+v", got.Plan, got.Limits)
	}
	got := struct{ Data appstore.Usage }{usage(owner.ID, tenant.ID)}
	want := appstore.Usage{Plan: "team", CountedThrough: this.Format(time.DateOnly), Months: []appstore.UsageMonth{
		{Month: last.Format("2006-01"), NewHumanWords: 15, ProcessedWords: 150, StorageBytes: 1500},
		{Month: this.Format("2006-01"), NewHumanWords: 7, ProcessedWords: 70, StorageBytes: 2000},
	}}
	if got.Data.Limits == nil || got.Data.Limits.ProcessedWords != 500000 || got.Data.Limits.NewHumanWords != 0 {
		t.Fatalf("limits = %+v", got.Data.Limits)
	}
	if got.Data.Plan != want.Plan || got.Data.CountedThrough != want.CountedThrough || !slices.Equal(got.Data.Months, want.Months) {
		t.Fatalf("usage = %+v, want %+v", got.Data, want)
	}
}
