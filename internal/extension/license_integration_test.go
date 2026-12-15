package extension_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"openloc/internal/extension"
	"openloc/internal/extension/exttest"
	"openloc/internal/file"
	"openloc/internal/secrets"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/extsdk"
)

// revokedLicense is a license key the fake vendor refuses on check_key.
const revokedLicense = "revoked-license"

// licenseVendor is a fake vendor that records the license key and token each
// request carries, and echoes the license key back in its body.
type licenseVendor struct {
	srv  *httptest.Server
	mu   sync.Mutex
	seen []string // "<path> <token> <license>"
}

func newLicenseVendor(t *testing.T) *licenseVendor {
	v := &licenseVendor{}
	v.srv = httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		lic := r.Header.Get("X-License-Key")
		v.mu.Lock()
		v.seen = append(v.seen, r.URL.Path+" "+r.URL.Query().Get("token")+" "+lic)
		v.mu.Unlock()
		if r.URL.Path == "/check" {
			if lic == revokedLicense {
				http.Error(w, "license revoked", http.StatusUnauthorized)
				return
			}
			w.Write([]byte(`{"license":"` + lic + `"}`))
			return
		}
		var rows []extsdk.PredictRow
		if err := json.NewDecoder(r.Body).Decode(&rows); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		out := extsdk.PredictResponse{Rows: make([]extsdk.PredictResult, len(rows))}
		for i, row := range rows {
			c := "license " + lic
			out.Rows[i] = extsdk.PredictResult{ID: row.ID, Approved: true, Comment: &c}
		}
		json.NewEncoder(w).Encode(out)
	}))
	t.Cleanup(v.srv.Close)
	return v
}

func (v *licenseVendor) last() string {
	v.mu.Lock()
	defer v.mu.Unlock()
	if len(v.seen) == 0 {
		return ""
	}
	return v.seen[len(v.seen)-1]
}

type tokenResp struct {
	ID            int64 `json:"id"`
	HasLicenseKey bool  `json:"has_license_key"`
}

func decodeToken(t *testing.T, rec *httptest.ResponseRecorder) tokenResp {
	t.Helper()
	var out struct {
		Data tokenResp `json:"data"`
	}
	testutil.DecodeJSON(t, rec, &out)
	return out.Data
}

const testLicense = "lic-7f3Q9zX2"

// A license key saved on an extension key reaches the vendor through
// {{secret.license_key}} on check_key and predict, is stored encrypted and is
// never returned by the API. An update without the field keeps it; "" clears
// it. Another tenant cannot change it.
func TestIntegrationExtensionLicenseKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()

	vendor := newLicenseVendor(t)
	store := file.NewMemoryStore()
	router := apptest.NewTestRouterWithExtensions(pool, store, vendor.srv.Client())
	tenant := testutil.SeedTenant(t, q, "LicenseCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@license.test", "pass", "owner")
	other := testutil.SeedTenant(t, q, "LicenseOtherCo")
	otherOwner := testutil.SeedUserWithRole(t, q, other.ID, "owner@licenseother.test", "pass", "owner")

	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockqe.zip", string(exttest.Zip(t, nil)), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/connections",
		map[string]any{"name": "Vendor", "base_url": vendor.srv.URL}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	connID := decodeToken(t, rec).ID

	// Create: check_key runs with the license key.
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/tokens",
		map[string]any{"name": "Main", "api_key": "tok-1", "license_key": testLicense, "connection_id": connID},
		owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if strings.Contains(rec.Body.String(), testLicense) {
		t.Fatalf("the create response returns the license key: %s", rec.Body.String())
	}
	tok := decodeToken(t, rec)
	if !tok.HasLicenseKey {
		t.Error("has_license_key = false after saving one")
	}
	if got := vendor.last(); got != "/check tok-1 "+testLicense {
		t.Errorf("check_key request = %q, want the token and the license key", got)
	}

	// Stored encrypted, never returned by the list.
	var stored string
	if err := pool.QueryRow(ctx, `SELECT license_key_encrypted FROM ai_vendor_tokens WHERE id = $1`, tok.ID).Scan(&stored); err != nil {
		t.Fatal(err)
	}
	if stored == "" || strings.Contains(stored, testLicense) {
		t.Errorf("license_key_encrypted = %q, want ciphertext", stored)
	}
	rec = testutil.DoRequestWithRole(t, router, "GET", "/api/ai/vendors", nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), testLicense) || !strings.Contains(rec.Body.String(), `"has_license_key":true`) {
		t.Errorf("vendor list must flag the license key without returning it: %s", rec.Body.String())
	}

	predictLicense := func() string {
		t.Helper()
		enc, err := secrets.NewEncryptor(testutil.TestAISecretsKey)
		if err != nil {
			t.Fatal(err)
		}
		pred, err := extension.NewService(q, store, enc, extension.NewRuntime(vendor.srv.Client(), nil)).PredictorForToken(ctx, tenant.ID, tok.ID)
		if err != nil {
			t.Fatalf("PredictorForToken: %v", err)
		}
		out, err := pred.Predict(ctx, "en", "de", extsdk.PredictMeta{}, []extsdk.PredictRow{{ID: "1", Source: "a", Target: "b"}})
		if err != nil {
			t.Fatalf("predict: %v", err)
		}
		// The vendor echoed the key; the module got it redacted.
		if len(out.Rows) != 1 || out.Rows[0].Comment == nil || strings.Contains(*out.Rows[0].Comment, testLicense) {
			t.Errorf("the module saw the license key in the vendor's answer: %+v", out.Rows)
		}
		got := vendor.last()
		if !strings.HasPrefix(got, "/predict tok-1 ") {
			t.Fatalf("predict request = %q", got)
		}
		return strings.TrimPrefix(got, "/predict tok-1 ")
	}
	if got := predictLicense(); got != testLicense {
		t.Errorf("predict sent license %q, want %q", got, testLicense)
	}

	// Another tenant cannot touch the key.
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/ext:mockqe/tokens/%d", tok.ID),
		map[string]any{"name": "Main", "license_key": ""}, otherOwner.ID, other.ID, "owner")
	if rec.Code == http.StatusOK {
		t.Fatalf("another tenant updated the key: %s", rec.Body.String())
	}
	if got := predictLicense(); got != testLicense {
		t.Errorf("after the other tenant's update, predict sent license %q, want %q", got, testLicense)
	}

	// An update without the field keeps the license key.
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/ext:mockqe/tokens/%d", tok.ID),
		map[string]any{"name": "Renamed"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !decodeToken(t, rec).HasLicenseKey {
		t.Error("an update without license_key dropped the saved one")
	}
	if got := predictLicense(); got != testLicense {
		t.Errorf("after a rename, predict sent license %q, want %q", got, testLicense)
	}

	// A new license key alone is checked with the saved token before it is
	// kept; one the vendor refuses leaves the saved key as it was.
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/ext:mockqe/tokens/%d", tok.ID),
		map[string]any{"name": "Renamed", "license_key": "lic-2"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if got := vendor.last(); got != "/check tok-1 lic-2" {
		t.Errorf("check_key for a new license key = %q, want the saved token and the new key", got)
	}
	if got := predictLicense(); got != "lic-2" {
		t.Errorf("after a new license key, predict sent license %q, want lic-2", got)
	}
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/ext:mockqe/tokens/%d", tok.ID),
		map[string]any{"name": "Renamed", "license_key": revokedLicense}, owner.ID, tenant.ID, "owner")
	if rec.Code == http.StatusOK {
		t.Fatalf("a license key the vendor refuses was saved: %s", rec.Body.String())
	}
	if got := predictLicense(); got != "lic-2" {
		t.Errorf("after a refused license key, predict sent license %q, want lic-2", got)
	}

	// "" clears it; the placeholder then fills with nothing.
	rec = testutil.DoRequestWithRole(t, router, "PATCH", fmt.Sprintf("/api/ai/vendors/ext:mockqe/tokens/%d", tok.ID),
		map[string]any{"name": "Renamed", "license_key": ""}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if decodeToken(t, rec).HasLicenseKey {
		t.Error("license_key \"\" did not clear the saved one")
	}
	if got := predictLicense(); got != "" {
		t.Errorf("after clearing, predict sent license %q, want none", got)
	}
}

// An extension that does not declare license_key refuses one.
func TestIntegrationExtensionLicenseKeyNotDeclared(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()

	router := apptest.NewTestRouterWithExtensions(pool, file.NewMemoryStore(), nil)
	tenant := testutil.SeedTenant(t, q, "NoLicenseCo")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@nolicense.test", "pass", "owner")

	manifestJSON := exttest.WithoutSetting(t, exttest.Manifest(t), extsdk.SettingLicenseKey)
	rec := testutil.DoFileUploadWithRole(t, router, "/api/ai/extensions", "mockqe.zip", string(exttest.Zip(t, manifestJSON)), owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/connections",
		map[string]any{"name": "Local"}, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	connID := decodeToken(t, rec).ID

	rec = testutil.DoRequestWithRole(t, router, "POST", "/api/ai/vendors/ext:mockqe/tokens",
		map[string]any{"name": "Main", "api_key": "tok-1", "license_key": testLicense, "connection_id": connID},
		owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), "license_key") {
		t.Errorf("want a license_key field error, got %s", rec.Body.String())
	}
	var n int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM ai_vendor_tokens t JOIN ai_vendors v ON v.id = t.vendor_id WHERE v.tenant_id = $1`, tenant.ID).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Errorf("%d keys saved after a refused license key, want 0", n)
	}
}
