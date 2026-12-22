package extension_test

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsign"
)

var (
	storeDev = edKey(41)
	storeKey = edKey(42)
)

// preinstalledZip is the mock integration at version, as the store serves a
// version with the pre-installed mark.
func preinstalledZip(t *testing.T, version string) []byte {
	t.Helper()
	return exttest.SignedZip(t, version, storeDev, storeKey,
		extsign.Statement{Preinstalled: true, DeveloperName: "Example Inc."}, "store1")
}

// pinDir writes zip under the name the lock line expects and a lock that
// pins it as id and version.
func pinDir(t *testing.T, id, version string, zip []byte) string {
	t.Helper()
	dir := t.TempDir()
	e := extension.LockEntry{ID: id, Version: version, SHA256: sha256Hex(zip)}
	if err := os.WriteFile(filepath.Join(dir, e.ZipName()), zip, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, extension.LockFile), extension.FormatLock([]extension.LockEntry{e}), 0o644); err != nil {
		t.Fatal(err)
	}
	return dir
}

func sha256Hex(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func serverService(q db.Querier, store extension.Store) *extension.Service {
	return extension.NewService(q, store, nil, nil).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": storeKey.Public().(ed25519.PublicKey)})
}

func serverRow(t *testing.T, svc *extension.Service) extension.ServerInstalled {
	t.Helper()
	si, err := svc.GetServerExtension(context.Background(), apptest.MockExtensionID)
	if err != nil {
		t.Fatalf("GetServerExtension: %v", err)
	}
	return si
}

// A newer pinned version replaces the installed one; the same or an older
// one keeps it. The zip lands in object storage under its SHA-256.
func TestIntegrationInstallPreinstalled_Versions(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	store := file.NewMemoryStore()
	svc := serverService(q, store)
	id := apptest.MockExtensionID

	v1 := preinstalledZip(t, "1.0.0")
	got, err := svc.InstallPreinstalled(ctx, pinDir(t, id, "1.0.0", v1))
	if err != nil || len(got) != 1 {
		t.Fatalf("first install = %v, %v; want one installed", got, err)
	}
	row := serverRow(t, svc)
	if row.Row.Version != "1.0.0" || row.Manifest.Version != "1.0.0" || row.Row.ZipSha256 != sha256Hex(v1) ||
		row.Row.DeveloperName != "Example Inc." || row.Row.DeveloperKey == "" {
		t.Fatalf("row after install = %+v", row.Row)
	}
	rc, err := store.Download(ctx, "server-extensions/"+id+"/"+sha256Hex(v1)+".zip")
	if err != nil {
		t.Fatalf("stored zip: %v", err)
	}
	stored, _ := io.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(stored, v1) {
		t.Fatal("stored zip differs from the pinned one")
	}

	if got, err := svc.InstallPreinstalled(ctx, pinDir(t, id, "1.0.0", v1)); err != nil || len(got) != 0 {
		t.Fatalf("same version again = %v, %v; want nothing installed", got, err)
	}

	v2 := preinstalledZip(t, "1.10.0")
	if got, err := svc.InstallPreinstalled(ctx, pinDir(t, id, "1.10.0", v2)); err != nil || len(got) != 1 {
		t.Fatalf("newer version = %v, %v; want it installed", got, err)
	}
	if row := serverRow(t, svc); row.Row.Version != "1.10.0" || row.Row.ZipSha256 != sha256Hex(v2) {
		t.Fatalf("after the newer version the row is %s", row.Row.Version)
	}

	// 1.9.0 sorts above 1.10.0 as text; as a version it is older.
	if got, err := svc.InstallPreinstalled(ctx, pinDir(t, id, "1.9.0", preinstalledZip(t, "1.9.0"))); err != nil || len(got) != 0 {
		t.Fatalf("older version = %v, %v; want nothing installed", got, err)
	}
	if row := serverRow(t, svc); row.Row.Version != "1.10.0" {
		t.Fatalf("an older version replaced the row: %s", row.Row.Version)
	}
	list, err := svc.ListServerExtensions(ctx)
	if err != nil || len(list) != 1 {
		t.Fatalf("ListServerExtensions = %d, %v; want one", len(list), err)
	}

	// A missing folder pins nothing.
	if got, err := svc.InstallPreinstalled(ctx, filepath.Join(t.TempDir(), "none")); err != nil || len(got) != 0 {
		t.Fatalf("missing folder = %v, %v", got, err)
	}
}

// A zip that does not match the lock, or lacks the store's pre-installed
// signature, fails the install with the integration's id and writes nothing.
func TestIntegrationInstallPreinstalled_Refused(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := serverService(q, file.NewMemoryStore())
	id := apptest.MockExtensionID

	otherZip := preinstalledZip(t, "1.0.1")
	cases := map[string]struct {
		dir  func() string
		want string
	}{
		"SHA-256 differs from the lock": {func() string {
			dir := pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))
			if err := os.WriteFile(filepath.Join(dir, id+"-1.0.0.zip"), otherZip, 0o644); err != nil {
				t.Fatal(err)
			}
			return dir
		}, "SHA-256 does not match"},
		"unsigned": {func() string { return pinDir(t, id, "1.0.0", exttest.Zip(t, nil)) },
			"not signed by a trusted Store key"},
		"signed by an unknown store key": {func() string {
			return pinDir(t, id, "1.0.0", exttest.SignedZip(t, "1.0.0", storeDev, edKey(43), extsign.Statement{Preinstalled: true}, "store1"))
		}, "signature"},
		"no pre-installed mark": {func() string {
			return pinDir(t, id, "1.0.0", exttest.SignedZip(t, "1.0.0", storeDev, storeKey, extsign.Statement{}, "store1"))
		}, "not mark the zip as pre-installed"},
		"version differs from the lock": {func() string {
			return pinDir(t, id, "1.0.1", preinstalledZip(t, "1.0.0"))
		}, "not what integrations.lock names"},
	}
	for name, c := range cases {
		_, err := svc.InstallPreinstalled(ctx, c.dir())
		if err == nil || !strings.Contains(err.Error(), id) || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%s: err = %v, want one naming %s and %q", name, err, id, c.want)
		}
		if _, err := svc.GetServerExtension(ctx, id); !errors.Is(err, extension.ErrNotInstalled) {
			t.Errorf("%s: a row was written (%v)", name, err)
		}
	}
}

// Pods that install at once, some with an older image, end with one row at
// the newest version and no error, also when each replaces an older row.
func TestIntegrationInstallPreinstalled_Concurrent(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := serverService(q, file.NewMemoryStore())
	id := apptest.MockExtensionID
	firstDir := pinDir(t, id, "0.9.0", preinstalledZip(t, "0.9.0"))
	oldDir := pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))
	newDir := pinDir(t, id, "1.1.0", preinstalledZip(t, "1.1.0"))

	for round := range 20 {
		if _, err := pool.Exec(ctx, "DELETE FROM server_extensions"); err != nil {
			t.Fatal(err)
		}
		// Every other round starts with a version both pods replace.
		if round%2 == 1 {
			if _, err := svc.InstallPreinstalled(ctx, firstDir); err != nil {
				t.Fatal(err)
			}
		}
		var wg sync.WaitGroup
		start := make(chan struct{})
		errs := make(chan error, 8)
		for i := range 8 {
			dir := oldDir
			if i%2 == 0 {
				dir = newDir
			}
			wg.Add(1)
			go func() {
				defer wg.Done()
				<-start
				_, err := svc.InstallPreinstalled(ctx, dir)
				errs <- err
			}()
		}
		close(start)
		wg.Wait()
		close(errs)
		for err := range errs {
			if err != nil {
				t.Fatalf("round %d: concurrent install: %v", round, err)
			}
		}
		if row := serverRow(t, svc); row.Row.Version != "1.1.0" {
			t.Fatalf("round %d: version %s, want 1.1.0", round, row.Row.Version)
		}
	}
}

// The server refuses to start while a pinned integration is missing or
// older than the lock.
func TestIntegrationCheckPreinstalled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := serverService(q, file.NewMemoryStore())
	id := apptest.MockExtensionID
	v1Dir := pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))
	v2Dir := pinDir(t, id, "1.1.0", preinstalledZip(t, "1.1.0"))

	if err := svc.CheckPreinstalled(ctx, t.TempDir()); err != nil {
		t.Fatalf("no lock: %v", err)
	}
	if err := svc.CheckPreinstalled(ctx, v1Dir); !errors.Is(err, extension.ErrPreinstalledMissing) {
		t.Fatalf("nothing installed: %v, want ErrPreinstalledMissing", err)
	}
	if _, err := svc.InstallPreinstalled(ctx, v1Dir); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckPreinstalled(ctx, v1Dir); err != nil {
		t.Fatalf("installed at the pinned version: %v", err)
	}
	if err := svc.CheckPreinstalled(ctx, v2Dir); !errors.Is(err, extension.ErrPreinstalledMissing) || !strings.Contains(err.Error(), "1.0.0") {
		t.Fatalf("older than the lock: %v, want ErrPreinstalledMissing naming 1.0.0", err)
	}
	if _, err := svc.InstallPreinstalled(ctx, v2Dir); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckPreinstalled(ctx, v1Dir); err != nil {
		t.Fatalf("newer than the lock: %v", err)
	}

	// A rollback: the row is newer than the image, and needs a newer SDK.
	// Start refuses; migrate puts the image's version back.
	if _, err := pool.Exec(ctx, `UPDATE server_extensions SET manifest = manifest || '{"sdk_level": 1000000}' WHERE ext_id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := svc.CheckPreinstalled(ctx, v1Dir); !errors.Is(err, extension.ErrPreinstalledMissing) || !strings.Contains(err.Error(), "needs a newer OpenLoc") {
		t.Fatalf("a row this server cannot run: %v, want ErrPreinstalledMissing saying it needs a newer OpenLoc", err)
	}
	if got, err := svc.InstallPreinstalled(ctx, v1Dir); err != nil || len(got) != 1 {
		t.Fatalf("migrate over a row this server cannot run = %v, %v; want the image's version installed", got, err)
	}
	if row := serverRow(t, svc); row.Row.Version != "1.0.0" || row.Manifest.SDKLevel != 0 {
		t.Fatalf("after migrate the row is %s, level %d", row.Row.Version, row.Manifest.SDKLevel)
	}
	if err := svc.CheckPreinstalled(ctx, v1Dir); err != nil {
		t.Fatalf("after migrate: %v", err)
	}
}

// An organization cannot install its own integration under the id of a
// pre-installed one.
func TestIntegrationInstall_RefusesServerID(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	store := file.NewMemoryStore()
	svc := serverService(q, store)
	tenant := testutil.SeedTenant(t, q, "ServerIDCo")
	if _, err := svc.Install(ctx, tenant.ID, nil, exttest.Zip(t, nil), extension.Details{}); err != nil {
		t.Fatalf("before any pre-installed one: %v", err)
	}
	if err := svc.Delete(ctx, tenant.ID, apptest.MockExtensionID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.InstallPreinstalled(ctx, pinDir(t, apptest.MockExtensionID, "1.0.0", preinstalledZip(t, "1.0.0"))); err != nil {
		t.Fatal(err)
	}
	_, err := svc.Install(ctx, tenant.ID, nil, exttest.Zip(t, nil), extension.Details{})
	var invalid *extension.InvalidPackageError
	if !errors.As(err, &invalid) || !strings.Contains(invalid.Msg, "is taken") {
		t.Fatalf("install under a pre-installed id = %v, want InvalidPackageError", err)
	}
}
