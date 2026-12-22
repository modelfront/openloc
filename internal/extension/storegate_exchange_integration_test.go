package extension_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// A translate exchange of an integration from the Store asks the gate
// first: refused, it returns the gate's error and the vendor hears
// nothing; allowed, it translates.
func TestIntegrationExchange_StoreGate(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	var calls atomic.Int32
	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in struct{ Texts []string }
		_ = json.NewDecoder(r.Body).Decode(&in)
		_ = json.NewEncoder(w).Encode(extsdk.TranslateResponse{Texts: in.Texts})
	}))
	defer vendor.Close()

	var allow atomic.Bool
	refusal := &extension.StoreAccessError{Msg: "Store access stopped."}
	rt := extension.NewRuntime(vendor.Client(), nil).WithStoreGate(func(context.Context, int64) error {
		if allow.Load() {
			return nil
		}
		return refusal
	})
	svc := extension.NewService(q, file.NewMemoryStore(), nil, rt).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": storeKey.Public().(ed25519.PublicKey)})
	tenant := testutil.SeedTenant(t, q, "Acme")
	zip := exttest.SignedZipOf(t, exttest.MTManifest(t), exttest.MTWasm(t), "1.0.0", storeDev, storeKey, extsign.Statement{}, "store1")
	if _, err := svc.Install(ctx, tenant.ID, nil, zip, extension.Details{}); err != nil {
		t.Fatal(err)
	}
	engine, err := svc.MTEngine(ctx, tenant.ID, extension.Provider("mockmt"), extension.Secrets{Token: "tok"}, vendor.URL, nil)
	if err != nil {
		t.Fatal(err)
	}

	var refused *extension.StoreAccessError
	if _, err := engine.Translate(ctx, "en", "de", extsdk.FormatPlain, []string{"Hello"}); !errors.As(err, &refused) || refused != refusal {
		t.Fatalf("Translate with the gate refusing: err = %v, want the gate's *StoreAccessError", err)
	}
	if n := calls.Load(); n != 0 {
		t.Fatalf("the vendor got %d calls while the gate refused", n)
	}

	allow.Store(true)
	out, err := engine.Translate(ctx, "en", "de", extsdk.FormatPlain, []string{"Hello"})
	if err != nil || len(out) != 1 || out[0] != "Hello" {
		t.Fatalf("Translate with the gate allowing = %v, %v; want [Hello]", out, err)
	}
}
