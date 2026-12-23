package cms_test

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/cms"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/pipeline"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

const (
	signInClientID = "openloc-client"
	signInCode     = "good-code"
)

// fakeSignIn is a vendor's sign-in server: it trades one code (checking the
// PKCE verifier) and rotates its refresh token on every renewal, refusing
// any but the newest.
type fakeSignIn struct {
	srv *httptest.Server

	mu        sync.Mutex
	account   string // instance_url
	challenge string // of the sign-in in progress
	refresh   string // the only refresh token accepted now
	issued    int
	renewals  int
	revoked   bool
	access    string // the access token it gives, "" for goodToken
	// onRenewal, when set, runs at the start of every renewal request,
	// before the server takes the token.
	onRenewal func()
}

func newFakeSignIn(t *testing.T, account string) *fakeSignIn {
	s := &fakeSignIn{account: account}
	s.srv = httptest.NewTLSServer(http.HandlerFunc(s.serve))
	t.Cleanup(s.srv.Close)
	return s
}

func (s *fakeSignIn) serve(w http.ResponseWriter, r *http.Request) {
	s.mu.Lock()
	hook := s.onRenewal
	s.mu.Unlock()
	if hook != nil && r.PostFormValue("grant_type") == "refresh_token" {
		hook()
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	refuse := func(code string) {
		w.WriteHeader(http.StatusBadRequest)
		fmt.Fprintf(w, `{"error":%q}`, code)
	}
	if r.URL.Path != "/token" || r.ParseForm() != nil || r.PostForm.Get("client_id") != signInClientID {
		refuse("invalid_client")
		return
	}
	switch r.PostForm.Get("grant_type") {
	case "authorization_code":
		sum := sha256.Sum256([]byte(r.PostForm.Get("code_verifier")))
		if r.PostForm.Get("code") != signInCode || base64.RawURLEncoding.EncodeToString(sum[:]) != s.challenge {
			refuse("invalid_grant")
			return
		}
		s.revoked = false
	case "refresh_token":
		if s.revoked || r.PostForm.Get("refresh_token") != s.refresh {
			refuse("invalid_grant")
			return
		}
		s.renewals++
	default:
		refuse("unsupported_grant_type")
		return
	}
	s.issued++
	s.refresh = fmt.Sprintf("refresh-%d", s.issued)
	writeJSON(w, map[string]any{"access_token": cmp.Or(s.access, goodToken), "refresh_token": s.refresh, "instance_url": s.account})
}

func (s *fakeSignIn) state() (refresh string, renewals int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.refresh, s.renewals
}

func (s *fakeSignIn) setOnRenewal(hook func()) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.onRenewal = hook
}

func (s *fakeSignIn) setAccess(token string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.access = token
}

func (s *fakeSignIn) revoke() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.revoked = true
}

// signInFixture is a fixture whose connector offers signing in and came from
// the Store.
type signInFixture struct {
	*fixture
	login *fakeSignIn
}

func newSignInFixture(t *testing.T, name string) *signInFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	f := &signInFixture{fixture: newFixture(t, pool, q, name)}
	f.login = newFakeSignIn(t, f.cms.srv.URL)
	u, err := url.Parse(f.login.srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	zip := exttest.ConnectorZipWith(t, func(m map[string]any) {
		var settings []any
		for _, s := range m["settings"].([]any) {
			if s.(map[string]any)["key"] != "license_key" {
				settings = append(settings, s)
			}
		}
		m["settings"] = settings
		m["allowed_hosts"] = []string{"{settings.base_url}", u.Host}
		m["sign_in"] = map[string]any{
			"authorize_path": "/authorize", "token_path": "/token", "scope": "api refresh_token",
			"logins": []any{map[string]string{"label": "Production", "url": f.login.srv.URL}}, "base_url_field": "instance_url",
		}
	})
	if _, err := f.extensions(t).Install(context.Background(), f.tenantID, nil, zip, extension.Details{}); err != nil {
		t.Fatalf("install the connector with sign-in: %v", err)
	}
	f.exec(t, `UPDATE extensions SET store_signed = true, store_signed_sha256 = sha256 WHERE tenant_id = $1`, f.tenantID)
	f.svc = f.signInService(t)
	return f
}

func (f *signInFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
}

func (f *signInFixture) encryptor(t *testing.T) *secrets.Encryptor {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	return enc
}

func (f *signInFixture) extensions(t *testing.T) *extension.Service {
	rt := extension.NewRuntime(f.cms.srv.Client(), f.calls).WithStoreGate(func(context.Context, int64) error { return nil })
	return extension.NewService(f.q, f.store, f.encryptor(t), rt)
}

// signInService is a new process's service: it has no access token cached.
func (f *signInFixture) signInService(t *testing.T) *cms.Service {
	t.Helper()
	files := file.NewWiredHandler(f.q, f.pool, f.store, nil, f.notify)
	files.SetPlanLimits(f.limits)
	return cms.New(cms.Deps{
		Queries: f.q, Pool: f.pool, Encryptor: f.encryptor(t), Extensions: f.extensions(t), Limits: f.limits,
		Files: files, Export: pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), f.store),
		BaseURL: "https://app.example.com", SignInClients: map[string]string{apptest.MockConnectorID: signInClientID},
		Relay: auth.NewOAuthRelay("https://app.example.com", "", ""),
	})
}

func (f *signInFixture) draft(name string) cms.ConnectionInput {
	return cms.ConnectionInput{
		Name: name, Config: map[string]string{"space": "site"}, TemplateID: f.templateID,
		SourceLanguage: "en", TargetLanguages: []string{"fr"},
	}
}

// start starts a sign-in as the owner and plays the browser's part: the
// vendor learns the challenge, and the state to send back is returned.
func (f *signInFixture) start(t *testing.T, in cms.SignInStart) string {
	t.Helper()
	if in.ConnectionID == 0 && in.Login == "" {
		in.Login = f.login.srv.URL
	}
	raw, err := f.svc.StartSignIn(context.Background(), f.tenantID, f.owner.ID, in)
	if err != nil {
		t.Fatalf("start sign-in: %v", err)
	}
	u, err := url.Parse(raw)
	if err != nil {
		t.Fatal(err)
	}
	q := u.Query()
	for k, want := range map[string]string{
		"client_id": signInClientID, "response_type": "code", "code_challenge_method": "S256",
		"scope": "api refresh_token", "redirect_uri": "https://app.example.com" + cms.SignInCallbackPath,
	} {
		if q.Get(k) != want {
			t.Errorf("sign-in address: %s = %q, want %q", k, q.Get(k), want)
		}
	}
	if !strings.HasPrefix(raw, f.login.srv.URL+"/authorize?") {
		t.Errorf("sign-in address %s is not the picked login's", raw)
	}
	f.login.mu.Lock()
	f.login.challenge = q.Get("code_challenge")
	f.login.mu.Unlock()
	return q.Get("state")
}

func (f *signInFixture) signIn(t *testing.T, name string) db.CmsConnection {
	t.Helper()
	state := f.start(t, cms.SignInStart{ExtID: apptest.MockConnectorID, Draft: f.draft(name)})
	c, err := f.svc.FinishSignIn(context.Background(), f.tenantID, f.owner.ID, state, signInCode)
	if err != nil {
		t.Fatalf("finish sign-in: %v", err)
	}
	return c
}

func (f *signInFixture) savedRefresh(t *testing.T, id int64) string {
	t.Helper()
	c, err := f.svc.Get(context.Background(), f.tenantID, id)
	if err != nil {
		t.Fatal(err)
	}
	tok, err := f.encryptor(t).Decrypt(c.TokenEncrypted)
	if err != nil {
		t.Fatal(err)
	}
	return tok
}

func wantRefusal(t *testing.T, err error, want string) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("error = %v, want %q", err, want)
	}
}

// Signing in makes the connection: the account's address and the refresh
// token come from the vendor. A process with no access token renews one, and
// saves the rotated refresh token.
func TestIntegrationCMSSignIn(t *testing.T) {
	f := newSignInFixture(t, "signin")
	ctx := context.Background()
	if o := f.offer(t); o == nil || len(o.Logins) != 1 || o.Logins[0].URL != f.login.srv.URL {
		t.Errorf("sign-in offer = %+v", o)
	}
	c := f.signIn(t, "Site")
	if c.AuthKind != "sign_in" || c.BaseUrl != f.cms.srv.URL || c.KeyLast4 != "" {
		t.Errorf("connection = kind %q, address %q, last4 %q", c.AuthKind, c.BaseUrl, c.KeyLast4)
	}
	if got := f.savedRefresh(t, c.ID); got != "refresh-1" {
		t.Errorf("saved token = %q, want the refresh token", got)
	}

	f.svc = f.signInService(t)
	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); err != nil {
		t.Fatalf("sync in a new process: %v", err)
	}
	if got, err := f.svc.Get(ctx, f.tenantID, c.ID); err != nil || got.LastError != "" {
		t.Errorf("sync in a new process: error %q (%v)", got.LastError, err)
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != 1 || got != now {
		t.Errorf("after %d renewals the saved token is %q, want 1 and %q", renewals, got, now)
	}
}

// A state works once, for the person who started it, and not after it
// expired.
func TestIntegrationCMSSignInState(t *testing.T) {
	f := newSignInFixture(t, "signinstate")
	ctx := context.Background()
	const gone = "expired or was already used"
	in := cms.SignInStart{ExtID: apptest.MockConnectorID, Draft: f.draft("Site")}

	state := f.start(t, in)
	other := testutil.SeedUserWithRole(t, f.q, f.tenantID, "admin@signinstate.test", "pass", "admin")
	_, err := f.svc.FinishSignIn(ctx, f.tenantID, other.ID, state, signInCode)
	wantRefusal(t, err, gone)
	otherOrg := testutil.SeedTenant(t, f.q, "signinother")
	_, err = f.svc.FinishSignIn(ctx, otherOrg.ID, f.owner.ID, state, signInCode)
	wantRefusal(t, err, gone)
	if _, err := f.svc.FinishSignIn(ctx, f.tenantID, f.owner.ID, state, signInCode); err != nil {
		t.Fatalf("the person who started it: %v", err)
	}
	_, err = f.svc.FinishSignIn(ctx, f.tenantID, f.owner.ID, state, signInCode)
	wantRefusal(t, err, gone)

	state = f.start(t, cms.SignInStart{ExtID: apptest.MockConnectorID, Draft: f.draft("Late")})
	f.exec(t, `UPDATE cms_sign_in_states SET expires_at = now() - interval '1 second'`)
	_, err = f.svc.FinishSignIn(ctx, f.tenantID, f.owner.ID, state, signInCode)
	wantRefusal(t, err, gone)
}

// An uploaded zip never gets the operator's client id, whatever its id says.
func TestIntegrationCMSSignInNotForUploads(t *testing.T) {
	f := newSignInFixture(t, "signinupload")
	f.exec(t, `UPDATE extensions SET store_signed = false WHERE tenant_id = $1`, f.tenantID)
	_, err := f.svc.StartSignIn(context.Background(), f.tenantID, f.owner.ID,
		cms.SignInStart{ExtID: apptest.MockConnectorID, Login: f.login.srv.URL, Draft: f.draft("Site")})
	wantRefusal(t, err, "has no sign-in on this server")
	if o := f.offer(t); o != nil {
		t.Errorf("the form offers signing in: %+v", o)
	}
}

// However the caller writes the login, the connection keeps it as the manifest
// does: renewals take turns per saved login.
func TestIntegrationCMSSignInKeepsTheManifestsLogin(t *testing.T) {
	f := newSignInFixture(t, "signinlogin")
	state := f.start(t, cms.SignInStart{ExtID: apptest.MockConnectorID, Login: f.login.srv.URL + "/", Draft: f.draft("Site")})
	c, err := f.svc.FinishSignIn(context.Background(), f.tenantID, f.owner.ID, state, signInCode)
	if err != nil || c.SignInLogin != f.login.srv.URL {
		t.Errorf("saved login = %q (%v), want %q", c.SignInLogin, err, f.login.srv.URL)
	}
}

// offer is what the connection form is told about signing in.
func (f *signInFixture) offer(t *testing.T) *cms.SignInOffer {
	t.Helper()
	list, err := f.svc.Connectors(context.Background(), f.tenantID)
	if err != nil || len(list) != 1 {
		t.Fatalf("connectors: %d, %v", len(list), err)
	}
	return f.svc.SignInOffer(list[0])
}

// Two processes renewing at once must not both spend one refresh token: the
// second would be refused and the sign-in lost. The first renewal is held at
// the vendor until the others wait for the connection's row.
func TestIntegrationCMSSignInParallelRenewals(t *testing.T) {
	f := newSignInFixture(t, "signinrace")
	c := f.signIn(t, "Site")
	const n = 3
	services := make([]*cms.Service, n)
	for i := range services {
		services[i] = f.signInService(t)
	}
	var once sync.Once
	f.login.setOnRenewal(func() {
		once.Do(func() {
			if !f.waitForLockWaiters(t, n-1) {
				t.Error("the other renewals never waited for the first one")
			}
		})
	})
	errs := make([]error, n)
	var wg sync.WaitGroup
	for i, svc := range services {
		wg.Add(1)
		go func() {
			defer wg.Done()
			errs[i] = svc.RenewSignIn(context.Background(), f.tenantID, c.ID)
		}()
	}
	wg.Wait()
	for i, err := range errs {
		if err != nil {
			t.Errorf("renewal %d: %v", i, err)
		}
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != n || got != now {
		t.Errorf("%d renewals, saved %q; want %d and %q", renewals, got, n, now)
	}
}

// waitForLockWaiters waits until n queries of the test database wait for a
// lock.
func (f *signInFixture) waitForLockWaiters(t *testing.T, n int) bool {
	t.Helper()
	for range 200 {
		if testutil.LockWaiters(t, f.pool) >= n {
			return true
		}
		time.Sleep(25 * time.Millisecond)
	}
	return false
}

// One process renews one connection of a sign-in server at a time: the next
// one waits, and asks the server nothing meanwhile.
func TestIntegrationCMSSignInRenewalsWaitTheirTurn(t *testing.T) {
	f := newSignInFixture(t, "signinturns")
	waiting := f.signIn(t, "Waiting")
	first := f.signIn(t, "First") // the fake accepts only the newest refresh token
	asked, release := make(chan struct{}, 2), make(chan struct{})
	f.login.setOnRenewal(func() {
		asked <- struct{}{}
		<-release
	})
	done := make(chan error, 1)
	go func() { done <- f.svc.RenewSignIn(context.Background(), f.tenantID, first.ID) }()
	<-asked
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	err := f.svc.RenewSignIn(ctx, f.tenantID, waiting.ID)
	wantRefusal(t, err, "wait to renew")
	if len(asked) != 0 {
		t.Error("the second renewal asked the sign-in server during the first")
	}
	close(release)
	if err := <-done; err != nil {
		t.Errorf("first renewal: %v", err)
	}
}

// One process renews at most two connections at a time, whatever their sign-in
// servers: each renewal holds a database connection.
func TestIntegrationCMSSignInRenewalsStayWithinTheTotal(t *testing.T) {
	f := newSignInFixture(t, "signintotal")
	var ids []int64
	for i := range 3 {
		c := f.signIn(t, fmt.Sprintf("Site %d", i))
		// Turns go by the saved login, so another spelling counts as another server.
		f.exec(t, `UPDATE cms_connections SET sign_in_login = sign_in_login || repeat('/', $2) WHERE id = $1`, c.ID, i)
		ids = append(ids, c.ID)
	}
	var requests atomic.Int32
	asked, release := make(chan struct{}, 2), make(chan struct{})
	f.login.setOnRenewal(func() {
		if requests.Add(1) <= 2 {
			asked <- struct{}{}
			<-release
		}
	})
	var held sync.WaitGroup
	for _, id := range ids[:2] {
		held.Go(func() {
			// The fake refuses all but its newest refresh token; only the wait counts here.
			if err := f.svc.RenewSignIn(context.Background(), f.tenantID, id); err != nil {
				t.Logf("held renewal: %v", err)
			}
		})
	}
	defer held.Wait()
	defer close(release)
	for range 2 {
		select {
		case <-asked:
		case <-time.After(10 * time.Second):
			t.Fatal("two renewals at two sign-in servers did not run at once")
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 300*time.Millisecond)
	defer cancel()
	wantRefusal(t, f.svc.RenewSignIn(ctx, f.tenantID, ids[2]), "wait to renew")
	if n := requests.Load(); n != 2 {
		t.Errorf("%d renewal requests, want the two that are held", n)
	}
}

// Somebody signs in again while a renewal with the old refresh token is being
// refused: the new sign-in stands and is not marked lost.
func TestIntegrationCMSSignInAgainDuringRefusal(t *testing.T) {
	f := newSignInFixture(t, "signinovertake")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	state := f.start(t, cms.SignInStart{ConnectionID: c.ID})
	f.login.revoke()
	finished := make(chan error, 1)
	f.login.setOnRenewal(func() {
		go func() {
			_, err := f.svc.FinishSignIn(ctx, f.tenantID, f.owner.ID, state, signInCode)
			finished <- err
		}()
		if !f.waitForLockWaiters(t, 1) {
			t.Error("the new sign-in never waited for the renewal")
		}
	})
	wantRefusal(t, f.signInService(t).RenewSignIn(ctx, f.tenantID, c.ID), "Sign in again")
	if err := <-finished; err != nil {
		t.Fatalf("sign in again: %v", err)
	}
	now, _ := f.login.state()
	got, err := f.svc.Get(ctx, f.tenantID, c.ID)
	if err != nil || got.SignInLostAt.Valid || f.savedRefresh(t, c.ID) != now {
		t.Errorf("after signing in again: lost %v, saved %q, want %q (%v)", got.SignInLostAt.Valid, f.savedRefresh(t, c.ID), now, err)
	}
}

// An access token the content system stops accepting is renewed within the
// sync, which then succeeds.
func TestIntegrationCMSSignInRefusedAccessToken(t *testing.T) {
	f := newSignInFixture(t, "signinrefused")
	ctx := context.Background()
	f.login.setAccess("access-1")
	f.cms.setAccepts("access-1")
	c := f.signIn(t, "Site")
	f.login.setAccess("access-2")
	f.cms.setAccepts("access-2")
	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := f.svc.Get(ctx, f.tenantID, c.ID); err != nil || got.LastError != "" {
		t.Errorf("sync with a refused access token: error %q (%v)", got.LastError, err)
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != 1 || got != now {
		t.Errorf("%d renewals, saved %q; want 1 and %q", renewals, got, now)
	}
}

// A caller that goes away while the vendor answers a renewal does not lose
// the new refresh token: the old one no longer works.
func TestIntegrationCMSSignInRenewalOutlivesItsCaller(t *testing.T) {
	f := newSignInFixture(t, "signincancel")
	c := f.signIn(t, "Site")
	ctx, cancel := context.WithCancel(context.Background())
	f.login.setOnRenewal(cancel)
	if err := f.signInService(t).RenewSignIn(ctx, f.tenantID, c.ID); err != nil {
		t.Errorf("renewal with a caller that left: %v", err)
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != 1 || got != now {
		t.Errorf("%d renewals, saved %q; want 1 and %q", renewals, got, now)
	}
}

// Translations refused while the sign-in was lost are sent once somebody
// signs in again.
func TestIntegrationCMSSignInAgainRetriesDeliveries(t *testing.T) {
	f := newSignInFixture(t, "signindeliver")
	f.cms.set("a", jsonItem("en/app.json", "v1", "App"))
	c := f.signIn(t, "Site")
	if _, err := f.svc.Sync(context.Background(), f.tenantID, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	var frJob int64
	if err := f.pool.QueryRow(context.Background(), `SELECT id FROM jobs WHERE target_language = 'fr'`).Scan(&frJob); err != nil {
		t.Fatalf("find the job of the sync: %v", err)
	}
	f.login.revoke()
	f.svc = f.signInService(t)
	f.setJobStatus(t, frJob, "completed")
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "failed" {
		t.Fatalf("delivery with a lost sign-in = %q, want failed", status)
	}

	state := f.start(t, cms.SignInStart{ConnectionID: c.ID})
	if _, err := f.svc.FinishSignIn(context.Background(), f.tenantID, f.owner.ID, state, signInCode); err != nil {
		t.Fatalf("sign in again: %v", err)
	}
	f.sweep(t)
	if status, _ := f.deliveryStatus(t, frJob); status != "delivered" || len(f.cms.pushed()) != 1 {
		t.Errorf("delivery after signing in again = %q with %d pushes, want delivered once", status, len(f.cms.pushed()))
	}
}

// Another organization's connection cannot be signed in again: it is not
// found, and no sign-in is started.
func TestIntegrationCMSSignInOtherOrganization(t *testing.T) {
	f := newSignInFixture(t, "signinmine")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	other := testutil.SeedTenant(t, f.q, "signintheirs")
	stranger := testutil.SeedUserWithRole(t, f.q, other.ID, "owner@signintheirs.test", "pass", "owner")
	if _, err := f.svc.StartSignIn(ctx, other.ID, stranger.ID, cms.SignInStart{ConnectionID: c.ID}); !errors.Is(err, cms.ErrNotFound) {
		t.Errorf("start on another organization's connection: %v, want not found", err)
	}
	var started int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM cms_sign_in_states`).Scan(&started); err != nil || started != 0 {
		t.Errorf("%d sign-ins started (%v), want none", started, err)
	}
}

// Removing a connection removes its saved secrets.
func TestIntegrationCMSRemovedConnectionKeepsNoSecrets(t *testing.T) {
	f := newSignInFixture(t, "signinremoved")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	f.exec(t, `UPDATE cms_connections SET license_key_encrypted = 'sealed' WHERE id = $1`, c.ID)
	if err := f.svc.Delete(ctx, f.tenantID, c.ID); err != nil {
		t.Fatal(err)
	}
	var token string
	var license *string
	if err := f.pool.QueryRow(ctx, `SELECT token_encrypted, license_key_encrypted FROM cms_connections WHERE id = $1`, c.ID).Scan(&token, &license); err != nil {
		t.Fatal(err)
	}
	if token != "" || license != nil {
		t.Errorf("a removed connection keeps its token (%t) or license key (%t)", token != "", license != nil)
	}
}

// With a key, a connector that also offers signing in still needs the
// address only the admin knows.
func TestIntegrationCMSSignInConnectorNeedsAddressWithKey(t *testing.T) {
	f := newSignInFixture(t, "signinaddress")
	in := f.draft("Site")
	in.ExtID, in.Token = apptest.MockConnectorID, goodToken
	_, err := f.svc.Create(context.Background(), f.tenantID, f.owner.ID, in)
	var ie *cms.InputError
	if !errors.As(err, &ie) || ie.Field != "base_url" {
		t.Errorf("a key connection with no address: %v, want an error on the address", err)
	}
	rec := f.do(t, http.MethodGet, "/api/integrations/connectors", nil, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	list := testutil.DecodeData[[]struct {
		NeedsBaseURL bool `json:"needs_base_url"`
	}](t, rec)
	if len(list) != 1 || !list[0].NeedsBaseURL {
		t.Errorf("connectors = %+v, want one that needs the address", list)
	}
}

// A revoked sign-in is shown on the connection and stops its syncs; signing
// in again on the same connection brings it back.
func TestIntegrationCMSSignInLostAndAgain(t *testing.T) {
	f := newSignInFixture(t, "signinlost")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	f.login.revoke()
	f.svc = f.signInService(t)
	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); err != nil {
		t.Fatal(err)
	}
	if got, err := f.svc.Get(ctx, f.tenantID, c.ID); err != nil || !got.SignInLostAt.Valid || !strings.Contains(got.LastError, "Sign in again") {
		t.Fatalf("connection after a revoked sign-in: lost %v, error %q (%v)", got.SignInLostAt.Valid, got.LastError, err)
	}

	state := f.start(t, cms.SignInStart{ConnectionID: c.ID})
	again, err := f.svc.FinishSignIn(ctx, f.tenantID, f.owner.ID, state, signInCode)
	if err != nil {
		t.Fatalf("sign in again: %v", err)
	}
	if again.ID != c.ID || again.SignInLostAt.Valid || again.LastError != "" {
		t.Errorf("signed in again: id %d (want %d), lost %v, error %q", again.ID, c.ID, again.SignInLostAt.Valid, again.LastError)
	}
	if _, err := f.svc.Sync(ctx, f.tenantID, c.ID, nil); err != nil {
		t.Errorf("sync after signing in again: %v", err)
	}
	if got, err := f.svc.Get(ctx, f.tenantID, c.ID); err != nil || got.LastError != "" {
		t.Errorf("sync after signing in again: error %q (%v)", got.LastError, err)
	}
}

// The daily keep-alive renews a sign-in left idle, leaves a fresh one alone,
// and drops sign-ins nobody finished.
func TestIntegrationCMSSignInKeepAlive(t *testing.T) {
	f := newSignInFixture(t, "signinidle")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	f.start(t, cms.SignInStart{ExtID: apptest.MockConnectorID, Draft: f.draft("Unfinished")})
	f.exec(t, `UPDATE cms_sign_in_states SET expires_at = now() - interval '1 minute'`)
	if err := f.svc.KeepSignInsAlive(ctx); err != nil {
		t.Fatal(err)
	}
	if _, renewals := f.login.state(); renewals != 0 {
		t.Errorf("a fresh sign-in was renewed %d times", renewals)
	}
	var left int
	if err := f.pool.QueryRow(ctx, `SELECT count(*) FROM cms_sign_in_states`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d unfinished sign-ins left (%v)", left, err)
	}
	f.exec(t, `UPDATE cms_connections SET token_renewed_at = now() - interval '8 days' WHERE id = $1`, c.ID)
	if err := f.svc.KeepSignInsAlive(ctx); err != nil {
		t.Fatal(err)
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != 1 || got != now {
		t.Errorf("idle sign-in: %d renewals, saved %q; want 1 and %q", renewals, got, now)
	}
}

// A sign-in that cannot be renewed fails the run, so it is tried again and
// reported, and does not keep the ones after it from being renewed.
func TestIntegrationCMSSignInKeepAliveGoesOn(t *testing.T) {
	f := newSignInFixture(t, "signinpages")
	defer cms.SetKeepAlivePage(1)()
	broken := f.signIn(t, "Broken")
	c := f.signIn(t, "Site")
	f.exec(t, `UPDATE cms_connections SET token_renewed_at = now() - interval '8 days'`)
	f.exec(t, `UPDATE cms_connections SET token_encrypted = 'not-a-sealed-token' WHERE id = $1`, broken.ID)
	if err := f.svc.KeepSignInsAlive(context.Background()); err == nil {
		t.Error("a run that could not renew a sign-in reported no error")
	}
	now, renewals := f.login.state()
	if got := f.savedRefresh(t, c.ID); renewals != 1 || got != now {
		t.Errorf("the sign-in after a broken one: %d renewals, saved %q; want 1 and %q", renewals, got, now)
	}
}

// Editing a signed-in connection keeps the sign-in; saving a secret makes it
// a key connection.
func TestIntegrationCMSSignInEdit(t *testing.T) {
	f := newSignInFixture(t, "signinedit")
	ctx := context.Background()
	c := f.signIn(t, "Site")
	in := f.draft("Renamed")
	got, err := f.svc.Update(ctx, f.tenantID, f.owner.ID, c.ID, in)
	if err != nil {
		t.Fatalf("edit: %v", err)
	}
	if got.Name != "Renamed" || got.AuthKind != "sign_in" || got.BaseUrl != c.BaseUrl || f.savedRefresh(t, c.ID) != "refresh-1" {
		t.Errorf("after an edit: name %q, kind %q, address %q", got.Name, got.AuthKind, got.BaseUrl)
	}
	in.Token, in.BaseURL = goodToken, f.cms.srv.URL
	if got, err = f.svc.Update(ctx, f.tenantID, f.owner.ID, c.ID, in); err != nil {
		t.Fatalf("save a secret: %v", err)
	}
	if got.AuthKind != "key" || got.SignInLogin != "" {
		t.Errorf("after saving a secret: kind %q, login %q", got.AuthKind, got.SignInLogin)
	}
}

// Only owners and admins sign in; the callback is public, sends the browser
// to the app's page with the OAuth parameters alone, and forwards nowhere
// unknown.
func TestIntegrationCMSSignInRoutes(t *testing.T) {
	f := newSignInFixture(t, "signinroutes")
	for _, path := range []string{"/api/integrations/sign-in", "/api/integrations/sign-in/finish"} {
		rec := f.do(t, http.MethodPost, path, map[string]string{"state": "s", "code": "c"}, f.pm, "project_manager")
		testutil.AssertStatus(t, rec, http.StatusForbidden)
	}
	for query, want := range map[string]string{
		"code=c&state=s&next=evil":              cms.SignInPage + "?code=c&state=s",
		"error=access_denied&state=s":           cms.SignInPage + "?error=access_denied&state=s",
		"code=c&state=h%3Devil.example.com%7Cs": cms.SignInPage + "?error=invalid_state",
	} {
		rec := httptest.NewRecorder()
		f.router.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, cms.SignInCallbackPath+"?"+query, nil))
		if rec.Code != http.StatusSeeOther || rec.Header().Get("Location") != want {
			t.Errorf("callback %s: %d to %q, want 303 to %q", query, rec.Code, rec.Header().Get("Location"), want)
		}
	}
}
