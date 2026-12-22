package appstore_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	"openloc/internal/extension/exttest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// connectThroughStore runs the connect hand-off with the fake store and
// fails the test unless it ends connected.
func connectThroughStore(t *testing.T, router chi.Router, store *fakeStore, userID, tenantID int64) {
	t.Helper()
	rec := request(t, router, "POST", "/api/platform/app-store/connect", userID, tenantID, "owner")
	var start struct {
		Data struct {
			RedirectURL string `json:"redirect_url"`
		} `json:"data"`
	}
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &start) != nil {
		t.Fatalf("connect: %d %s", rec.Code, rec.Body)
	}
	u, err := url.Parse(start.Data.RedirectURL)
	if err != nil {
		t.Fatal(err)
	}
	store.mu.Lock()
	store.challenge = u.Query().Get("code_challenge")
	store.mu.Unlock()
	var pending *http.Cookie
	for _, c := range rec.Result().Cookies() {
		if c.Name == "appstore_pending" {
			pending = c
		}
	}
	v := url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {u.Query().Get("state")}}
	rec = request(t, router, "GET", appstore.CallbackPath+"?"+v.Encode(), userID, tenantID, "owner", pending)
	if loc := rec.Header().Get("Location"); loc != "/integrations-store?result=connected" {
		t.Fatalf("callback ended at %q, want connected", loc)
	}
}

func statusOf(t *testing.T, router chi.Router, userID, tenantID int64) appstore.Status {
	t.Helper()
	rec := request(t, router, "GET", "/api/platform/app-store", userID, tenantID, "owner")
	var out struct{ Data appstore.Status }
	if rec.Code != 200 || json.Unmarshal(rec.Body.Bytes(), &out) != nil {
		t.Fatalf("status: %d %s", rec.Code, rec.Body)
	}
	return out.Data
}

func historyStates(t *testing.T, pool *pgxpool.Pool, instanceID string) []string {
	t.Helper()
	rows, err := pool.Query(context.Background(), `SELECT state FROM app_store_access_history WHERE instance_id = $1 ORDER BY id`, instanceID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var out []string
	for rows.Next() {
		var s string
		if err := rows.Scan(&s); err != nil {
			t.Fatal(err)
		}
		out = append(out, s)
	}
	return out
}

func refusedMessage(t *testing.T, svc *appstore.Service) string {
	t.Helper()
	_, err := svc.InstanceKey(testutil.Ctx())
	var nc *appstore.NotConnectedError
	if !errors.As(err, &nc) || nc.State != appstore.StateRefused {
		t.Fatalf("InstanceKey: %v, want a refusal", err)
	}
	return nc.Msg
}

// The state comes with the credentials and every report, is kept once per
// change, and decides the key: a refusal that carries a state is read by the
// state whatever its code, the server keeps reporting, and a later good
// answer brings the key and the state back.
func TestIntegrationAppStoreAccess_StateFollowsTheStore(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)

	trialEnds := time.Now().Add(10*24*time.Hour + time.Hour)
	store.access = &storeapi.Access{State: storeapi.StateTrial, AccessEndsAt: &trialEnds}
	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	st := statusOf(t, router, owner.ID, tenant.ID)
	if st.State != storeapi.StateTrial || st.Line != "Trial, 10 days left. Talk to us for a license." || !st.Warn ||
		st.Notice != appstore.LicenseNotice || st.AccessEndsAt == nil || !st.AccessEndsAt.Equal(trialEnds.Truncate(time.Microsecond)) ||
		st.KeyExpiresAt == nil {
		t.Fatalf("after connecting: %+v", st)
	}
	if got := historyStates(t, pool, "iid-1"); len(got) != 1 {
		t.Fatalf("history after connecting = %v, want one row", got)
	}

	// The same state again adds no row.
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if got := historyStates(t, pool, "iid-1"); len(got) != 1 {
		t.Fatalf("history after an equal answer = %v, want one row", got)
	}

	// A refusal with a code this server does not know, read by its state.
	since := time.Now().Add(-time.Hour)
	store.heartbeatStatus, store.refuseCode = 403, "a_new_code"
	store.access = &storeapi.Access{State: storeapi.StateExpired, Reason: "The trial ended.", Since: &since}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatalf("refused report: %v, want nil (not retried)", err)
	}
	st = statusOf(t, router, owner.ID, tenant.ID)
	if st.State != storeapi.StateExpired || st.Reason != "The trial ended." || !st.Warn || st.LastError != "" ||
		st.Line != "The trial or the license of this server ended. A license is needed." || st.KeyExpiresAt != nil {
		t.Fatalf("after the refusal: %+v", st)
	}
	if msg := refusedMessage(t, svc); msg != st.Line+" "+appstore.LicenseNotice {
		t.Fatalf("key check message = %q", msg)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false for an expired server", ok, err)
	}

	// An expired server keeps reporting.
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if n := len(store.reports); n != 3 {
		t.Fatalf("reports = %d, want 3: an expired server keeps reporting", n)
	}

	store.heartbeatStatus = 200
	store.access = &storeapi.Access{State: storeapi.StateActive}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if key, err := svc.InstanceKey(testutil.Ctx()); err != nil || key != "key-2" {
		t.Fatalf("InstanceKey after a good answer = %q, %v", key, err)
	}
	st = statusOf(t, router, owner.ID, tenant.ID)
	if st.State != storeapi.StateActive || st.Warn || st.Line != "This server's Store access is active." || st.KeyExpiresAt == nil {
		t.Fatalf("after a good answer: %+v", st)
	}
	if got := strings.Join(historyStates(t, pool, "iid-1"), ","); got != "trial,expired,active" {
		t.Fatalf("history = %s", got)
	}
}

// A revoked server: the store's long reason is kept cut to 500 bytes on a
// character boundary, and the server is not connected.
func TestIntegrationAppStoreAccess_RevokedWithLongReason(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)

	store.heartbeatStatus = 403
	store.access = &storeapi.Access{State: storeapi.StateRevoked, Reason: strings.Repeat("é", 400)}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	st := statusOf(t, router, owner.ID, tenant.ID)
	if st.State != storeapi.StateRevoked || st.Reason != strings.Repeat("é", 250) ||
		st.Line != "This server's use of OpenLoc is not licensed. Its Store access was revoked." || st.KeyExpiresAt != nil {
		t.Fatalf("revoked: state %q, reason %d bytes, line %q", st.State, len(st.Reason), st.Line)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false", ok, err)
	}
}

// A 2xx answer without the state is a bug in the store: an error, retried,
// and a connect hand-off saves nothing.
func TestIntegrationAppStoreAccess_AnswerWithoutStateIsAnError(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)

	store.access = nil
	if err := svc.Heartbeat(testutil.Ctx()); err == nil {
		t.Fatal("heartbeat answer without a state: nil error, want one")
	}
	if conn, _ := q.GetAppStoreConnection(testutil.Ctx()); conn.InstanceKey != "key-1" {
		t.Fatalf("key = %q, want key-1 kept", conn.InstanceKey)
	}

	if rec := request(t, router, "DELETE", "/api/platform/app-store", owner.ID, tenant.ID, "owner"); rec.Code != 200 {
		t.Fatalf("disconnect: %d", rec.Code)
	}
	rec := request(t, router, "POST", "/api/platform/app-store/connect", owner.ID, tenant.ID, "owner")
	var start struct {
		Data struct {
			RedirectURL string `json:"redirect_url"`
		} `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &start)
	u, _ := url.Parse(start.Data.RedirectURL)
	store.challenge = u.Query().Get("code_challenge")
	v := url.Values{"status": {"connected"}, "code": {"good-code"}, "state": {u.Query().Get("state")}}
	rec = request(t, router, "GET", appstore.CallbackPath+"?"+v.Encode(), owner.ID, tenant.ID, "owner", rec.Result().Cookies()...)
	if loc := rec.Header().Get("Location"); loc != "/integrations-store?result=error" {
		t.Fatalf("exchange without a state ended at %q, want error", loc)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("connections = %d, want none saved", n)
	}
}

// A saved connection with no recorded state is not connected and its key is
// not used; the next report records the state and connects it. Here the
// connect could not record it: text cannot hold a zero byte.
func TestIntegrationAppStoreAccess_NoRecordedStateIsNotConnected(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.access = &storeapi.Access{State: "bad\x00"}
	store.challenge = storeapi.CodeChallenge("verifier")
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	admin := appstore.Admin{UserID: owner.ID, Company: "Acme", Email: "ops@acme.example"}
	if err := svc.Finish(testutil.Ctx(), admin, "good-code", "verifier"); err == nil || !strings.Contains(err.Error(), "record Store access") {
		t.Fatalf("Finish error = %v, want the state not recorded", err)
	}
	if conn, err := q.GetAppStoreConnection(testutil.Ctx()); err != nil || conn.InstanceKey != "key-1" {
		t.Fatalf("connection key = %q, %v; want key-1 saved", conn.InstanceKey, err)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); st.Connected || st.State != "" || st.Warn ||
		st.Line != "This server is not connected to the Store." {
		t.Fatalf("no recorded state: %+v", st)
	}
	var refused *appstore.NotConnectedError
	if _, err := svc.InstanceKey(testutil.Ctx()); !errors.As(err, &refused) || refused.State != appstore.StateNotConnected {
		t.Fatalf("InstanceKey error = %v, want not connected", err)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false", ok, err)
	}

	store.access = &storeapi.Access{State: storeapi.StateActive}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); !st.Connected || st.State != storeapi.StateActive {
		t.Fatalf("after the report: %+v", st)
	}
	if key, err := svc.InstanceKey(testutil.Ctx()); err != nil || key != "key-2" {
		t.Fatalf("InstanceKey after the report = %q, %v", key, err)
	}
}

// A server given deployment credentials while it holds another instance's
// connection: not connected, its old key is not used, and the report names
// the deployment's company, until the first report connects it.
func TestIntegrationAppStoreAccess_HostedBesideAnotherInstancesConnection(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	connect(t, q, time.Now().Add(time.Hour))
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "s", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}, nil)
	if st := statusOf(t, router, owner.ID, tenant.ID); st.Connected || st.State != "" || st.Warn ||
		st.Line != "This server is not connected to the Store." {
		t.Fatalf("before the first report: %+v", st)
	}
	var refused *appstore.NotConnectedError
	if _, err := svc.InstanceKey(testutil.Ctx()); !errors.As(err, &refused) || refused.State != appstore.StateNotConnected {
		t.Fatalf("InstanceKey error = %v, want not connected", err)
	}
	if r, err := svc.ReportPreview(testutil.Ctx(), appstore.Admin{Company: "Acme"}, false, tenant.ID); err != nil || r.Company != "OpenLoc" {
		t.Fatalf("preview company = %q, %v; want the deployment's", r.Company, err)
	}

	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); !st.Connected || st.State != storeapi.StateActive {
		t.Fatalf("after the first report: %+v", st)
	}
	if key, err := svc.InstanceKey(testutil.Ctx()); err != nil || key != "key-2" {
		t.Fatalf("InstanceKey after the report = %q, %v", key, err)
	}
}

// A key past its end is "key ran out" while the store's state allows access;
// an expired or revoked state wins over it.
func TestIntegrationAppStoreAccess_KeyRanOut(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	connect(t, q, time.Now().Add(-time.Minute))
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_access_history (instance_id, state) VALUES ('iid-1', 'active')`); err != nil {
		t.Fatal(err)
	}

	st := statusOf(t, router, owner.ID, tenant.ID)
	want := "This server has not reported to the Store for 7 days, so its key ran out. Its next report connects it again."
	if st.State != appstore.StateKeyRanOut || !st.Warn || st.Line != want {
		t.Fatalf("key ran out: %+v", st)
	}
	if msg := refusedMessage(t, svc); msg != want+" "+appstore.LicenseNotice {
		t.Fatalf("key check message = %q", msg)
	}

	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_access_history (instance_id, state) VALUES ('iid-1', 'revoked')`); err != nil {
		t.Fatal(err)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); st.State != storeapi.StateRevoked {
		t.Fatalf("revoked with a key past its end: state %q, want revoked", st.State)
	}
}

// A hosted server the store refuses before its first report saved a row:
// the state is kept under the deployment's instance id.
func TestIntegrationAppStoreAccess_HostedRefusedBeforeItsRow(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}, nil)

	store.heartbeatStatus = 403
	store.access = &storeapi.Access{State: storeapi.StateRevoked}
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatalf("refused hosted report: %v, want nil", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("connections = %d, want none", n)
	}
	if got := historyStates(t, pool, "hosted-1"); len(got) != 1 || got[0] != storeapi.StateRevoked {
		t.Fatalf("history = %v, want [revoked]", got)
	}
	if st := statusOf(t, router, owner.ID, tenant.ID); st.State != storeapi.StateRevoked || !st.Warn {
		t.Fatalf("status = %+v", st)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false", ok, err)
	}
}

// A store that no longer knows the server refuses its report with
// unknown_instance: the server reads as not connected until it connects
// again, and that state is kept once.
func TestIntegrationAppStoreAccess_UnknownInstance(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	connectThroughStore(t, router, store, owner.ID, tenant.ID)

	store.heartbeatStatus, store.refuseCode, store.access = 401, storeapi.ErrUnknown, nil
	for range 2 {
		if err := svc.Heartbeat(testutil.Ctx()); err != nil {
			t.Fatalf("unknown instance: %v, want nil (not retried)", err)
		}
	}
	const line = "The Store does not know this server any more. Connect it again."
	st := statusOf(t, router, owner.ID, tenant.ID)
	if st.Connected || st.State != appstore.StateUnknownInstance || st.Line != line || !st.Warn || st.LastError != "" ||
		st.Plan != "" || st.Company != "" || st.KeyExpiresAt != nil {
		t.Fatalf("status = %+v", st)
	}
	if got := strings.Join(historyStates(t, pool, "iid-1"), ","); got != "active,unknown_instance" {
		t.Fatalf("history = %s, want one unknown_instance row", got)
	}
	_, err := svc.InstanceKey(testutil.Ctx())
	var nc *appstore.NotConnectedError
	if !errors.As(err, &nc) || nc.State != appstore.StateNotConnected {
		t.Fatalf("InstanceKey: %v, want the not-connected error", err)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false", ok, err)
	}
	svc.Announce(testutil.Ctx())
	if data, err := os.ReadFile(filepath.Join(dir, "openloc-store-status.txt")); err != nil || !strings.Contains(string(data), line) {
		t.Fatalf("status file = %q, %v; want the unknown-instance line", data, err)
	}

	store.heartbeatStatus, store.access = 200, &storeapi.Access{State: storeapi.StateActive}
	connectThroughStore(t, router, store, owner.ID, tenant.ID)
	if st := statusOf(t, router, owner.ID, tenant.ID); !st.Connected || st.State != storeapi.StateActive || st.Warn {
		t.Fatalf("after connecting again: %+v", st)
	}
}

// A hosted server the store no longer knows cannot connect again here: its
// line points at the deployment's store credentials.
func TestIntegrationAppStoreAccess_HostedUnknownInstance(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}, nil)

	store.heartbeatStatus, store.refuseCode, store.access = 401, storeapi.ErrUnknown, nil
	if err := svc.Heartbeat(testutil.Ctx()); err != nil {
		t.Fatalf("unknown hosted instance: %v, want nil", err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("connections = %d, want none", n)
	}
	if got := historyStates(t, pool, "hosted-1"); len(got) != 1 || got[0] != appstore.StateUnknownInstance {
		t.Fatalf("history = %v, want [unknown_instance]", got)
	}
	st := statusOf(t, router, owner.ID, tenant.ID)
	want := "The Store does not know this server any more. Check the Store credentials in this server's deployment."
	if !st.Managed || st.Connected || st.State != appstore.StateUnknownInstance || !st.Warn || st.Line != want {
		t.Fatalf("status = %+v", st)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || ok {
		t.Fatalf("Connected = %v, %v; want false", ok, err)
	}
}

// A hosted server before its first report is not connected yet: no state, no
// warning, though the About page counts it as connected.
func TestIntegrationAppStoreAccess_HostedBeforeFirstReport(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "s", Company: "OpenLoc", AdminEmail: "ops@openloc.example"}}, nil)
	st := statusOf(t, router, owner.ID, tenant.ID)
	if st.State != "" || st.Warn || st.Line != "This server is not connected to the Store." {
		t.Fatalf("status = %+v, want no state, no warning, the not-connected line", st)
	}
	if ok, err := svc.Connected(testutil.Ctx()); err != nil || !ok {
		t.Fatalf("Connected = %v, %v; want true", ok, err)
	}
}

// At start the state is written with the license notice and the store's
// reason to a file in the temporary folder.
func TestIntegrationAppStoreAccess_AnnounceWritesTheStatusFile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	dir := t.TempDir()
	t.Setenv("TMPDIR", dir)
	if os.TempDir() != dir {
		t.Fatalf("os.TempDir() = %q, does not follow TMPDIR %q", os.TempDir(), dir)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)
	read := func() string {
		t.Helper()
		data, err := os.ReadFile(filepath.Join(dir, "openloc-store-status.txt"))
		if err != nil {
			t.Fatal(err)
		}
		return string(data)
	}

	svc.Announce(testutil.Ctx())
	if got := read(); !strings.Contains(got, "This server is not connected to the Store. "+appstore.LicenseNotice) {
		t.Fatalf("not connected: file = %q", got)
	}

	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_access_history (instance_id, state, reason) VALUES ('iid-1', 'revoked', 'Used for other companies.')`); err != nil {
		t.Fatal(err)
	}
	svc.Announce(testutil.Ctx())
	got := read()
	for _, want := range []string{
		"This server's use of OpenLoc is not licensed. Its Store access was revoked. " + appstore.LicenseNotice,
		"Used for other companies.",
	} {
		if !strings.Contains(got, want) {
			t.Fatalf("revoked: file = %q, want it to hold %q", got, want)
		}
	}

	// A symlink planted at the status file's name is replaced, never followed.
	victim := filepath.Join(t.TempDir(), "victim.txt")
	if err := os.WriteFile(victim, []byte("keep me"), 0o644); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, "openloc-store-status.txt")
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(victim, path); err != nil {
		t.Fatal(err)
	}
	svc.Announce(testutil.Ctx())
	if data, err := os.ReadFile(victim); err != nil || string(data) != "keep me" {
		t.Fatalf("symlink target = %q, %v; want it unchanged", data, err)
	}
	if fi, err := os.Lstat(path); err != nil || !fi.Mode().IsRegular() {
		t.Fatalf("status file = %v, %v; want a regular file", fi, err)
	}
	if got := read(); !strings.Contains(got, "Used for other companies.") {
		t.Fatalf("after the symlink: file = %q", got)
	}
}

// A catalog 403 that carries the state is recorded, whatever its code. An
// expired or revoked state gets the key check's own message; any other state
// the store's message.
func TestIntegrationAppStoreAccess_CatalogRefusalWithState(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1"))

	// A state the key check does not refuse: the store's own message.
	store.mu.Lock()
	store.refuse = &storeapi.Error{Code: "some_code", Message: "Ask the store team.", Access: &storeapi.Access{State: storeapi.StateTrial}}
	store.mu.Unlock()
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.State != appstore.StateRefused || got.Data.Message != "Ask the store team." {
		t.Fatalf("catalog with a trial refusal = %+v, want refused with the store's message", got.Data)
	}
	if n, err := q.GetLatestAppStoreAccess(testutil.Ctx(), "iid-1"); err != nil || n.State != storeapi.StateTrial {
		t.Fatalf("recorded state = %+v, %v; want trial", n, err)
	}

	store.mu.Lock()
	store.refuse = &storeapi.Error{Code: "some_code", Message: "Refused.", Access: &storeapi.Access{State: storeapi.StateExpired}}
	store.mu.Unlock()

	want := "The trial or the license of this server ended. A license is needed. " + appstore.LicenseNotice
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.State != appstore.StateRefused || got.Data.Message != want {
		t.Fatalf("catalog = %+v, want refused with %q", got.Data, want)
	}
	n, err := q.GetLatestAppStoreAccess(testutil.Ctx(), "iid-1")
	if err != nil || n.State != storeapi.StateExpired {
		t.Fatalf("recorded state = %+v, %v; want expired", n, err)
	}
	if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "A license is needed.") {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}
}

// The history is append-only: the database refuses to change or remove a row.
func TestIntegrationAppStoreAccess_HistoryIsAppendOnly(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO app_store_access_history (instance_id, state) VALUES ('iid-1', 'active')`); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`UPDATE app_store_access_history SET state = 'trial'`,
		`DELETE FROM app_store_access_history`,
	} {
		if _, err := pool.Exec(ctx, stmt); err == nil || !strings.Contains(err.Error(), "append-only") {
			t.Fatalf("%s: %v, want the append-only refusal", stmt, err)
		}
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_access_history WHERE state = 'active'`); n != 1 {
		t.Fatalf("rows = %d, want the one row unchanged", n)
	}
}
