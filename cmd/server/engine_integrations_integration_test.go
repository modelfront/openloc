package main

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// `server migrate` refuses to finish while an MT engine in use names a
// pre-installed provider with no installed integration: every job on it
// would fail. A deleted engine, an organization's own integration, the mock
// (staging has mock rows, only dev installs the mock) and an engine of a
// provider OpenLoc has no integration for do not count.
func TestIntegrationCheckEngineIntegrations(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenant := testutil.SeedTenant(t, q, "Engines Org")
	testutil.SeedMTEngine(t, q, tenant.ID, "DeepL", "deepl")
	testutil.SeedMTEngine(t, q, tenant.ID, "DeepL again", "deepl")
	testutil.SeedMTEngine(t, q, tenant.ID, "Mock", "mock")
	testutil.SeedMTEngine(t, q, tenant.ID, "No integration", "libretranslate")
	testutil.SeedMTEngine(t, q, tenant.ID, "Own", "ext:own")
	deleted := testutil.SeedMTEngine(t, q, tenant.ID, "Google", "google")
	if err := q.SoftDeleteMTEngine(ctx, db.SoftDeleteMTEngineParams{ID: deleted.ID, TenantID: tenant.ID}); err != nil {
		t.Fatal(err)
	}

	t.Setenv("ENV", "staging")
	err := checkEngineIntegrations(ctx, q)
	if err == nil || !strings.Contains(err.Error(), ": deepl.") || !strings.Contains(err.Error(), "integrations.lock") {
		t.Fatalf("err = %v, want it to name deepl alone and the lock", err)
	}

	testutil.PreinstallMT(t, q, "deepl")
	if err := checkEngineIntegrations(ctx, q); err != nil {
		t.Errorf("everything installed: err = %v", err)
	}
}
