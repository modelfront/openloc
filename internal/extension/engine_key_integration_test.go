package extension_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An organization's own engine integration (mt_engine or ai_engine, not a
// reviewer) is an AI vendor like a QE one: an owner uploads it, adds an
// endpoint and a key, and the key is checked by the integration's own
// check_key and saved, and it is listed as a connected AI vendor. An uploaded
// MT engine then backs an MT engine.
func TestIntegrationUploadedEngineTakesAKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	// The fake vendor accepts every key on /check, the request both mocks'
	// check_key send.
	vendor := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/check" {
			http.NotFound(w, r)
			return
		}
		w.WriteHeader(http.StatusOK)
	}))
	defer vendor.Close()

	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), vendor.Client())
	tenant := testutil.SeedTenant(t, q, "EngineCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@engine.test", "pass", "owner")

	for _, c := range []struct {
		id  string
		zip []byte
	}{
		{"mockmt", exttest.MTZip(t, nil)},
		{"mockai", exttest.AIZip(t, nil)},
	} {
		t.Run(c.id, func(t *testing.T) {
			rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", c.id+".zip", string(c.zip), owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusCreated)

			provider := "ext:" + c.id
			rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/ai/vendors/"+provider+"/connections",
				map[string]any{"name": "Vendor", "base_url": vendor.URL}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusCreated)
			var conn struct {
				Data struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &conn)

			rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/ai/vendors/"+provider+"/tokens",
				map[string]any{"name": "Main", "api_key": "k-1", "connection_id": conn.Data.ID}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusCreated)
			var tok struct {
				Data struct {
					ID int64 `json:"id"`
				} `json:"data"`
			}
			testutil.DecodeJSON(t, rec, &tok)

			// The integration's page reads its keys from the vendor list.
			if v, ok := listVendors(t, router, owner.ID, tenant.ID)[provider]; !ok || !v.Connected {
				t.Fatalf("%s after its key is saved: listed=%v, entry %+v", provider, ok, v)
			}

			if c.id != "mockmt" {
				return
			}
			rec = testutil.DoRequestWithRole(t, router, http.MethodPost, "/api/mt-engines",
				map[string]any{"name": "Own MT", "engine_type": provider, "token_id": tok.Data.ID}, owner.ID, tenant.ID, "owner")
			testutil.AssertStatus(t, rec, http.StatusCreated)
		})
	}
}
