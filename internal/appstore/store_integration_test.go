package appstore_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

const instanceKey = "instance-key-1"

func seedKey(b byte) ed25519.PrivateKey {
	return ed25519.NewKeyFromSeed(bytes.Repeat([]byte{b}, ed25519.SeedSize))
}

// catalogStore serves the catalog and downloads like the store: the
// instance key in the Authorization header, the zips of approved versions.
type catalogStore struct {
	mu           sync.Mutex
	apps         []storeapi.CatalogApp
	zips         map[string][]byte // "<id>/<version>"
	refuse       *storeapi.Error   // answer every call with 403
	catalogCalls int
	srv          *httptest.Server
}

func newCatalogStore(t *testing.T) *catalogStore {
	s := &catalogStore{zips: map[string][]byte{}}
	s.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		if s.refuse != nil {
			w.WriteHeader(http.StatusForbidden)
			_ = json.NewEncoder(w).Encode(s.refuse)
			return
		}
		if r.Header.Get("Authorization") != "Bearer "+instanceKey {
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(storeapi.Error{Code: storeapi.ErrKeyInvalid, Message: "The instance key is not valid."})
			return
		}
		if r.URL.Path == storeapi.PathCatalog {
			s.catalogCalls++
			_ = json.NewEncoder(w).Encode(storeapi.Catalog{Apps: s.apps})
			return
		}
		for _, a := range s.apps {
			for k, zip := range s.zips {
				id, version, _ := strings.Cut(k, "/")
				if id == a.ID && r.URL.Path == storeapi.DownloadPath(id, version) {
					_, _ = w.Write(zip)
					return
				}
			}
		}
		w.WriteHeader(http.StatusNotFound)
		_ = json.NewEncoder(w).Encode(storeapi.Error{Code: "not_found", Message: "No such version."})
	}))
	t.Cleanup(s.srv.Close)
	return s
}

// publish lists the mock extension at version with zip.
func (s *catalogStore) publish(version, tier string, zip []byte) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.apps = []storeapi.CatalogApp{{ID: apptest.MockExtensionID, Name: "Mock QE", Tier: tier,
		Capabilities: []string{"qe", "ape"}, Version: version, UpdatedAt: time.Now()}}
	s.zips[apptest.MockExtensionID+"/"+version] = zip
}

// connect gives the server a connection the store said is active.
func connect(t *testing.T, q db.Querier, expires time.Time) {
	t.Helper()
	if err := q.RecordAppStoreAccess(context.Background(), db.RecordAppStoreAccessParams{InstanceID: "iid-1", State: storeapi.StateActive}); err != nil {
		t.Fatal(err)
	}
	if err := q.SaveAppStoreConnection(context.Background(), db.SaveAppStoreConnectionParams{
		InstanceID: "iid-1", SecretEncrypted: "x", Plan: storeapi.PlanOwnContent, InstanceKey: instanceKey,
		KeyExpiresAt: pgtype.Timestamptz{Time: expires, Valid: true}, Company: "Acme", AdminEmail: "ops@acme.example",
	}); err != nil {
		t.Fatal(err)
	}
}

type catalogBody struct {
	Data struct {
		State        string `json:"state"`
		Message      string `json:"message"`
		DeveloperURL string `json:"developer_url"`
		StoreURL     string `json:"store_url"`
		SDKLevel     int    `json:"sdk_level"`
		Apps         []struct {
			ID                string `json:"id"`
			Version           string `json:"version"`
			Tier              string `json:"tier"`
			SourceReviewed    bool   `json:"source_reviewed"`
			InstalledVersion  string `json:"installed_version"`
			UpdateAvailable   bool   `json:"update_available"`
			NeedsNewerOpenLoc bool   `json:"needs_newer_openloc"`
			StorePageURL      string `json:"store_page_url"`
		} `json:"apps"`
	} `json:"data"`
}

func getCatalog(t *testing.T, router http.Handler, userID, tenantID int64, role string) catalogBody {
	t.Helper()
	rec := testutil.DoRequestWithRole(t, router, "GET", "/api/app-store/catalog", nil, userID, tenantID, role)
	testutil.AssertStatus(t, rec, http.StatusOK)
	var out catalogBody
	testutil.DecodeJSON(t, rec, &out)
	return out
}

func install(t *testing.T, router http.Handler, userID, tenantID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	return testutil.DoRequestWithRole(t, router, "POST", "/api/app-store/apps/"+apptest.MockExtensionID+"/install", nil, userID, tenantID, role)
}

// storeRouter is a router whose catalog is cached for ttl.
func storeRouter(t *testing.T, store *catalogStore, ttl time.Duration) (http.Handler, db.Querier, func()) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	router := apptest.NewTestRouterWithAppStoreExtensions(t, pool, file.NewMemoryStore(),
		appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, CatalogTTL: ttl},
		map[string]ed25519.PublicKey{"store1": seedKey(2).Public().(ed25519.PublicKey)})
	return router, q, cleanup
}

// Browsing is for managers and up, installing for owners and admins; what
// is installed is per organization.
func TestIntegrationAppStoreTab_GatesAndTenants(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1"))
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")
	other := testutil.SeedTenant(t, q, "Other")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@other.example", "pw", "owner")
	member := map[string]int64{"owner": owner.ID}
	for _, role := range []string{"admin", "project_manager", "linguist"} {
		member[role] = testutil.SeedUserWithRole(t, q, acme.ID, role+"@acme.example", "pw", role).ID
	}

	if rec := testutil.DoRequestWithRole(t, router, "GET", "/api/app-store/catalog", nil, member["linguist"], acme.ID, "linguist"); rec.Code != http.StatusForbidden {
		t.Fatalf("linguist catalog: %d, want 403", rec.Code)
	}
	got := getCatalog(t, router, member["project_manager"], acme.ID, "project_manager")
	if got.Data.State != appstore.StateConnected || len(got.Data.Apps) != 1 {
		t.Fatalf("manager catalog: %+v", got)
	}
	// Each listing links to its public page on the Store, where its full text is.
	if want := store.srv.URL + storeapi.ListingPath(apptest.MockExtensionID); got.Data.Apps[0].StorePageURL != want {
		t.Fatalf("store_page_url %q, want %q", got.Data.Apps[0].StorePageURL, want)
	}
	for _, role := range []string{"project_manager", "linguist"} {
		if rec := install(t, router, member[role], acme.ID, role); rec.Code != http.StatusForbidden {
			t.Fatalf("%s install: %d, want 403", role, rec.Code)
		}
	}
	if rec := install(t, router, member["admin"], acme.ID, "admin"); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"tier":"verified"`) {
		t.Fatalf("admin install: %d %s", rec.Code, rec.Body)
	}
	if got := getCatalog(t, router, owner.ID, acme.ID, "owner"); got.Data.Apps[0].InstalledVersion != "1.0.0" || got.Data.Apps[0].UpdateAvailable {
		t.Fatalf("installing organization: %+v", got.Data.Apps)
	}
	if got := getCatalog(t, router, otherOwner.ID, other.ID, "owner"); got.Data.Apps[0].InstalledVersion != "" {
		t.Fatalf("another organization sees the install: %+v", got.Data.Apps)
	}
}

// An install runs the upload's checks: a verified-only policy refuses a zip
// with an old community statement, which is custom; a newer store version
// shows as an update and installs over the old one; a zip that is not the
// listed version is never installed.
func TestIntegrationAppStoreTab_InstallAndUpdate(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	dev, mp := seedKey(1), seedKey(2)

	if _, err := q.UpsertExtensionPolicy(context.Background(), db.UpsertExtensionPolicyParams{
		TenantID: tenant.ID, AllowedTiers: []string{extsign.TierVerified},
	}); err != nil {
		t.Fatal(err)
	}
	store.publish("0.9.0", "community", exttest.SignedZip(t, "0.9.0", dev, mp, extsign.Statement{Tier: "community"}, "store1"))
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.Apps[0].Tier != extsign.TierSideloaded {
		t.Fatalf("a community listing reads as %q, want sideloaded", got.Data.Apps[0].Tier)
	}
	rec := install(t, router, owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "does not allow custom integrations") {
		t.Fatalf("community under a verified-only policy: %d %s", rec.Code, rec.Body)
	}

	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{}, "store1"))
	if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != http.StatusCreated {
		t.Fatalf("verified install: %d %s", rec.Code, rec.Body)
	}

	store.publish("1.1.0", extsign.TierVerified, exttest.SignedZip(t, "1.1.0", dev, mp, extsign.Statement{}, "store1"))
	got := getCatalog(t, router, owner.ID, tenant.ID, "owner")
	if a := got.Data.Apps[0]; a.InstalledVersion != "1.0.0" || a.Version != "1.1.0" || !a.UpdateAvailable {
		t.Fatalf("update available: %+v", a)
	}
	if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"version":"1.1.0"`) {
		t.Fatalf("update: %d %s", rec.Code, rec.Body)
	}

	// The store lists 1.2.0 but serves the 1.1.0 zip under that path.
	store.publish("1.2.0", extsign.TierVerified, exttest.SignedZip(t, "1.1.0", dev, mp, extsign.Statement{}, "store1"))
	if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != http.StatusBadGateway {
		t.Fatalf("mismatched zip: %d %s", rec.Code, rec.Body)
	}
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.Apps[0].InstalledVersion != "1.1.0" {
		t.Fatalf("mismatched zip changed the install: %+v", got.Data.Apps)
	}

	// A version for a newer OpenLoc: no update offered, and the install is
	// refused before any download (the store has no zip for it).
	store.publish("1.3.0", extsign.TierVerified, nil)
	store.mu.Lock()
	store.apps[0].SDKLevel = extsdk.Level + 1
	store.mu.Unlock()
	got = getCatalog(t, router, owner.ID, tenant.ID, "owner")
	if a := got.Data.Apps[0]; got.Data.SDKLevel != extsdk.Level || !a.NeedsNewerOpenLoc || a.UpdateAvailable || a.InstalledVersion != "1.1.0" {
		t.Fatalf("a version for a newer OpenLoc: level %d, %+v", got.Data.SDKLevel, a)
	}
	if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "needs a newer OpenLoc") {
		t.Fatalf("install of a version for a newer OpenLoc: %d %s", rec.Code, rec.Body)
	}
}

// Without usable store access the tab says why and nothing fails: no
// connection, a key that ran out, a key the store refuses, a store that does
// not answer.
func TestIntegrationAppStoreTab_NotConnected(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1"))

	expect := func(name, state, msg string, installStatus int) {
		t.Helper()
		got := getCatalog(t, router, owner.ID, tenant.ID, "owner")
		if got.Data.State != state || len(got.Data.Apps) != 0 || !strings.Contains(got.Data.Message, msg) {
			t.Fatalf("%s: catalog %+v, want state %s with %q", name, got.Data, state, msg)
		}
		// Publishing needs no connection: the developer platform is named in every state.
		if want := store.srv.URL + "/developer"; got.Data.DeveloperURL != want {
			t.Fatalf("%s: developer_url %q, want %q", name, got.Data.DeveloperURL, want)
		}
		if got.Data.StoreURL != store.srv.URL {
			t.Fatalf("%s: store_url %q, want %q", name, got.Data.StoreURL, store.srv.URL)
		}
		if rec := install(t, router, owner.ID, tenant.ID, "owner"); rec.Code != installStatus {
			t.Fatalf("%s: install %d %s, want %d", name, rec.Code, rec.Body, installStatus)
		}
	}
	expect("no connection", appstore.StateNotConnected, "Ask your platform admin", http.StatusConflict)

	connect(t, q, time.Now().Add(-time.Minute))
	expect("expired key", appstore.StateRefused, "so its key ran out", http.StatusConflict)

	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	store.mu.Lock()
	store.refuse = &storeapi.Error{Code: storeapi.ErrRevoked, Message: "The Store access of this instance was revoked."}
	store.mu.Unlock()
	expect("revoked", appstore.StateRefused, "was revoked", http.StatusConflict)

	store.srv.Close()
	expect("store down", appstore.StateUnavailable, "not reachable", http.StatusConflict)
}

// The Store's second review level of a listed version reaches the tab; a
// listing without it reads as not source reviewed.
func TestIntegrationAppStoreTab_CatalogCarriesSourceReviewed(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")

	store.publish("1.0.0", extsign.TierVerified, nil)
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); got.Data.Apps[0].SourceReviewed {
		t.Fatal("a listing without the mark reads as source reviewed")
	}
	store.publish("1.1.0", extsign.TierVerified, nil)
	store.mu.Lock()
	store.apps[0].SourceReviewed = true
	store.mu.Unlock()
	if got := getCatalog(t, router, owner.ID, tenant.ID, "owner"); !got.Data.Apps[0].SourceReviewed {
		t.Fatal("a source reviewed listing lost its mark on the way to the tab")
	}
}

// The catalog is fetched once per lifetime, however often the tab opens.
func TestIntegrationAppStoreTab_CatalogCached(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Hour)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	store.publish("1.0.0", extsign.TierVerified, nil)
	for range 3 {
		getCatalog(t, router, owner.ID, tenant.ID, "owner")
	}
	store.mu.Lock()
	defer store.mu.Unlock()
	if store.catalogCalls != 1 {
		t.Fatalf("store catalog calls = %d, want 1", store.catalogCalls)
	}
}

// A store that does not answer is asked once for all the requests waiting on
// it, and the failure is reused for a short time, so an outage does not line
// every store tab on the server up behind one slow call after another.
func TestIntegrationAppStoreTab_UnavailableStoreIsAskedOnce(t *testing.T) {
	var calls atomic.Int32
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		time.Sleep(300 * time.Millisecond)
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer slow.Close()
	router, q, cleanup := storeRouter(t, &catalogStore{srv: slow}, time.Minute)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	acme := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, acme.ID, "owner@acme.example", "pw", "owner")

	var wg sync.WaitGroup
	states := make([]string, 5)
	for i := range states {
		wg.Add(1)
		go func() {
			defer wg.Done()
			rec := testutil.DoRequestWithRole(t, router, "GET", "/api/app-store/catalog", nil, owner.ID, acme.ID, "owner")
			var out catalogBody
			_ = json.Unmarshal(rec.Body.Bytes(), &out)
			states[i] = out.Data.State
		}()
	}
	wg.Wait()
	if got := getCatalog(t, router, owner.ID, acme.ID, "owner"); got.Data.State != appstore.StateUnavailable {
		t.Fatalf("after the outage: %+v", got)
	}
	for i, s := range states {
		if s != appstore.StateUnavailable {
			t.Fatalf("request %d: state %q, want unavailable", i, s)
		}
	}
	if n := calls.Load(); n != 1 {
		t.Fatalf("store asked %d times, want 1", n)
	}
}

// An install from the Store takes the catalog's name and summary, and the
// next catalog fetch writes a renamed listing onto the installed one.
func TestIntegrationAppStoreTab_CatalogNamesInstalled(t *testing.T) {
	store := newCatalogStore(t)
	router, q, cleanup := storeRouter(t, store, time.Nanosecond)
	defer cleanup()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	store.publish("1.0.0", extsign.TierVerified, exttest.SignedZip(t, "1.0.0", seedKey(1), seedKey(2), extsign.Statement{}, "store1"))
	rename := func(name, summary string) {
		store.mu.Lock()
		defer store.mu.Unlock()
		store.apps[0].Name, store.apps[0].Summary = name, summary
	}
	rename("Acme QE", "Scores translations.")

	rec := install(t, router, owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusCreated || !strings.Contains(rec.Body.String(), `"name":"Acme QE"`) ||
		!strings.Contains(rec.Body.String(), `"description":"Scores translations."`) {
		t.Fatalf("install: %d %s", rec.Code, rec.Body)
	}

	rename("Acme Quality", "Scores and post-edits.")
	getCatalog(t, router, owner.ID, tenant.ID, "owner")
	row, err := q.GetExtension(context.Background(), db.GetExtensionParams{TenantID: tenant.ID, ExtID: apptest.MockExtensionID})
	if err != nil || row.Name != "Acme Quality" || row.Description != "Scores and post-edits." {
		t.Fatalf("after the catalog fetch: %q %q, %v", row.Name, row.Description, err)
	}
}
