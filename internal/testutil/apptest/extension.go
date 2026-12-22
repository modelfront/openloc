package apptest

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"net/http"
	"testing"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/ai"
	"openloc/internal/api"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/llmdebug"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// MockExtensionID is the id of the mock QE+APE test extension
// (internal/extension/testdata/mockqe). With no endpoint it approves every
// target, rejects one containing "BAD" and post-edits "FIXME" to "fixed";
// with an endpoint it forwards rows to {endpoint}/predict.
const MockExtensionID = "mockqe"

// NewTestRouterWithExtensions is a router whose extension routes and
// pipeline are live: uploads go to store, and extensions reach their vendors
// with client (nil = the runtime default). Pass an httptest TLS server's
// Client() to let an extension call that server.
//
// Its model catalog lists an organization's own ai_engine integrations
// through their models function, with the saved keys; the pre-installed
// vendors stay on testutil.FakeEngines.
func NewTestRouterWithExtensions(pool *pgxpool.Pool, store file.BlobStore, client *http.Client) chi.Router {
	deps := testDeps(pool, nil, "", ownEnginesCatalog(pool, store, client), store)
	deps.ExtensionHTTPClient = client
	return api.NewRouter(deps)
}

// ownEngines runs an "ext:" provider on the organization's integration and
// every other provider on fake.
type ownEngines struct {
	*testutil.FakeEngines
	ext *extension.Service
}

func (e ownEngines) pick(provider string) ai.Engines {
	if _, own := extension.IDFromProvider(provider); own {
		return e.ext
	}
	return e.FakeEngines
}

func (e ownEngines) Complete(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, in extsdk.CompleteRequest, log llmdebug.Entry) (extsdk.CompleteResponse, error) {
	return e.pick(provider).Complete(ctx, tenantID, provider, key, in, log)
}

func (e ownEngines) Models(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, ds []extsdk.Deployment) ([]extsdk.Model, error) {
	return e.pick(provider).Models(ctx, tenantID, provider, key, ds)
}

func (e ownEngines) CheckSettings(ctx context.Context, tenantID int64, provider, model, baseModel string, settings map[string]any) (string, error) {
	return e.pick(provider).CheckSettings(ctx, tenantID, provider, model, baseModel, settings)
}

func (e ownEngines) CheckEngineKey(ctx context.Context, tenantID int64, provider string, key extension.EngineKey) error {
	return e.pick(provider).CheckEngineKey(ctx, tenantID, provider, key)
}

func (e ownEngines) IsOwnLanguageModel(ctx context.Context, tenantID int64, provider string) (bool, error) {
	return e.ext.IsOwnLanguageModel(ctx, tenantID, provider)
}

func ownEnginesCatalog(pool *pgxpool.Pool, store file.BlobStore, client *http.Client) *ai.Catalog {
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		panic(err)
	}
	q := db.New(pool)
	engines := ownEngines{FakeEngines: &testutil.FakeEngines{}, ext: extension.NewService(q, store, enc, extension.NewRuntime(client, nil))}
	return ai.NewCatalog(engines, ai.NewDBKeyLoader(q, enc), ai.DefaultModelLimit).WithKeyStatus(q)
}

// NewTestRouterWithTrustedKeys is NewTestRouterWithExtensions with marketplace
// keys whose counter-signatures give uploads a trust level.
func NewTestRouterWithTrustedKeys(pool *pgxpool.Pool, store file.BlobStore, keys map[string]ed25519.PublicKey) chi.Router {
	deps := testDeps(pool, nil, "", testutil.TestAICatalog(pool), store)
	deps.ExtensionTrustedKeys = keys
	return api.NewRouter(deps)
}

// InstallMockExtension installs the mock test extension for a tenant into
// store, as an upload does.
func InstallMockExtension(t testing.TB, q db.Querier, store file.BlobStore, tenantID int64) extension.Installed {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatalf("InstallMockExtension encryptor: %v", err)
	}
	inst, err := extension.NewService(q, store, enc, extension.NewRuntime(nil, nil)).
		Install(context.Background(), tenantID, nil, exttest.Zip(t, nil), extension.Details{})
	if err != nil {
		t.Fatalf("InstallMockExtension: %v", err)
	}
	return inst
}

// MockConnectorID is the id of the mock content connector
// (internal/extension/testdata/mockcms). It forwards every call to a fake
// content system at the connection's endpoint.
const MockConnectorID = "mockcms"

// InstallMockConnector installs the mock content connector for a tenant
// into store, as an upload does.
func InstallMockConnector(t testing.TB, q db.Querier, store file.BlobStore, tenantID int64) extension.Installed {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatalf("InstallMockConnector encryptor: %v", err)
	}
	inst, err := extension.NewService(q, store, enc, extension.NewRuntime(nil, nil)).
		Install(context.Background(), tenantID, nil, exttest.ConnectorZip(t), extension.Details{})
	if err != nil {
		t.Fatalf("InstallMockConnector: %v", err)
	}
	return inst
}

// SeedExtension records an installed extension without a stored module:
// enough for validation and vendor lists, not for running it. With no
// capabilities given it can do both QE and APE.
func SeedExtension(t testing.TB, q db.Querier, tenantID int64, extID string, capabilities ...string) db.Extension {
	t.Helper()
	if len(capabilities) == 0 {
		capabilities = []string{extsdk.CapabilityQE, extsdk.CapabilityAPE}
	}
	manifest, err := json.Marshal(extsdk.Manifest{
		ID: extID, Name: extID, Version: "1.0.0", APIVersion: extsdk.APIVersion, Capabilities: capabilities,
		Settings: []extsdk.Setting{{Key: extsdk.SettingToken, Label: "API token", Secret: true}},
		Limits:   extsdk.Limits{BatchSize: 30}, Entry: "extension.wasm",
	})
	if err != nil {
		t.Fatal(err)
	}
	row, err := q.UpsertExtension(context.Background(), db.UpsertExtensionParams{
		TenantID: tenantID, ExtID: extID, Name: extID, Version: "1.0.0", ApiVersion: extsdk.APIVersion,
		Capabilities: capabilities, Manifest: manifest,
		StorageKey: "extensions/seeded/" + extID + ".zip", Sha256: "seeded", Tier: extsign.TierSideloaded,
	})
	if err != nil {
		t.Fatalf("SeedExtension(%q): %v", extID, err)
	}
	return row
}

// ConnectExtension stores an encrypted key for an extension's vendor on a
// connection with the given endpoint ("" = none) and returns the key's id —
// the id an extension engine row carries.
func ConnectExtension(t testing.TB, q db.Querier, tenantID int64, extID, baseURL string) int64 {
	t.Helper()
	enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
	if err != nil {
		t.Fatalf("ConnectExtension encryptor: %v", err)
	}
	encKey, err := enc.Encrypt("test-key")
	if err != nil {
		t.Fatalf("ConnectExtension encrypt: %v", err)
	}
	return testutil.SeedAIVendorTokenBase(t, q, tenantID, extension.Provider(extID), "Default", encKey, baseURL).ID
}
