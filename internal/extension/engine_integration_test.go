package extension_test

import (
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"sync"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/llmdebug"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

type entries struct {
	mu   sync.Mutex
	list []llmdebug.Entry
}

func (r *entries) Record(_ context.Context, e llmdebug.Entry) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.list = append(r.list, e)
}

func (r *entries) last() llmdebug.Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.list[len(r.list)-1]
}

// An engine runs the pre-installed integration by its id and the
// organization's own by ext:<id>, on the organization's sandboxes, against
// the key's endpoint with the key; only the pre-installed one gets the key
// hint, and log entries name the provider as given.
func TestIntegrationEngine_CallsTheProvidersIntegration(t *testing.T) {
	_, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	type request struct{ path, auth, hint string }
	var mu sync.Mutex
	var got []request
	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		got = append(got, request{r.URL.Path, r.Header.Get("Authorization"), r.Header.Get("X-Key-Hint")})
		mu.Unlock()
		switch r.URL.Path {
		case "/v1/complete":
			_ = json.NewEncoder(w).Encode(extsdk.CompleteResponse{Text: "ok"})
		case "/v1/models":
			_ = json.NewEncoder(w).Encode(map[string]any{"models": []extsdk.Model{{ID: "m1"}}})
		default:
			w.WriteHeader(http.StatusUnauthorized)
		}
	}))
	defer vendor.Close()

	rec := &entries{}
	rt := extension.NewRuntime(vendor.Client(), rec).WithSandboxes(extension.NewSandboxes(2, 4))
	svc := extension.NewService(q, file.NewMemoryStore(), nil, rt).
		WithTrustedKeys(map[string]ed25519.PublicKey{"store1": storeKey.Public().(ed25519.PublicKey)})
	acme := testutil.SeedTenant(t, q, "Acme")
	beta := testutil.SeedTenant(t, q, "Beta")
	// Acme's own install comes first: an upload may not take a pre-installed id.
	if _, err := svc.Install(ctx, acme.ID, nil, exttest.AIZip(t, nil), extension.Details{}); err != nil {
		t.Fatal(err)
	}
	zip := exttest.SignedZipOf(t, exttest.AIManifest(t), exttest.AIWasm(t), "1.0.0", storeDev, storeKey,
		extsign.Statement{Preinstalled: true, DeveloperName: "Example Inc."}, "store1")
	if _, err := svc.InstallPreinstalled(ctx, pinDir(t, "mockai", "1.0.0", zip)); err != nil {
		t.Fatal(err)
	}

	key := extension.EngineKey{Token: "tok-1234", BaseURL: vendor.URL + "/v1", KeyHint: "1234"}
	in := extsdk.CompleteRequest{Model: "m", User: "u", MaxTokens: 10}
	own := extension.Provider("mockai")
	for _, p := range []string{"mockai", own} {
		out, err := svc.Complete(ctx, acme.ID, p, key, in, llmdebug.Entry{Kind: "translate", Provider: p, Model: "m"})
		if err != nil || out.Text != "ok" {
			t.Fatalf("Complete %s = %+v, %v", p, out, err)
		}
		if e := rec.last(); e.Kind != "translate" || e.Provider != p || e.Model != "m" {
			t.Errorf("Complete %s logged %s/%s/%s, want the caller's entry", p, e.Kind, e.Provider, e.Model)
		}
	}
	want := []request{{"/v1/complete", "Bearer tok-1234", "1234"}, {"/v1/complete", "Bearer tok-1234", ""}}
	if !slices.Equal(got, want) {
		t.Fatalf("vendor got %+v, want %+v", got, want)
	}
	if tenants := extension.SandboxTenants(rt); !slices.Equal(tenants, []int64{acme.ID}) {
		t.Fatalf("sandboxes of %v, want only Acme's %d", tenants, acme.ID)
	}

	if _, err := svc.Complete(ctx, beta.ID, own, key, in, llmdebug.Entry{}); !errors.Is(err, extension.ErrNotInstalled) {
		t.Fatalf("Beta calling Acme's integration: err = %v, want not installed", err)
	}

	models, err := svc.Models(ctx, acme.ID, "mockai", key, nil)
	if err != nil || len(models) != 1 || models[0].ID != "m1" {
		t.Fatalf("Models = %+v, %v; want the vendor's m1", models, err)
	}
	if e := rec.last(); e.Kind != llmdebug.KindExtension || e.Provider != "mockai" {
		t.Errorf("Models logged %s/%s, want extension/mockai", e.Kind, e.Provider)
	}

	var ce *extension.CallError
	if err := svc.CheckEngineKey(ctx, acme.ID, "mockai", key); !errors.As(err, &ce) || ce.Kind != extsdk.ErrorAuth {
		t.Fatalf("CheckEngineKey on a vendor 401: err = %v, want an auth error", err)
	}
}
