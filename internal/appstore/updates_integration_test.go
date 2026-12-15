package appstore_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"testing"

	"openloc/internal/appstore"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// The heartbeat installs the Store's current version of a pre-installed
// integration, downloaded without the instance key; with updates off it
// does not.
func TestIntegrationHeartbeat_UpdatesPreinstalled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	dev, mp := seedKey(1), seedKey(2)
	zip := func(version string) []byte {
		return exttest.SignedZip(t, version, dev, mp, extsign.Statement{Preinstalled: true}, "store1")
	}
	sum := func(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
	id := apptest.MockExtensionID

	v1, v2 := zip("1.0.0"), zip("1.1.0")
	dir := t.TempDir()
	pin := extension.LockEntry{ID: id, Version: "1.0.0", SHA256: sum(v1)}
	if err := os.WriteFile(filepath.Join(dir, pin.ZipName()), v1, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, extension.LockFile), extension.FormatLock([]extension.LockEntry{pin}), 0o644); err != nil {
		t.Fatal(err)
	}
	ext := extension.NewService(q, file.NewMemoryStore(), nil, nil).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": mp.Public().(ed25519.PublicKey)})
	if _, err := ext.InstallPreinstalled(ctx, dir); err != nil {
		t.Fatal(err)
	}

	store := newFakeStore(t)
	store.preinstalled = []storeapi.Preinstalled{{ID: id, Version: "1.1.0", SHA256: sum(v2)}}
	store.zips = map[string][]byte{id + "/1.1.0": v2}
	cfg := appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL,
		Hosted: &appstore.HostedCredentials{InstanceID: "hosted-1", Secret: "hosted-secret"}}
	installed := func() string {
		t.Helper()
		si, err := ext.GetServerExtension(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		return si.Row.Version
	}

	_, off := apptest.NewTestRouterWithAppStore(t, pool, cfg, nil)
	if err := off.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if got := installed(); got != "1.0.0" || len(store.downloadAuth) != 0 {
		t.Fatalf("with updates off: %s installed, %d downloads; want 1.0.0 and none", got, len(store.downloadAuth))
	}

	// A version that needs a higher SDK level than the installed one waits
	// for an image: no download.
	updating := appstore.NewService(q, nil, cfg).WithPreinstalledUpdates(ext, dir)
	store.preinstalled[0].SDKLevel = extsdk.Level + 1
	if err := updating.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if got := installed(); got != "1.0.0" || len(store.downloadAuth) != 0 {
		t.Fatalf("a version of a higher level: %s installed, %d downloads; want 1.0.0 and none", got, len(store.downloadAuth))
	}

	store.preinstalled[0].SDKLevel = 0
	if err := updating.Heartbeat(ctx); err != nil {
		t.Fatal(err)
	}
	if got := installed(); got != "1.1.0" {
		t.Fatalf("after the heartbeat %s is installed, want 1.1.0", got)
	}
	if len(store.downloadAuth) != 1 || store.downloadAuth[0] != "" {
		t.Fatalf("downloads sent Authorization %q, want one download without a key", store.downloadAuth)
	}
}
