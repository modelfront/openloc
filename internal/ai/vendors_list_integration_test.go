package ai_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"sync"
	"testing"
	"time"

	"openloc/internal/extension"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// heldModels holds every models call until want calls have arrived, so they
// answer only if they run side by side. A call still held after holdCap
// fails, like a vendor that does not answer; holdCap stays under the
// catalog's 3 s fetch limit, so the failure is the stub's.
type heldModels struct {
	*testutil.FakeEngines
	want    int
	mu      sync.Mutex
	arrived int
	all     chan struct{}
}

const holdCap = 2 * time.Second

func newHeldModels(want int) *heldModels {
	return &heldModels{FakeEngines: &testutil.FakeEngines{}, want: want, all: make(chan struct{})}
}

func (h *heldModels) Models(ctx context.Context, tenantID int64, provider string, key extension.EngineKey, ds []extsdk.Deployment) ([]extsdk.Model, error) {
	h.mu.Lock()
	h.arrived++
	if h.arrived == h.want {
		close(h.all)
	}
	h.mu.Unlock()
	select {
	case <-h.all:
	case <-time.After(holdCap):
		return nil, errors.New("held: the other model lists were not asked at the same time")
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	return h.FakeEngines.Models(ctx, tenantID, provider, key, ds)
}

// The Integrations list fetches the model lists of every vendor with a key,
// and the models of the Azure deployments, on a cold cache, all at once: the
// wait is the slowest one's, not the sum of them all.
func TestIntegrationAIVendors_ModelListsAskedAtOnce(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	enc := newEncryptor(t)
	tenant := testutil.SeedTenant(t, q, "Slow vendors")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@test.com", "pass", "owner")
	providers := []string{"openai", "claude", "gemini"}
	for _, p := range providers {
		testutil.SeedAIVendorToken(t, q, tenant.ID, p, "prod", encryptKey(t, enc, "sk-"+p))
	}
	// An Azure connection: its deployments' models come from the Azure
	// integration too. Made on another router, so the list's cache is cold.
	rec := testutil.DoRequestWithRole(t, apptest.NewTestRouter(pool), "POST", "/api/ai/vendors/azure/connections", map[string]any{
		"name": "Acme", "base_url": "https://acme.openai.azure.com",
		"deployments": []map[string]string{{"name": "prod-gpt5", "base_model": "gpt-5"}},
	}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	// Three vendors' lists and the Azure deployments' models.
	router := apptest.NewTestRouterWithCatalog(pool, nil, "", testutil.TestAICatalogWith(pool, newHeldModels(len(providers)+1)))

	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, owner.ID, tenant.ID, "owner")
	if rec.Code != http.StatusOK {
		t.Fatalf("list: %d %s", rec.Code, rec.Body)
	}
	var resp struct {
		Data []struct {
			Provider string `json:"provider"`
			Models   []struct {
				ID string `json:"id"`
			} `json:"models"`
			Connections []struct {
				Models []struct {
					ID string `json:"id"`
				} `json:"models"`
			} `json:"connections"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	withModels := map[string]bool{}
	for _, v := range resp.Data {
		withModels[v.Provider] = len(v.Models) > 0
		if v.Provider == "azure" {
			withModels["azure"] = len(v.Connections) == 1 && len(v.Connections[0].Models) == 1
		}
	}
	providers = append(providers, "azure")
	// A list asked on its own is held until it fails, so it lists nothing.
	for _, p := range providers {
		if !withModels[p] {
			t.Errorf("%s lists no models: its list was not asked at the same time as the others", p)
		}
	}
}
