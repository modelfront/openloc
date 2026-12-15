package appstore_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// Disconnect tells the Store first, and disconnects here also when the
// Store cannot be told: a Store that is down leaves store_told false (its
// connect page still offers to disconnect the old server); one that no
// longer knows the server has nothing to free, so store_told is true.
func TestIntegrationAppStore_DisconnectWhenTheStoreCannotBeTold(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	for _, c := range []struct {
		name     string
		status   int
		code     string
		wantTold bool
	}{
		{"store down", http.StatusServiceUnavailable, "", false},
		{"store too old to know the call", http.StatusNotFound, "", false},
		{"server unknown to the store", http.StatusUnauthorized, storeapi.ErrUnknown, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			store.mu.Lock()
			store.disconnectStatus, store.disconnectCode, store.disconnected = c.status, c.code, nil
			store.mu.Unlock()
			saveConnection(t, q, "s3cret-value")

			rec := request(t, router, "DELETE", "/api/platform/app-store", owner.ID, tenant.ID, "owner")
			want := `"store_told":false`
			if c.wantTold {
				want = `"store_told":true`
			}
			if rec.Code != 200 || !strings.Contains(rec.Body.String(), want) {
				t.Fatalf("disconnect: %d %s, want 200 with %s", rec.Code, rec.Body.String(), want)
			}
			if len(store.disconnected) != 1 || store.disconnected[0].Secret != "s3cret-value" {
				t.Fatalf("Store asked: %+v, want once with the secret", store.disconnected)
			}
			if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
				t.Fatalf("rows after disconnect = %d, want the connection gone here all the same", n)
			}
		})
	}
}

// A server the Store hosts stays connected when its saved plan is older
// than the Store's (the Store answers 403 hosted): its agreement, not this
// page, decides when it stops.
func TestIntegrationAppStore_DisconnectRefusedByTheStoreForAHostedServer(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	store.disconnectStatus, store.disconnectCode = http.StatusForbidden, storeapi.ErrHosted
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	router, _ := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL}, nil)
	saveConnection(t, q, "s3cret-value")

	rec := request(t, router, "DELETE", "/api/platform/app-store", owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "hosted by OpenLoc") {
		t.Fatalf("disconnect: %d %s, want 400 with the hosted refusal", rec.Code, rec.Body.String())
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 1 {
		t.Fatalf("rows after a refused disconnect = %d, want the connection kept", n)
	}
}

// A request cancelled while the Store clears the secret (the admin closes
// the tab) still forgets the credentials here: the Store no longer takes them.
func TestIntegrationAppStore_DisconnectFinishesWhenTheRequestIsCancelled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	svc := appstore.NewService(q, enc, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL})
	saveConnection(t, q, "s3cret-value")
	ctx, cancel := context.WithCancel(testutil.Ctx())
	defer cancel()
	store.onDisconnect = cancel

	told, err := svc.Disconnect(ctx)
	if err != nil || !told {
		t.Fatalf("Disconnect = %v, %v; want told, no error", told, err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM app_store_connection`); n != 0 {
		t.Fatalf("rows after disconnect = %d, want the connection gone", n)
	}
}

// saveConnection saves a connection of instance iid-1 whose secret the
// test router's key encrypts.
func saveConnection(t *testing.T, q db.Querier, secret string) {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	sealed, err := enc.Encrypt(secret)
	if err != nil {
		t.Fatal(err)
	}
	if err := q.SaveAppStoreConnection(context.Background(), db.SaveAppStoreConnectionParams{
		InstanceID: "iid-1", SecretEncrypted: sealed, Plan: storeapi.PlanOwnContent, InstanceKey: instanceKey,
		KeyExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(storeapi.KeyLifetime), Valid: true}, Company: "Acme", AdminEmail: "ops@acme.example",
	}); err != nil {
		t.Fatal(err)
	}
}
