package about_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/about"
	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/portalhost"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/pkg/extsdk"
)

const trackerURL = "https://tracker.example.com"

type stubTracker struct{ enabled bool }

func (s stubTracker) Enabled(context.Context) bool { return s.enabled }
func (s stubTracker) URL() string                  { return trackerURL }

func getInfo(t *testing.T, h http.HandlerFunc) about.Info {
	t.Helper()
	rec := httptest.NewRecorder()
	h(rec, httptest.NewRequest("GET", "/api/about", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/about = %d %s", rec.Code, rec.Body)
	}
	var body struct{ Data about.Info }
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	return body.Data
}

// The About info echoes the host and version, and reads the Store
// connection from the database: off before a connection, on after. Each
// connection names its address only while it is on.
func TestIntegrationAbout_ReportsHostAndConnections(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := appstore.NewService(db.New(pool), nil, appstore.Config{StoreURL: "https://store.example.com"})
	h := about.NewHandler(about.Instance{
		Version: "abc123", ReleaseVersion: "v0.2.0", HostName: "Acme Hosting", HostURL: "https://example.com",
	}, store, stubTracker{enabled: true}).HandleGet

	got := getInfo(t, h)
	want := about.Info{Version: "abc123", ReleaseVersion: "v0.2.0", SDKLevel: extsdk.Level, HostName: "Acme Hosting", HostURL: "https://example.com", AppStoreConnected: false, AppStoreURL: "", TrackerConnected: true, TrackerURL: trackerURL}
	if got != want {
		t.Fatalf("before connecting: got %+v, want %+v", got, want)
	}

	if err := q.SaveAppStoreConnection(context.Background(), db.SaveAppStoreConnectionParams{
		InstanceID: "iid-1", SecretEncrypted: "x", Plan: "own_content", InstanceKey: "k",
		KeyExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}, Company: "Acme", AdminEmail: "test@test.com",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_access_history (instance_id, state) VALUES ('iid-1', 'active')`); err != nil {
		t.Fatal(err)
	}
	if got := getInfo(t, h); !got.AppStoreConnected || got.AppStoreURL != "https://store.example.com" {
		t.Fatalf("after connecting: got %+v, want connected to https://store.example.com", got)
	}

	// A refusal from the store turns it off.
	msg := "revoked"
	if err := q.SetAppStoreError(context.Background(), db.SetAppStoreErrorParams{LastError: &msg, InstanceID: "iid-1"}); err != nil {
		t.Fatal(err)
	}
	if got := getInfo(t, h); got.AppStoreConnected || got.AppStoreURL != "" {
		t.Fatalf("after a refusal: got %+v, want not connected and no address", got)
	}
}

// A server whose store access the store revoked is not connected, though its
// connection row and key are still there.
func TestIntegrationAbout_RevokedIsNotConnected(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := appstore.NewService(db.New(pool), nil, appstore.Config{StoreURL: "https://store.example.com"})
	h := about.NewHandler(about.Instance{Version: "dev"}, store, stubTracker{}).HandleGet
	if err := q.SaveAppStoreConnection(context.Background(), db.SaveAppStoreConnectionParams{
		InstanceID: "iid-1", SecretEncrypted: "x", Plan: "own_content", InstanceKey: "k",
		KeyExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(time.Hour), Valid: true}, Company: "Acme", AdminEmail: "test@test.com",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(context.Background(), `INSERT INTO app_store_access_history (instance_id, state) VALUES ('iid-1', 'revoked')`); err != nil {
		t.Fatal(err)
	}
	if got := getInfo(t, h); got.AppStoreConnected || got.AppStoreURL != "" {
		t.Fatalf("revoked: got %+v, want not connected and no address", got)
	}
}

// A server we host has its store credentials from the deployment, so it is
// connected before its first report saves a connection row.
func TestIntegrationAbout_HostedIsConnectedBeforeFirstReport(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := appstore.NewService(db.New(pool), nil, appstore.Config{
		StoreURL: "https://store.example.com",
		Hosted:   &appstore.HostedCredentials{InstanceID: "iid-h", Secret: "s", Company: "Acme", AdminEmail: "test@test.com"},
	})
	got := getInfo(t, about.NewHandler(about.Instance{Version: "dev"}, store, stubTracker{}).HandleGet)
	if !got.AppStoreConnected {
		t.Fatalf("hosted, no row: AppStoreConnected = false, want true")
	}
}

// The tracker counts as connected only when members may report now; a server
// that names no tracker never does.
func TestAbout_TrackerConnection(t *testing.T) {
	for _, c := range []struct {
		name string
		tr   about.Tracker
		want bool
		url  string
	}{
		{"no tracker named", tracker.NewService(nil, nil, "", portalhost.Hosts{}, nil), false, ""},
		{"tracker off", stubTracker{enabled: false}, false, ""},
		{"tracker on", stubTracker{enabled: true}, true, trackerURL},
	} {
		var none *appstore.Service
		got := getInfo(t, about.NewHandler(about.Instance{Version: "dev"}, none, c.tr).HandleGet)
		if got.TrackerConnected != c.want || got.TrackerURL != c.url || got.AppStoreConnected || got.AppStoreURL != "" {
			t.Errorf("%s: got %+v, want TrackerConnected=%v at %q and no Store", c.name, got, c.want, c.url)
		}
	}
}

// Every signed-in member may read the About info; a visitor may not.
func TestIntegrationAbout_AnyMemberOnly(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "Acme")

	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequest("GET", "/api/about", nil))
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("no auth: %d, want 401", rec.Code)
	}
	for _, role := range []string{"owner", "admin", "project_manager", "linguist", "requester"} {
		u := testutil.SeedUserWithRole(t, q, tenant.ID, role+"@test.com", "pw", role)
		req := httptest.NewRequest("GET", "/api/about", nil)
		req.Header.Set("Authorization", testutil.AuthHeaderWithRole(u.ID, tenant.ID, role))
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Errorf("%s: %d %s, want 200", role, rec.Code, rec.Body)
		}
	}
}
