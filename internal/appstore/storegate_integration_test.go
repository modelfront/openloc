package appstore_test

import (
	"context"
	"crypto/ed25519"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// The license rule by state: integrations from the Store run while Store
// access holds, by this server's clock, and stop when it is expired,
// revoked, unknown to the Store, disconnected or never connected.
func TestIntegrationStoreGate_RuleByState(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(24*time.Hour)
	at := func(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }

	cases := []struct {
		name string
		// state is what the Store gave last; "" records nothing.
		state         string
		licenseEndsAt *time.Time
		accessEndsAt  *time.Time
		// keyExpires is the saved key's end; zero means no connection row.
		keyExpires time.Time
		hosted     bool
		run        bool
	}{
		{name: "never connected", run: false},
		{name: "trial", state: storeapi.StateTrial, accessEndsAt: &future, keyExpires: future, run: true},
		{name: "trial past its end, the Store not asked again", state: storeapi.StateTrial, accessEndsAt: &past, keyExpires: future, run: false},
		{name: "active without an end", state: storeapi.StateActive, keyExpires: future, run: true},
		{name: "active before the license end", state: storeapi.StateActive, licenseEndsAt: &future, accessEndsAt: &future, keyExpires: future, run: true},
		{name: "expired", state: storeapi.StateExpired, keyExpires: future, run: false},
		{name: "revoked", state: storeapi.StateRevoked, keyExpires: future, run: false},
		{name: "unknown to the Store", state: appstore.StateUnknownInstance, keyExpires: future, run: false},
		{name: "key ran out, no access end", state: storeapi.StateActive, keyExpires: past, run: true},
		{name: "key ran out, before the access end", state: storeapi.StateTrial, accessEndsAt: &future, keyExpires: past, run: true},
		{name: "key ran out, after the access end", state: storeapi.StateTrial, accessEndsAt: &past, keyExpires: past, run: false},
		{name: "disconnected", state: storeapi.StateActive, run: false},
		{name: "hosted before its first report", hosted: true, run: true},
	}
	for i, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			// The history is append-only: each case is an instance of its own.
			id := fmt.Sprintf("iid-gate-%d", i)
			if _, err := pool.Exec(ctx, `DELETE FROM app_store_connection`); err != nil {
				t.Fatal(err)
			}
			cfg := appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL}
			if c.hosted {
				cfg.Hosted = &appstore.HostedCredentials{InstanceID: id, Secret: "s"}
			}
			if c.state != "" {
				if err := q.RecordAppStoreAccess(ctx, db.RecordAppStoreAccessParams{InstanceID: id, State: c.state,
					LicenseEndsAt: tsOrNull(c.licenseEndsAt), AccessEndsAt: tsOrNull(c.accessEndsAt)}); err != nil {
					t.Fatal(err)
				}
			}
			if !c.keyExpires.IsZero() {
				if err := q.SaveAppStoreConnection(ctx, db.SaveAppStoreConnectionParams{
					InstanceID: id, SecretEncrypted: "x", Plan: storeapi.PlanOwnContent, InstanceKey: instanceKey,
					KeyExpiresAt: at(c.keyExpires), Company: "Acme", AdminEmail: "ops@acme.example",
				}); err != nil {
					t.Fatal(err)
				}
			}
			err := appstore.NewService(q, nil, cfg).StoreGate(ctx, 1)
			var refused *extension.StoreAccessError
			switch {
			case c.run && err != nil:
				t.Fatalf("StoreGate = %v, want the integrations to run", err)
			case !c.run && !errors.As(err, &refused):
				t.Fatalf("StoreGate = %v, want a *StoreAccessError", err)
			}
		})
	}
}

// On a server we host and share, an organization with an answer of its own
// follows it, and a vendor org follows its client; one without follows the
// server.
func TestIntegrationStoreGate_PerOrganization(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	now := time.Now()
	past, future := now.Add(-time.Hour), now.Add(24*time.Hour)
	const id = "iid-gate-shared"
	if err := q.RecordAppStoreAccess(ctx, db.RecordAppStoreAccessParams{InstanceID: id, State: storeapi.StateActive}); err != nil {
		t.Fatal(err)
	}
	gate := appstore.NewService(q, nil, appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: id, Secret: "s"}})
	org := func(name, state string, accessEnds *time.Time) int64 {
		tn := testutil.SeedTenant(t, q, name)
		if state != "" {
			if err := q.SaveSharedOrgAccess(ctx, db.SaveSharedOrgAccessParams{TenantID: tn.ID, Plan: storeapi.PlanOwnContent,
				State: state, AccessEndsAt: tsOrNull(accessEnds)}); err != nil {
				t.Fatal(err)
			}
		}
		return tn.ID
	}
	expired := org("expired", storeapi.StateExpired, nil)
	cases := []struct {
		name   string
		tenant int64
		run    bool
	}{
		{"trial", org("trial", storeapi.StateTrial, &future), true},
		{"trial past its access end", org("trial-ended", storeapi.StateTrial, &past), false},
		{"expired, on a server whose access holds", expired, false},
		{"revoked", org("revoked", storeapi.StateRevoked, nil), false},
		{"no answer of its own: the server's", org("own-none", "", nil), true},
		{"vendor org of an expired client", testutil.SeedVendorTenant(t, q, expired, "vendor").ID, false},
	}
	for _, c := range cases {
		err := gate.StoreGate(ctx, c.tenant)
		var refused *extension.StoreAccessError
		switch {
		case c.run && err != nil:
			t.Errorf("%s: StoreGate = %v, want the integrations to run", c.name, err)
		case !c.run && !errors.As(err, &refused):
			t.Errorf("%s: StoreGate = %v, want a *StoreAccessError", c.name, err)
		case !c.run && !strings.Contains(refused.Msg, "your organization's trial or license has ended"):
			t.Errorf("%s: message %q, want the organization's", c.name, refused.Msg)
		}
	}
}

func tsOrNull(t *time.Time) pgtype.Timestamptz {
	if t == nil {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: *t, Valid: true}
}

// The rule reads the signature: on a server that never connected, a zip
// with the Store's signature uploaded by hand does not run, while a custom
// zip and one with the pre-installed mark do.
func TestIntegrationStoreGate_ReadsTheSignature(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatal(err)
	}
	gate := appstore.NewService(q, enc, appstore.Config{StoreURL: "https://store.example.com", BaseURL: baseURL})
	dev, mp := seedKey(1), seedKey(2)
	svc := extension.NewService(q, file.NewMemoryStore(), enc, extension.NewRuntime(nil, nil).WithStoreGate(gate.StoreGate)).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": mp.Public().(ed25519.PublicKey)})

	zips := []struct {
		name string
		zip  []byte
		run  bool
	}{
		{"from the Store", exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{}, "store1"), false},
		{"from the Store at an old level", exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{Tier: "community"}, "store1"), false},
		{"pre-installed mark", exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{Preinstalled: true}, "store1"), true},
		{"custom", exttest.Zip(t, nil), true},
	}
	for i, z := range zips {
		tenant := testutil.SeedTenant(t, q, z.name)
		if _, err := svc.Install(ctx, tenant.ID, nil, z.zip, extension.Details{}); err != nil {
			t.Fatalf("%s: install: %v (case %d)", z.name, err, i)
		}
		err := svc.CheckKey(ctx, tenant.ID, extension.Provider("mockqe"), extension.Secrets{Token: "tok"}, "")
		var refused *extension.StoreAccessError
		switch {
		case z.run && err != nil:
			t.Errorf("%s: check_key = %v, want it to run", z.name, err)
		case !z.run && !errors.As(err, &refused):
			t.Errorf("%s: check_key = %v, want a *StoreAccessError", z.name, err)
		}
	}
}
