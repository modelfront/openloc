package appstore_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"openloc/internal/appstore"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// A pre-installed integration is in the report's list once for the server,
// as verified, next to the organizations' own; an organization's preview
// lists it too, since every organization has it.
func TestIntegrationAppStoreReport_ListsPreinstalled(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	acme := testutil.SeedTenant(t, q, "Acme")
	beta := testutil.SeedTenant(t, q, "Beta")
	if _, err := pool.Exec(ctx, `
		INSERT INTO extensions (tenant_id, ext_id, name, version, api_version, capabilities, manifest, storage_key, sha256, tier)
		VALUES ($1, 'own-qe', 'Own', '2.0.0', 1, '{qe}', '{}', 'k1', 'x', 'sideloaded'),
		       ($2, 'own-qe', 'Own', '2.0.0', 1, '{qe}', '{}', 'k2', 'x', 'sideloaded')`, acme.ID, beta.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO server_extensions (ext_id, name, version, api_version, capabilities, manifest, sha256, zip_sha256, storage_key, developer_key)
		VALUES ('deepl', 'DeepL', '1.0.0', 1, '{mt_engine}', '{}', 'x', 'y', 'k', 'dev')`); err != nil {
		t.Fatal(err)
	}
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: "http://localhost:1", BaseURL: baseURL}, nil)

	want := []storeapi.ReportExtension{
		{ID: "deepl", Version: "1.0.0", Tier: "verified"},
		{ID: "own-qe", Version: "2.0.0", Tier: "sideloaded"},
	}
	r, err := svc.Report(ctx, "Acme", "test@test.com", time.Now())
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(r.Extensions, want) {
		t.Fatalf("report extensions = %v, want %v", r.Extensions, want)
	}
	p, err := svc.ReportPreview(ctx, appstore.Admin{}, false, acme.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(p.Extensions, want) {
		t.Fatalf("preview extensions = %v, want %v", p.Extensions, want)
	}
}
