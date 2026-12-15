package pipeline_test

import (
	"context"
	"crypto/ed25519"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/mt"
	"openloc/internal/mtdefaults"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/pkg/extsign"
)

// installMockEngine installs the mock MT integration server-wide, as the
// deployment does from its lock, signed with a test Store key.
func installMockEngine(t *testing.T, q db.Querier) *extension.Service {
	t.Helper()
	dev := ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))
	seed := make([]byte, ed25519.SeedSize)
	seed[0] = 1
	store := ed25519.NewKeyFromSeed(seed)
	zip := exttest.SignedZipOf(t, exttest.MockEngineManifest(t), exttest.MockEngineWasm(t), "1.0.0", dev, store,
		extsign.Statement{Preinstalled: true, DeveloperName: "Example Inc."}, "store1")

	dir := t.TempDir()
	sum := sha256.Sum256(zip)
	entry := extension.LockEntry{ID: mtdefaults.TypeMock, Version: "1.0.0", SHA256: hex.EncodeToString(sum[:])}
	if err := os.WriteFile(filepath.Join(dir, entry.ZipName()), zip, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, extension.LockFile), extension.FormatLock([]extension.LockEntry{entry}), 0o644); err != nil {
		t.Fatal(err)
	}
	svc := extension.NewService(q, file.NewMemoryStore(), nil, extension.NewRuntime(nil, nil)).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": store.Public().(ed25519.PublicKey)})
	if _, err := svc.InstallPreinstalled(context.Background(), dir); err != nil {
		t.Fatalf("install the mock integration: %v", err)
	}
	return svc
}

// A "mock" engine row translates through the pre-installed mock integration:
// its module sends the texts to the row's address, where the server's own
// mock vendor answers, over plain http on a local address.
func TestIntegrationMTPhase_RunsThePreinstalledMockIntegration(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	vendor := httptest.NewServer(http.HandlerFunc(mtdefaults.HandleMockTranslate))
	defer vendor.Close()
	tenantID, fileID, _ := seedTranslateContext(t, q, []string{"Hello world", "Good night"})
	if _, err := pool.Exec(ctx, `UPDATE mt_engines SET api_url = $1 WHERE tenant_id = $2 AND engine_type = 'mock'`, vendor.URL, tenantID); err != nil {
		t.Fatal(err)
	}

	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).
		SetMTIntegrations(mt.FromExtensions(installMockEngine(t, q)))
	out, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
	if err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}
	if out.MTTranslated != 2 {
		t.Errorf("MT translated %d segments, want 2", out.MTTranslated)
	}
	rows, err := q.ListTranslationsByFile(ctx, db.ListTranslationsByFileParams{FileID: fileID, TargetLanguage: "fr"})
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]bool{}
	for _, r := range rows {
		if r.ActiveText != nil {
			got[*r.ActiveText] = true
		}
	}
	if len(rows) != 2 || !got["[FR] Hello world"] || !got["[FR] Good night"] {
		t.Errorf("translations = %+v, want both texts prefixed with [FR]", rows)
	}
}

// A "mock" engine row on a server where the mock integration is not installed
// fails the run with a message that names the engine, rather than skipping MT
// as if no engine were set up.
func TestIntegrationMTPhase_EngineWithoutIntegrationFailsTheRun(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	tenantID, fileID, _ := seedTranslateContext(t, q, []string{"Hello world"})
	none := extension.NewService(q, file.NewMemoryStore(), nil, extension.NewRuntime(nil, nil))
	svc := pipeline.NewService(q, pipeline.NewPgxTxRunner(pool), nil).SetMTIntegrations(mt.FromExtensions(none))

	out, err := svc.TranslateFile(ctx, tenantID, fileID, "en", "fr", nil, pipeline.TranslatePhases{UseMT: true})
	if err == nil {
		t.Fatalf("TranslateFile succeeded (MT skip %q), want the run to fail", out.MTSkipReason)
	}
	const want = `Machine translation failed: the engine "Mock" uses an integration this server has not installed. Ask your server administrator to install it.`
	if err.Error() != want {
		t.Errorf("err = %q\nwant %q", err.Error(), want)
	}
}
