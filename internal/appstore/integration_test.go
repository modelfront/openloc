package appstore_test

import (
	"cmp"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

const baseURL = "http://localhost:5173"

// fakeStore answers the instance API like the store does.
type fakeStore struct {
	mu              sync.Mutex
	challenge       string // set by the test from the connect redirect
	exchanged       []storeapi.ExchangeRequest
	reports         []storeapi.HeartbeatRequest
	heartbeatStatus int
	// access is the state every answer carries; nil sends none. A refused
	// heartbeat carries it too, with refuseCode.
	access     *storeapi.Access
	refuseCode string
	// plan is the server's plan in every heartbeat answer; notShared
	// answers that the server is not shared.
	plan      string
	notShared bool
	down      bool
	// papers is a shared server's list in every heartbeat answer.
	papers []storeapi.Paper
	// exchangeRefuse refuses every exchange with this code.
	exchangeRefuse string
	// disconnected are the disconnects asked; disconnectStatus answers
	// them (0: 204), with disconnectCode when it is a refusal.
	disconnected     []storeapi.DisconnectRequest
	disconnectStatus int
	disconnectCode   string
	// onDisconnect runs when a disconnect arrives, before the answer.
	onDisconnect func()
	// finds are the domains asked for, elsewhere the hosts that have each;
	// findFails answers 503.
	finds     []storeapi.FindOrganizationRequest
	elsewhere map[string][]string
	findFails bool
	// Shared hosting: the sign-ups asked, the answer to them (a refusal
	// when signupRefuse is set) and the organizations every report's
	// answer lists.
	signups      []storeapi.SignupRequest
	signupRefuse string
	// signupRefusalFor refuses the sign-ups of these email domains with the
	// code.
	signupRefusalFor map[string]string
	signupAccess     storeapi.Access
	orgs             []storeapi.OrganizationAccess
	// trialsWaiting is every report answer's list; signupFails, when set,
	// answers every sign-up with that status and no body.
	trialsWaiting []string
	// records are the organizations every report's answer says the Store has a
	// record of; one the server says is deleted leaves it for deletedOrgs,
	// unless deletedFails.
	records      []string
	deletedOrgs  []string
	deletedFails bool
	// deletedCalls is how many organizations each such call named.
	deletedCalls []int
	signupFails  int
	// onSignup runs when a sign-up arrives, before the answer.
	onSignup func()
	// preinstalled is the heartbeat answer's list; zips serves their keyless
	// downloads by "<id>/<version>", and downloadAuth records each
	// download's Authorization header.
	preinstalled []storeapi.Preinstalled
	zips         map[string][]byte
	downloadAuth []string
	// terms is the Store Terms the keyless terms path serves (nil: 404);
	// termsReads counts the reads.
	terms      *storeapi.Terms
	termsReads int
	srv        *httptest.Server
}

// testPapers are the papers the fake store gives a shared server.
var testPapers = []storeapi.Paper{
	{ID: storeapi.PaperStoreTerms, Name: "Store Terms", URL: "https://store.example.com/terms", Version: "2026-11-27", Accept: true},
	{ID: storeapi.PaperHostedTerms, Name: "Hosted Terms", URL: "https://store.example.com/hosted-terms", Version: "2026-12-11", Accept: true},
	{ID: storeapi.PaperHostedPrivacy, Name: "Hosted Privacy Notice", URL: "https://store.example.com/hosted-privacy", Version: "2026-12-11"},
}

// tickPapers is the body field of a tick on testPapers.
const tickPapers = `"accept_papers": [{"id": "store-terms", "version": "2026-11-27"}, {"id": "hosted-terms", "version": "2026-12-11"}, {"id": "hosted-privacy", "version": "2026-12-11"}]`

func newFakeStore(t *testing.T) *fakeStore {
	f := &fakeStore{heartbeatStatus: 200, access: &storeapi.Access{State: storeapi.StateActive}, refuseCode: storeapi.ErrRevoked,
		plan: storeapi.PlanOwnContent, signupAccess: storeapi.Access{State: storeapi.StateTrial}, papers: testPapers}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		switch r.URL.Path {
		case appstore.HealthPath:
			if f.down {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case storeapi.PathExchange:
			var req storeapi.ExchangeRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.exchanged = append(f.exchanged, req)
			if f.exchangeRefuse != "" {
				w.WriteHeader(409)
				_ = json.NewEncoder(w).Encode(storeapi.Error{Code: f.exchangeRefuse, Message: "refused"})
				return
			}
			if req.Code != "good-code" || storeapi.CodeChallenge(req.CodeVerifier) != f.challenge || req.RedirectURI != baseURL+appstore.CallbackPath {
				w.WriteHeader(400)
				_ = json.NewEncoder(w).Encode(storeapi.Error{Code: storeapi.ErrInvalidCode, Message: "bad code"})
				return
			}
			_ = json.NewEncoder(w).Encode(storeapi.Credentials{InstanceID: "iid-1", Secret: "s3cret-value", Plan: storeapi.PlanOwnContent,
				Key: "key-1", KeyExpiresAt: time.Now().Add(storeapi.KeyLifetime), Access: f.access})
		case storeapi.PathHeartbeat:
			var req storeapi.HeartbeatRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.reports = append(f.reports, req)
			if f.heartbeatStatus != 200 {
				w.WriteHeader(f.heartbeatStatus)
				_ = json.NewEncoder(w).Encode(storeapi.Error{Code: f.refuseCode, Message: "The Store access of this instance was revoked.", Access: f.access})
				return
			}
			resp := storeapi.HeartbeatResponse{Plan: f.plan, Key: "key-2",
				KeyExpiresAt: time.Now().Add(storeapi.KeyLifetime), Access: f.access, Organizations: f.orgs, Preinstalled: f.preinstalled, Shared: !f.notShared,
				TrialsWaiting: f.trialsWaiting, OrganizationRecords: f.records}
			if resp.Shared {
				resp.Papers = f.papers
			}
			_ = json.NewEncoder(w).Encode(resp)
		case storeapi.PathDisconnect:
			var req storeapi.DisconnectRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.disconnected = append(f.disconnected, req)
			if f.onDisconnect != nil {
				f.onDisconnect()
			}
			if f.disconnectStatus != 0 {
				w.WriteHeader(f.disconnectStatus)
				_ = json.NewEncoder(w).Encode(storeapi.Error{Code: f.disconnectCode, Message: "refused"})
				return
			}
			w.WriteHeader(http.StatusNoContent)
		case storeapi.PathOrganizationsDeleted:
			var req storeapi.OrganizationsDeletedRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.deletedCalls = append(f.deletedCalls, len(req.Organizations))
			if f.deletedFails {
				w.WriteHeader(http.StatusInternalServerError)
				return
			}
			f.deletedOrgs = append(f.deletedOrgs, req.Organizations...)
			f.records = slices.DeleteFunc(slices.Clone(f.records), func(id string) bool { return slices.Contains(req.Organizations, id) })
			w.WriteHeader(http.StatusNoContent)
		case storeapi.PathFindOrganization:
			var req storeapi.FindOrganizationRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.finds = append(f.finds, req)
			if f.findFails {
				w.WriteHeader(http.StatusServiceUnavailable)
				return
			}
			_ = json.NewEncoder(w).Encode(storeapi.FindOrganizationResponse{ServerHosts: f.elsewhere[req.EmailDomain]})
		case storeapi.PathSignup:
			var req storeapi.SignupRequest
			_ = json.NewDecoder(r.Body).Decode(&req)
			f.signups = append(f.signups, req)
			if f.onSignup != nil {
				f.onSignup()
			}
			if f.signupFails != 0 {
				w.WriteHeader(f.signupFails)
				return
			}
			if refuse := cmp.Or(f.signupRefusalFor[req.EmailDomain], f.signupRefuse); refuse != "" {
				msg := "Your company already had its trial."
				if refuse != storeapi.ErrTrialUsed {
					msg = "Refused: " + refuse
				}
				w.WriteHeader(403)
				_ = json.NewEncoder(w).Encode(storeapi.Error{Code: refuse, Message: msg})
				return
			}
			_ = json.NewEncoder(w).Encode(storeapi.OrganizationAccess{ID: req.Organization, Plan: storeapi.PlanOwnContent, Access: f.signupAccess})
		case storeapi.PathTerms:
			f.termsReads++
			if f.terms == nil {
				w.WriteHeader(404)
				return
			}
			_ = json.NewEncoder(w).Encode(f.terms)
		default:
			for _, p := range f.preinstalled {
				if r.URL.Path == storeapi.PreinstalledDownloadPath(p.ID, p.Version) {
					f.downloadAuth = append(f.downloadAuth, r.Header.Get("Authorization"))
					_, _ = w.Write(f.zips[p.ID+"/"+p.Version])
					return
				}
			}
			w.WriteHeader(404)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func request(t *testing.T, router chi.Router, method, path string, userID, tenantID int64, role string, cookies ...*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, path, nil)
	req.Header.Set("Authorization", testutil.AuthHeaderWithRole(userID, tenantID, role))
	for _, c := range cookies {
		req.AddCookie(c)
	}
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	return rec
}

func TestIntegrationAppStore_GateFollowsPlatformAdmins(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	admin := testutil.SeedUserWithRole(t, q, tenant.ID, "admin@acme.example", "pw", "admin")
	operator := testutil.SeedUserWithRole(t, q, tenant.ID, "ops@openloc.example", "pw", "admin")
	cfg := appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}

	withOps, _ := apptest.NewTestRouterWithAppStore(t, pool, cfg, []string{"ops@openloc.example"})
	if rec := request(t, withOps, "GET", "/api/platform/app-store", owner.ID, tenant.ID, "owner"); rec.Code != 403 {
		t.Fatalf("owner with platform admins configured: %d, want 403", rec.Code)
	}
	if rec := request(t, withOps, "GET", "/api/platform/app-store", operator.ID, tenant.ID, "admin"); rec.Code != 200 {
		t.Fatalf("platform admin: %d %s", rec.Code, rec.Body)
	}
	if rec := request(t, withOps, "POST", "/api/platform/app-store/sync", owner.ID, tenant.ID, "owner"); rec.Code != 403 {
		t.Fatalf("owner's sync with platform admins configured: %d, want 403", rec.Code)
	}
	if rec := request(t, withOps, "POST", "/api/platform/app-store/sync", operator.ID, tenant.ID, "admin"); rec.Code != 200 {
		t.Fatalf("platform admin's sync: %d %s", rec.Code, rec.Body)
	}

	noOps, _ := apptest.NewTestRouterWithAppStore(t, pool, cfg, nil)
	if rec := request(t, noOps, "GET", "/api/platform/app-store", owner.ID, tenant.ID, "owner"); rec.Code != 200 {
		t.Fatalf("owner without platform admins: %d %s", rec.Code, rec.Body)
	}
	for _, role := range []string{"admin", "project_manager", "linguist"} {
		if rec := request(t, noOps, "POST", "/api/platform/app-store/connect", admin.ID, tenant.ID, role); rec.Code != 403 {
			t.Fatalf("%s connect: %d, want 403", role, rec.Code)
		}
		if rec := request(t, noOps, "POST", "/api/platform/app-store/sync", admin.ID, tenant.ID, role); rec.Code != 403 {
			t.Fatalf("%s sync: %d, want 403", role, rec.Code)
		}
	}

	// The owner of an organization nobody has approved yet (a pending
	// sign-up) is not the server's admin: the report covers every
	// organization on the server.
	pending := testutil.SeedTenant(t, q, "Pending")
	if _, err := q.SetTenantStatus(context.Background(), db.SetTenantStatusParams{ID: pending.ID, Status: "pending"}); err != nil {
		t.Fatal(err)
	}
	signup := testutil.SeedUserWithRole(t, q, pending.ID, "owner@pending.example", "pw", "owner")
	for _, m := range []string{"GET", "DELETE"} {
		if rec := request(t, noOps, m, "/api/platform/app-store", signup.ID, pending.ID, "owner"); rec.Code != 403 {
			t.Fatalf("pending organization's owner %s: %d, want 403", m, rec.Code)
		}
	}
	for _, path := range []string{"/api/platform/app-store/connect", "/api/platform/app-store/sync"} {
		if rec := request(t, noOps, "POST", path, signup.ID, pending.ID, "owner"); rec.Code != 403 {
			t.Fatalf("pending organization's owner POST %s: %d, want 403", path, rec.Code)
		}
	}

	// Nor is the owner of a Playground organization, whatever its token says.
	playground := testutil.SeedTenant(t, q, "Playground")
	if _, err := pool.Exec(context.Background(), `UPDATE tenants SET kind = 'demo' WHERE id = $1`, playground.ID); err != nil {
		t.Fatal(err)
	}
	demoOwner := testutil.SeedUserWithRole(t, q, playground.ID, "owner@playground.example", "pw", "owner")
	if rec := request(t, noOps, "GET", "/api/platform/app-store", demoOwner.ID, playground.ID, "owner"); rec.Code != 403 {
		t.Fatalf("Playground organization's owner: %d, want 403", rec.Code)
	}
	if rec := request(t, noOps, "POST", "/api/platform/app-store/sync", demoOwner.ID, playground.ID, "owner"); rec.Code != 403 {
		t.Fatalf("Playground organization's owner sync: %d, want 403", rec.Code)
	}
}

// A store that does not answer yet (not launched, or down) is not opened:
// connect says so instead of sending the admin to a dead page, and starts
// nothing.
func TestIntegrationAppStore_ConnectWhenStoreIsNotUp(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	down := newFakeStore(t)
	down.down = true
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close() // nothing listens there any more

	for name, storeURL := range map[string]string{"unhealthy": down.srv.URL, "unreachable": gone.URL} {
		t.Run(name, func(t *testing.T) {
			router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: storeURL, BaseURL: baseURL}, nil)
			rec := request(t, router, "POST", "/api/platform/app-store/connect", owner.ID, tenant.ID, "owner")
			var out struct {
				Data struct {
					RedirectURL string `json:"redirect_url"`
					ComingSoon  bool   `json:"coming_soon"`
				} `json:"data"`
			}
			if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
				t.Fatalf("connect: %d %s", rec.Code, rec.Body)
			}
			if !out.Data.ComingSoon || out.Data.RedirectURL != "" {
				t.Fatalf("connect = %+v, want coming soon and no redirect", out.Data)
			}
			if len(rec.Result().Cookies()) != 0 {
				t.Fatalf("set cookies %v for a connection that never started", rec.Result().Cookies())
			}
		})
	}
}

func TestIntegrationAppStore_ConnectReportDisconnect(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	testutil.SeedUserWithRole(t, q, tenant.ID, "linguist@acme.example", "pw", "linguist")
	other := testutil.SeedTenant(t, q, "Other")
	testutil.SeedUserWithRole(t, q, other.ID, "pm@other.example", "pw", "project_manager")
	apptest.SeedExtension(t, q, tenant.ID, "mockqe")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Revision: "abc123"}, nil)

	// Start: the store page with our callback, a state and a PKCE challenge.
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
	if u.Path != storeapi.PathConnect || u.Query().Get("redirect_uri") != baseURL+appstore.CallbackPath || u.Query().Get("state") == "" {
		t.Fatalf("redirect = %s", u)
	}
	// The Store connects only a Store account with the same email as the
	// OpenLoc login that pressed Connect.
	if got := u.Query().Get(storeapi.QueryEmail); got != owner.Email {
		t.Fatalf("email = %q, want the caller's login %q", got, owner.Email)
	}
	store.challenge = u.Query().Get("code_challenge")
	var pending *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "appstore_pending" {
			pending = c
		}
	}
	if pending == nil || !pending.HttpOnly {
		t.Fatalf("pending cookie = %+v", pending)
	}
	state := u.Query().Get("state")
	cb := func(v url.Values, cookies ...*http.Cookie) string {
		rec := request(t, router, "GET", appstore.CallbackPath+"?"+v.Encode(), owner.ID, tenant.ID, "owner", cookies...)
		if rec.Code != http.StatusSeeOther {
			t.Fatalf("callback: %d %s", rec.Code, rec.Body)
		}
		return rec.Header().Get("Location")
	}

	// A callback without the cookie, or with another state, exchanges nothing.
	if loc := cb(url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {state}}); loc != "/integrations-store?result=expired" {
		t.Fatalf("no cookie: %s", loc)
	}
	if loc := cb(url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {"forged"}}, pending); loc != "/integrations-store?result=expired" {
		t.Fatalf("wrong state: %s", loc)
	}
	if loc := cb(url.Values{"status": {"sales"}, "state": {state}}, pending); loc != "/integrations-store?result=sales" {
		t.Fatalf("sales: %s", loc)
	}
	if len(store.exchanged) != 0 {
		t.Fatalf("exchanged %d times before a valid callback", len(store.exchanged))
	}
	if loc := cb(url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {state}}, pending); loc != "/integrations-store?result=connected" {
		t.Fatalf("connected: %s", loc)
	}
	conn, err := q.GetAppStoreConnection(testutil.Ctx())
	if err != nil || conn.InstanceID != "iid-1" || conn.InstanceKey != "key-1" || conn.Company != "Acme" || conn.AdminEmail != "owner@acme.example" {
		t.Fatalf("saved = %+v, %v", conn, err)
	}
	if conn.SecretEncrypted == "" || strings.Contains(conn.SecretEncrypted, "s3cret-value") {
		t.Fatalf("secret is not encrypted: %q", conn.SecretEncrypted)
	}
	rec = request(t, router, "GET", "/api/platform/app-store", owner.ID, tenant.ID, "owner")
	if rec.Code != 200 || strings.Contains(rec.Body.String(), "s3cret") || !strings.Contains(rec.Body.String(), `"connected":true`) {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}

	// The report: exactly the listed fields, the number of email domains and
	// never addresses or domains.
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.reports) != 1 || store.reports[0].Secret != "s3cret-value" || store.reports[0].InstanceID != "iid-1" {
		t.Fatalf("reports = %+v", store.reports)
	}
	r := store.reports[0].Report
	if r.Total.Users != 3 || r.Total.EmailDomains != 2 || r.Version != "abc123" ||
		r.Company != "Acme" || len(r.Extensions) != 1 || r.Extensions[0].ID != "mockqe" || r.Extensions[0].Tier != "sideloaded" {
		t.Fatalf("report = %+v", r)
	}
	raw, _ := json.Marshal(r)
	for _, addr := range []string{"linguist@acme.example", "pm@other.example", "other.example"} {
		if strings.Contains(string(raw), addr) {
			t.Fatalf("the report carries a user address %q: %s", addr, raw)
		}
	}
	var keys map[string]any
	_ = json.Unmarshal(raw, &keys)
	got := make([]string, 0, len(keys))
	for k := range keys {
		got = append(got, k)
	}
	slices.Sort(got)
	if want := []string{"admin_email", "company", "extensions", "last_day", "organization_count", "organizations",
		"total", "usage_day", "version"}; !slices.Equal(got, want) {
		t.Fatalf("report fields = %v, want %v", got, want)
	}
	if conn, _ := q.GetAppStoreConnection(testutil.Ctx()); conn.InstanceKey != "key-2" || !conn.LastReportAt.Valid {
		t.Fatalf("after the report: key %q, last report %v", conn.InstanceKey, conn.LastReportAt)
	}

	// A refusal without a state: kept for the admin, not retried; the key stays.
	store.heartbeatStatus, store.refuseCode = 403, storeapi.ErrInvalidReport
	store.access = nil
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatalf("revoked report: %v, want nil", err)
	}
	if conn, _ := q.GetAppStoreConnection(testutil.Ctx()); conn.LastError == nil || !strings.Contains(*conn.LastError, "revoked") || conn.InstanceKey != "key-2" {
		t.Fatalf("after a refusal: %+v", conn)
	}

	if rec := request(t, router, "DELETE", "/api/platform/app-store", owner.ID, tenant.ID, "owner"); rec.Code != 200 || !strings.Contains(rec.Body.String(), `"store_told":true`) {
		t.Fatalf("disconnect: %d %s, want 200 with the Store told", rec.Code, rec.Body.String())
	}
	if len(store.disconnected) != 1 || store.disconnected[0] != (storeapi.DisconnectRequest{InstanceID: "iid-1", Secret: "s3cret-value"}) {
		t.Fatalf("Store told of the disconnect: %+v, want once with the credentials", store.disconnected)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("rows after disconnect = %d", n)
	}
	testutil.Exec(t, pool, `DELETE FROM app_store_usage_daily`)
	if err := svc.Heartbeat(testutil.Ctx()); err != nil || len(store.reports) != 2 {
		t.Fatalf("not connected: err %v, %d reports, want no new one", err, len(store.reports))
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_usage_daily WHERE tenant_id = $1`, tenant.ID); n != 1 {
		t.Fatalf("usage days recorded while not connected = %d, want 1", n)
	}
}

func TestIntegrationAppStore_HostedReportsWithoutConnecting(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}, nil)

	if rec := request(t, router, "POST", "/api/platform/app-store/connect", owner.ID, tenant.ID, "owner"); rec.Code != 400 {
		t.Fatalf("connect on a hosted server: %d, want 400", rec.Code)
	}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if len(store.reports) != 1 || store.reports[0].InstanceID != "hosted-1" || store.reports[0].Secret != "hosted-secret" {
		t.Fatalf("reports = %+v", store.reports)
	}
	conn, err := q.GetAppStoreConnection(testutil.Ctx())
	if err != nil || conn.InstanceID != "hosted-1" || conn.InstanceKey != "key-2" || conn.SecretEncrypted != "" {
		t.Fatalf("hosted row = %+v, %v", conn, err)
	}
}

// Over HTTPS the pending-connection cookie is Secure, and the callback clears
// it with the same Secure, Path and SameSite, or the browser keeps it.
func TestIntegrationAppStore_PendingCookieIsSecureOverHTTPS(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	const httpsBase = "https://app.example.com"
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: httpsBase, Revision: "abc123"}, nil)

	pendingOf := func(rec *httptest.ResponseRecorder) *http.Cookie {
		t.Helper()
		for _, c := range rec.Result().Cookies() {
			if c.Name == "appstore_pending" {
				return c
			}
		}
		t.Fatalf("no appstore_pending cookie in %v", rec.Result().Cookies())
		return nil
	}
	rec := request(t, router, "POST", "/api/platform/app-store/connect", owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	var start struct {
		Data struct {
			RedirectURL string `json:"redirect_url"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &start); err != nil {
		t.Fatal(err)
	}
	u, _ := url.Parse(start.Data.RedirectURL)
	set := pendingOf(rec)

	v := url.Values{"status": {"sales"}, "state": {u.Query().Get("state")}}
	done := request(t, router, "GET", appstore.CallbackPath+"?"+v.Encode(), owner.ID, tenant.ID, "owner", set)
	cleared := pendingOf(done)

	if !set.Secure || !cleared.Secure {
		t.Errorf("Secure: set %v, cleared %v; want both", set.Secure, cleared.Secure)
	}
	if set.Path != cleared.Path || set.SameSite != cleared.SameSite || set.HttpOnly != cleared.HttpOnly {
		t.Errorf("set %+v and clear %+v differ", set, cleared)
	}
	if cleared.MaxAge >= 0 {
		t.Errorf("clear MaxAge = %d, want < 0", cleared.MaxAge)
	}
}

// tick is a creator's tick, as SignUpOrganization sends it.
var tick = []storeapi.AcceptedPaper{{ID: storeapi.PaperStoreTerms, Version: "2026-11-27", AcceptedAt: time.Now()}}
