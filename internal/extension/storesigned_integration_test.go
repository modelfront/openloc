package extension_test

import (
	"context"
	"crypto/ed25519"
	"io"
	"testing"
	"time"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

// A row whose Store mark was not decided for the zip it holds (saved without
// the mark, or replaced by an older server) gets it from that zip: true for
// the Store's signature, at any trust level, without the pre-installed mark;
// false otherwise. A zip whose download stalls stays undecided and does not
// stop the others.
func TestIntegrationMarkStoreSigned(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	dev, mp := edKey(1), edKey(2)
	extension.SetZipReadTimeout(t, 50*time.Millisecond)
	svc := extension.NewService(q, stallingStore{file.NewMemoryStore()}, nil, nil).
		WithTrustedKeys(map[string]ed25519.PublicKey{"mp1": mp.Public().(ed25519.PublicKey)})

	install := func(name string, zip []byte) int64 {
		t.Helper()
		tenant := testutil.SeedTenant(t, q, "MarkStore "+name)
		if _, err := svc.Install(ctx, tenant.ID, nil, zip, extension.Details{}); err != nil {
			t.Fatalf("install %s: %v", name, err)
		}
		return tenant.ID
	}
	exec := func(sql string, args ...any) {
		t.Helper()
		if _, err := pool.Exec(ctx, sql, args...); err != nil {
			t.Fatal(err)
		}
	}
	broken := install("broken", signedMock(t, "1.0.0", dev, mp, extsign.TierVerified, nil))
	replaced := install("replaced", signedMock(t, "1.0.0", dev, mp, "community", nil))
	developer := install("developer", signedMock(t, "1.0.0", dev, nil, "", nil))
	preinstalled := install("preinstalled", exttest.SignedZip(t, "1.0.0", dev, mp, extsign.Statement{Tier: extsign.TierVerified, Preinstalled: true}, "mp1"))

	exec(`UPDATE extensions SET storage_key = 'stalls', store_signed_sha256 = NULL WHERE tenant_id = $1`, broken)
	exec(`UPDATE extensions SET store_signed = false, store_signed_sha256 = 'an older zip' WHERE tenant_id = $1`, replaced)
	exec(`UPDATE extensions SET store_signed = true, store_signed_sha256 = 'a Store zip' WHERE tenant_id = $1`, developer)
	exec(`UPDATE extensions SET store_signed_sha256 = NULL WHERE tenant_id = $1`, preinstalled)
	// A mark decided for another zip does not count: the custom zip that
	// replaced a Store one runs as custom before the pass.
	if inst, err := svc.Get(ctx, developer, apptest.MockExtensionID); err != nil || inst.Store {
		t.Fatalf("a Store mark for an older zip: from the Store = %v, %v; want false", inst.Store, err)
	}

	type result struct {
		n   int
		err error
	}
	done := make(chan result, 1)
	go func() {
		n, err := svc.MarkStoreSigned(ctx)
		done <- result{n, err}
	}()
	var r result
	select {
	case r = <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("MarkStoreSigned still waits on the stalled download")
	}
	if r.err == nil || r.n != 1 {
		t.Fatalf("MarkStoreSigned = %d, %v; want 1 and an error for the stalled zip", r.n, r.err)
	}
	for name, c := range map[string]struct {
		tenant int64
		store  bool
	}{"replaced": {replaced, true}, "developer": {developer, false}, "preinstalled": {preinstalled, false}, "broken": {broken, false}} {
		inst, err := svc.Get(ctx, c.tenant, apptest.MockExtensionID)
		if err != nil {
			t.Fatal(err)
		}
		if inst.Store != c.store {
			t.Errorf("%s: from the Store = %v, want %v", name, inst.Store, c.store)
		}
	}
	var undecided []int64
	if err := pool.QueryRow(ctx, `SELECT array_agg(tenant_id ORDER BY tenant_id) FROM extensions WHERE store_signed_sha256 IS DISTINCT FROM sha256`).Scan(&undecided); err != nil {
		t.Fatal(err)
	}
	if len(undecided) != 1 || undecided[0] != broken {
		t.Errorf("undecided rows of tenants %v, want only the unreadable one (%d)", undecided, broken)
	}
	// A decided mark is not read again.
	if n, _ := svc.MarkStoreSigned(ctx); n != 0 {
		t.Errorf("second MarkStoreSigned marked %d, want 0", n)
	}
}

// stallingStore is a Store whose download of the key "stalls" waits until
// the caller gives up.
type stallingStore struct{ extension.Store }

func (s stallingStore) Download(ctx context.Context, key string) (io.ReadCloser, error) {
	if key == "stalls" {
		<-ctx.Done()
		return nil, ctx.Err()
	}
	return s.Store.Download(ctx, key)
}
