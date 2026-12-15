package appstore_test

import (
	"context"
	"errors"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/testutil"
	"openloc/pkg/storeapi"
)

// A change of the Store access on a Service shows in its StoreGate at once,
// not after the cached read runs out: a refused sign-up, a refused report
// and a disconnect each stop the integrations on the next call.
func TestIntegrationStoreGate_ChangeShowsAtOnce(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	gateChanges := func(t *testing.T, svc *appstore.Service, tenantID int64, change func() error) {
		t.Helper()
		if err := svc.StoreGate(ctx, tenantID); err != nil {
			t.Fatalf("StoreGate before the change = %v, want the integrations to run", err)
		}
		if err := change(); err != nil {
			t.Fatal(err)
		}
		var refused *extension.StoreAccessError
		if err := svc.StoreGate(ctx, tenantID); !errors.As(err, &refused) {
			t.Fatalf("StoreGate right after the change = %v, want a *StoreAccessError", err)
		}
	}

	t.Run("refused sign-up", func(t *testing.T) {
		store := newFakeStore(t)
		store.signupRefuse = storeapi.ErrTrialUsed
		svc := appstore.NewService(q, nil, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
			Hosted: &appstore.HostedCredentials{InstanceID: "hosted-forget-org", Secret: "s"}})
		tenant := testutil.SeedTenant(t, q, "Refused")
		gateChanges(t, svc, tenant.ID, func() error {
			_, err := svc.SignUpOrganization(ctx, tenant.ID, "example.com", "Refused Inc.", tick)
			return err
		})
	})

	t.Run("revoked in a report's answer", func(t *testing.T) {
		store := newFakeStore(t)
		store.heartbeatStatus, store.access = 403, &storeapi.Access{State: storeapi.StateRevoked}
		svc := appstore.NewService(q, nil, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
			Hosted: &appstore.HostedCredentials{InstanceID: "hosted-forget-server", Secret: "s"}})
		gateChanges(t, svc, testutil.SeedTenant(t, q, "Reported").ID, func() error { return svc.Heartbeat(ctx) })
	})

	t.Run("disconnect", func(t *testing.T) {
		connect(t, q, time.Now().Add(storeapi.KeyLifetime))
		svc := appstore.NewService(q, nil, appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL})
		gateChanges(t, svc, testutil.SeedTenant(t, q, "Disconnected").ID, func() error { _, err := svc.Disconnect(ctx); return err })
	})
}

// holdFirstAccessRead holds the first read of the Store access until release
// closes, so a change can land while that read is on its way. Later reads,
// such as the change's own, pass.
type holdFirstAccessRead struct {
	db.Querier
	held             atomic.Bool
	reading, release chan struct{}
}

func (h *holdFirstAccessRead) GetLatestAppStoreAccess(ctx context.Context, instanceID string) (db.AppStoreAccessHistory, error) {
	row, err := h.Querier.GetLatestAppStoreAccess(ctx, instanceID)
	if h.held.CompareAndSwap(false, true) {
		close(h.reading)
		<-h.release
	}
	return row, err
}

// A read that started before a disconnect does not put its older answer
// back in the cache: the next call sees the disconnect.
func TestIntegrationStoreGate_ReadDuringChangeIsNotKept(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	connect(t, q, time.Now().Add(storeapi.KeyLifetime))
	held := &holdFirstAccessRead{Querier: q, reading: make(chan struct{}), release: make(chan struct{})}
	svc := appstore.NewService(held, nil, appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL})
	tenantID := testutil.SeedTenant(t, q, "Racing").ID

	before := make(chan error, 1)
	go func() { before <- svc.StoreGate(ctx, tenantID) }()
	<-held.reading
	if _, err := svc.Disconnect(ctx); err != nil {
		t.Fatal(err)
	}
	close(held.release)
	if err := <-before; err != nil {
		t.Fatalf("StoreGate that read before the disconnect = %v, want the integrations to run", err)
	}
	var refused *extension.StoreAccessError
	if err := svc.StoreGate(ctx, tenantID); !errors.As(err, &refused) {
		t.Fatalf("StoreGate after the disconnect = %v, want a *StoreAccessError", err)
	}
}

// holdFirstOrgRead holds the first read of an organization's Store access
// until release closes.
type holdFirstOrgRead struct {
	db.Querier
	once             sync.Once
	reading, release chan struct{}
}

func (h *holdFirstOrgRead) GetOrgStoreAccess(ctx context.Context, tenantID int64) (db.GetOrgStoreAccessRow, error) {
	row, err := h.Querier.GetOrgStoreAccess(ctx, tenantID)
	h.once.Do(func() {
		close(h.reading)
		<-h.release
	})
	return row, err
}

// On a server we host, an organization's read that started before its
// sign-up was refused does not put its older answer back in the cache.
func TestIntegrationStoreGate_OrgReadDuringChangeIsNotKept(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	store := newFakeStore(t)
	store.signupRefuse = storeapi.ErrTrialUsed
	held := &holdFirstOrgRead{Querier: q, reading: make(chan struct{}), release: make(chan struct{})}
	svc := appstore.NewService(held, nil, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-org-race", Secret: "s"}})
	tenantID := testutil.SeedTenant(t, q, "Racing Org").ID

	before := make(chan error, 1)
	go func() { before <- svc.StoreGate(ctx, tenantID) }()
	<-held.reading
	if out, err := svc.SignUpOrganization(ctx, tenantID, "example.com", "Racing Org Inc.", tick); err != nil || out.Refusal == "" {
		t.Fatalf("sign-up = %+v, %v; want it refused", out, err)
	}
	close(held.release)
	if err := <-before; err != nil {
		t.Fatalf("StoreGate that read before the refusal = %v, want the integrations to run", err)
	}
	var refused *extension.StoreAccessError
	if err := svc.StoreGate(ctx, tenantID); !errors.As(err, &refused) {
		t.Fatalf("StoreGate after the refusal = %v, want a *StoreAccessError", err)
	}
}
