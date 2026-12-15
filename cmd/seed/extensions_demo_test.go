package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/pkg/extsign"
)

const demoConnectorManifest = `{
  "id": "acme-cms", "name": "Acme CMS", "version": "1.0.0", "api_version": 1,
  "capabilities": ["cms_connector"],
  "settings": [{ "key": "token", "label": "Access token", "secret": true }],
  "allowed_hosts": ["api.example.com"], "entry": "extension.wasm"
}`

const demoProviderManifest = `{
  "id": "acme-qe", "name": "Acme QE", "version": "2.0.0", "api_version": 1,
  "capabilities": ["qe", "ape"],
  "settings": [{ "key": "token", "label": "API token", "secret": true }],
  "allowed_hosts": ["api.example.com"], "entry": "extension.wasm"
}`

const demoUploadedManifest = `{
  "id": "acme-uploaded", "name": "Acme Uploaded", "version": "2.0.0", "api_version": 1,
  "capabilities": ["qe"],
  "settings": [{ "key": "token", "label": "API token", "secret": true }],
  "allowed_hosts": ["api.example.com"], "entry": "extension.wasm"
}`

// Every folder of the checkout that holds an extension manifest becomes an
// added verified extension; only a QE/APE one gets a key, and a second run
// adds no second key and picks up a changed manifest. A manifest.json of
// another tool is left alone, and so is an extension uploaded under an id
// the checkout also has.
func TestHealDemoExtensions(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	q := db.New(pool)
	tenant := testutil.SeedTenant(t, q, "SeedExtCo")

	root := t.TempDir()
	for dir, manifest := range map[string]string{
		"connector": demoConnectorManifest, "provider": demoProviderManifest, "other-tool": `{"manifest_version": 3}`,
		"uploaded": demoUploadedManifest,
	} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, dir, "manifest.json"), []byte(manifest), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	t.Chdir(root)

	// A real upload of the same id: its stored module must survive the seed.
	if _, err := q.UpsertExtension(ctx, db.UpsertExtensionParams{
		TenantID: tenant.ID, ExtID: "acme-uploaded", Name: "Acme Uploaded", Version: "0.9.0", ApiVersion: 1,
		Capabilities: []string{"qe"}, Manifest: []byte(`{}`), StorageKey: "extensions/1/acme-uploaded/abc.zip",
		Sha256: "abc", Tier: extsign.TierSideloaded,
	}); err != nil {
		t.Fatal(err)
	}

	healDemoExtensions(ctx, q, tenant.ID, testutil.TestAISecretsKey)
	bumped := strings.Replace(demoProviderManifest, `"version": "2.0.0"`, `"version": "2.1.0"`, 1)
	if err := os.WriteFile(filepath.Join(root, "provider", "manifest.json"), []byte(bumped), 0o644); err != nil {
		t.Fatal(err)
	}
	healDemoExtensions(ctx, q, tenant.ID, testutil.TestAISecretsKey)

	rows, err := q.ListExtensions(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]string{}
	for _, r := range rows {
		got[r.ExtID] = r.Tier
		if r.ExtID == "acme-qe" && r.Version != "2.1.0" {
			t.Errorf("the second seed left acme-qe at version %s, want the manifest's 2.1.0", r.Version)
		}
		if r.ExtID == "acme-uploaded" && (r.Sha256 != "abc" || r.StorageKey != "extensions/1/acme-uploaded/abc.zip" || r.Version != "0.9.0") {
			t.Errorf("the seed changed an uploaded extension: %+v", r)
		}
	}
	if len(got) != 3 || got["acme-cms"] != extsign.TierVerified || got["acme-qe"] != extsign.TierVerified ||
		got["acme-uploaded"] != extsign.TierSideloaded {
		t.Fatalf("extensions = %v, want acme-cms and acme-qe as verified and acme-uploaded untouched", got)
	}
	tokens, err := q.ListVendorTokens(ctx, tenant.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(tokens) != 1 || tokens[0].Provider != "ext:acme-qe" {
		t.Fatalf("keys = %+v, want one key on ext:acme-qe", tokens)
	}
}
