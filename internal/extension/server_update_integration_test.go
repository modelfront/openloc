package extension_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// A connected server follows the Store's current version of a pre-installed
// integration, also down, but never below the image's version, never to a
// zip that is not the one named, and never to one that can do more.
func TestIntegrationUpdatePreinstalled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	svc := serverService(q, file.NewMemoryStore())
	id := apptest.MockExtensionID
	dir := pinDir(t, id, "1.0.0", preinstalledZip(t, "1.0.0"))
	if _, err := svc.InstallPreinstalled(ctx, dir); err != nil {
		t.Fatal(err)
	}

	downloads := 0
	update := func(version string, zip []byte) (bool, error) {
		t.Helper()
		return svc.UpdatePreinstalled(ctx, dir, storeapi.Preinstalled{ID: id, Version: version, SHA256: sha256Hex(zip)},
			func(context.Context) ([]byte, error) { downloads++; return zip, nil })
	}
	wantVersion := func(want string) {
		t.Helper()
		if got := serverRow(t, svc).Row.Version; got != want {
			t.Fatalf("installed version = %s, want %s", got, want)
		}
	}

	v12 := preinstalledZip(t, "1.2.0")
	if done, err := update("1.2.0", v12); err != nil || !done {
		t.Fatalf("newer version: %v, %v", done, err)
	}
	wantVersion("1.2.0")
	if done, err := update("1.2.0", v12); err != nil || done || downloads != 1 {
		t.Fatalf("the installed version again: %v, %v, %d downloads; want nothing and no download", done, err, downloads)
	}
	if done, err := update("1.1.0", preinstalledZip(t, "1.1.0")); err != nil || !done {
		t.Fatalf("a version the Store took back to: %v, %v", done, err)
	}
	wantVersion("1.1.0")
	if done, err := update("0.9.0", preinstalledZip(t, "0.9.0")); err != nil || done || downloads != 2 {
		t.Fatalf("below the image's version: %v, %v, %d downloads; want nothing and no download", done, err, downloads)
	}

	// The zip is not the one the Store's answer names.
	if done, err := svc.UpdatePreinstalled(ctx, dir, storeapi.Preinstalled{ID: id, Version: "1.3.0", SHA256: sha256Hex(v12)},
		func(context.Context) ([]byte, error) { return preinstalledZip(t, "1.3.0"), nil }); err == nil || done {
		t.Fatalf("a zip with another SHA-256: %v, %v; want an error", done, err)
	}
	unmarked := exttest.SignedZip(t, "1.3.0", storeDev, storeKey, extsign.Statement{}, "store1")
	if done, err := update("1.3.0", unmarked); err == nil || done {
		t.Fatalf("a zip without the pre-installed mark: %v, %v; want an error", done, err)
	}
	var held *extension.UpdateHeldError
	if done, err := update("1.4.0", preinstalledZipWith(t, "1.4.0", func(m map[string]any) {
		m["allowed_hosts"] = append(m["allowed_hosts"].([]any), "api.example.com")
	})); !errors.As(err, &held) || done {
		t.Fatalf("a version with a new allowed host: %v, %v; want it held", done, err)
	}
	if done, err := update("1.4.0", preinstalledZipWith(t, "1.4.0", func(m map[string]any) {
		m["capabilities"] = append(m["capabilities"].([]any), "ai_engine")
	})); !errors.As(err, &held) || done {
		t.Fatalf("a version with a new capability: %v, %v; want it held", done, err)
	}
	if done, err := update("1.4.0", preinstalledZipWith(t, "1.4.0", func(m map[string]any) {
		m["settings"].([]any)[1].(map[string]any)["source"] = "deployment"
	})); !errors.As(err, &held) || done {
		t.Fatalf("a version whose address the deployment sets: %v, %v; want it held", done, err)
	}
	wantVersion("1.1.0")

	// An id the server does not have comes with an image, not from the Store.
	n := downloads
	if done, err := svc.UpdatePreinstalled(ctx, dir, storeapi.Preinstalled{ID: "other", Version: "1.0.0", SHA256: sha256Hex(v12)},
		func(context.Context) ([]byte, error) { downloads++; return v12, nil }); err != nil || done || downloads != n {
		t.Fatalf("a new id: %v, %v; want nothing and no download", done, err)
	}

	// A newer image raised the row's level (a rollout in progress): a version
	// of that level is not for this server, and is not downloaded.
	if _, err := pool.Exec(ctx, `UPDATE server_extensions SET manifest = jsonb_set(manifest, '{sdk_level}', to_jsonb($1::int)) WHERE ext_id = $2`, extsdk.Level+1, id); err != nil {
		t.Fatal(err)
	}
	if done, err := svc.UpdatePreinstalled(ctx, dir, storeapi.Preinstalled{ID: id, Version: "1.5.0", SHA256: sha256Hex(v12), SDKLevel: extsdk.Level + 1},
		func(context.Context) ([]byte, error) { downloads++; return v12, nil }); err != nil || done || downloads != n {
		t.Fatalf("a version above this server's level: %v, %v; want nothing and no download", done, err)
	}
}

// preinstalledZipWith is preinstalledZip with its manifest changed by edit.
func preinstalledZipWith(t *testing.T, version string, edit func(m map[string]any)) []byte {
	t.Helper()
	var m map[string]any
	if err := json.Unmarshal(exttest.Manifest(t), &m); err != nil {
		t.Fatal(err)
	}
	edit(m)
	manifest, err := json.Marshal(m)
	if err != nil {
		t.Fatal(err)
	}
	return exttest.SignedZipOf(t, manifest, exttest.Wasm(t), version, storeDev, storeKey,
		extsign.Statement{Preinstalled: true, DeveloperName: "Example Inc."}, "store1")
}
