package main

import (
	"context"
	"encoding/json"
	"log"
	"os"
	"path/filepath"

	"openloc/internal/ai"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/secrets"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// healDemoExtensions records every extension whose source sits in a folder of
// this checkout (a folder with a manifest.json) as an added, verified
// integration, so the Integrations list has added extensions to look at: a
// content connector with nothing synced yet, and a QE/APE provider with a
// key. A checkout without such folders seeds none.
//
// The rows carry the manifest and the icon but no stored module: they list,
// open and take keys and repos, and a call to one fails. A later seed
// refreshes them from the manifests; an extension uploaded on Integrations
// under the same id has a stored module and is left as it is.
func healDemoExtensions(ctx context.Context, q *db.Queries, tenantID int64, secretsKey string) {
	manifests, err := filepath.Glob("*/manifest.json")
	if err != nil {
		log.Printf("⚠ Could not look for integration manifests: %v", err)
		return
	}
	live, err := q.ListExtensions(ctx, tenantID)
	if err != nil {
		log.Printf("⚠ Could not list integrations: %v", err)
		return
	}
	uploaded := map[string]bool{}
	for _, e := range live {
		if e.Sha256 != seededSha256 {
			uploaded[e.ExtID] = true
		}
	}
	for _, path := range manifests {
		raw, err := os.ReadFile(path)
		if err != nil {
			log.Printf("⚠ Could not read %s: %v", path, err)
			continue
		}
		m, err := extension.ParseManifest(raw)
		if err != nil {
			// Some other tool's manifest.json.
			continue
		}
		if uploaded[m.ID] {
			log.Printf("✓ Integration: %s (uploaded, left as it is)", m.ID)
			continue
		}
		if err := seedDemoExtension(ctx, q, tenantID, secretsKey, filepath.Dir(path), m); err != nil {
			log.Printf("⚠ Could not seed integration %s: %v", m.ID, err)
			continue
		}
		log.Printf("✓ Integration: %s (%s)", m.Name, m.ID)
	}
}

// seededSha256 marks a row this seed wrote: no real module has this digest.
const seededSha256 = "seeded"

func seedDemoExtension(ctx context.Context, q *db.Queries, tenantID int64, secretsKey, dir string, m extsdk.Manifest) error {
	manifest, err := json.Marshal(m)
	if err != nil {
		return err
	}
	var icon []byte
	if m.Icon != "" {
		if icon, err = os.ReadFile(filepath.Join(dir, m.Icon)); err != nil {
			return err
		}
	}
	if _, err := q.UpsertExtension(ctx, db.UpsertExtensionParams{
		TenantID: tenantID, ExtID: m.ID, Name: m.Name, Version: m.Version, ApiVersion: int32(m.APIVersion),
		Capabilities: m.Capabilities, Manifest: manifest, Icon: icon,
		StorageKey: "extensions/seeded/" + m.ID + ".zip", Sha256: seededSha256, Tier: extsign.TierVerified,
	}); err != nil {
		return err
	}
	for _, c := range m.Capabilities {
		if c == extsdk.CapabilityQE || c == extsdk.CapabilityAPE {
			return seedDemoExtensionKey(ctx, q, tenantID, secretsKey, m)
		}
	}
	return nil
}

// seedDemoExtensionKey gives a QE/APE extension's provider one placeholder
// key, unless it has a key already.
func seedDemoExtensionKey(ctx context.Context, q *db.Queries, tenantID int64, secretsKey string, m extsdk.Manifest) error {
	provider := extension.Provider(m.ID)
	tokens, err := q.ListVendorTokens(ctx, tenantID)
	if err != nil {
		return err
	}
	for _, t := range tokens {
		if t.Provider == provider {
			return nil
		}
	}
	enc, err := secrets.NewEncryptor(secretsKey)
	if err != nil {
		return err
	}
	const demoKey = "demo-placeholder-key"
	placeholder, err := enc.Encrypt(demoKey)
	if err != nil {
		return err
	}
	vendor, err := q.UpsertAIVendor(ctx, db.UpsertAIVendorParams{TenantID: tenantID, Provider: provider})
	if err != nil {
		return err
	}
	connID, err := existingConnectionID(ctx, q, tenantID, provider)
	if err != nil {
		return err
	}
	if connID == 0 {
		conn, err := q.CreateAIConnection(ctx, db.CreateAIConnectionParams{VendorID: vendor.ID, Name: m.Name})
		if err != nil {
			return err
		}
		connID = conn.ID
	}
	_, err = q.CreateVendorToken(ctx, db.CreateVendorTokenParams{
		Purpose: ai.PurposeEngine, VendorID: vendor.ID, Name: ai.DefaultTokenName, ApiKeyEncrypted: placeholder,
		ConnectionID: connID, KeyLast4: demoKey[len(demoKey)-4:],
	})
	return err
}
