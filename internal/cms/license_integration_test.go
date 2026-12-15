package cms_test

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/extension/exttest"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
)

const cmsLicense = "cms-lic-4Hq8"

func (f *fixture) license() string {
	f.cms.mu.Lock()
	defer f.cms.mu.Unlock()
	return f.cms.lastLicense
}

// A connection's license key reaches the content system on check_key and on
// a sync, is stored encrypted and never returned. An edit without the field
// keeps it, "" clears it, and another tenant cannot touch it. A connector
// that does not ask for one refuses it.
func TestIntegrationCMSConnectionLicenseKey(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	f := newFixture(t, pool, q, "license")
	other := newFixture(t, pool, q, "licenseother")

	in := f.input("Site")
	in["license_key"] = cmsLicense
	rec := f.do(t, http.MethodPost, "/api/integrations/connections", in, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	if strings.Contains(rec.Body.String(), cmsLicense) || !strings.Contains(rec.Body.String(), `"has_license_key":true`) {
		t.Fatalf("create must flag the license key without returning it: %s", rec.Body.String())
	}
	c := testutil.DecodeData[connResp](t, rec)
	if got := f.license(); got != cmsLicense {
		t.Errorf("check_key sent license %q, want %q", got, cmsLicense)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM cms_connections WHERE id = $1 AND license_key_encrypted IS NOT NULL AND license_key_encrypted NOT LIKE '%' || $2 || '%'`, c.ID, cmsLicense); n != 1 {
		t.Errorf("license key not stored as ciphertext (%d rows)", n)
	}

	f.syncNow(t, c.ID)
	if got := f.license(); got != cmsLicense {
		t.Errorf("a sync sent license %q, want %q", got, cmsLicense)
	}
	rec = f.do(t, http.MethodGet, "/api/integrations/connections", nil, f.pm, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if strings.Contains(rec.Body.String(), cmsLicense) {
		t.Fatalf("the list carries the license key: %s", rec.Body.String())
	}

	path := fmt.Sprintf("/api/integrations/connections/%d", c.ID)
	clear := f.input("Site")
	clear["token"], clear["license_key"] = "", ""
	rec = testutil.DoRequestWithRole(t, other.router, http.MethodPatch, path, clear, other.owner.ID, other.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNotFound)

	keep := f.input("Website")
	keep["token"] = ""
	rec = f.do(t, http.MethodPatch, path, keep, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"has_license_key":true`) {
		t.Errorf("an edit without license_key dropped it: %s", rec.Body.String())
	}
	if got := f.license(); got != cmsLicense {
		t.Errorf("the edit's check sent license %q, want the saved %q", got, cmsLicense)
	}

	rec = f.do(t, http.MethodPatch, path, clear, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"has_license_key":false`) {
		t.Errorf("license_key \"\" did not clear it: %s", rec.Body.String())
	}
	f.syncNow(t, c.ID)
	if got := f.license(); got != "" {
		t.Errorf("after clearing, a sync sent license %q, want none", got)
	}

	// The same connector without a license_key setting refuses one.
	rec = testutil.DoFileUploadWithRole(t, f.router, "/api/ai/extensions", "mockcms.zip",
		string(exttest.ConnectorZipWithout(t, extsdk.SettingLicenseKey)), f.owner.ID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusCreated)
	set := f.input("Website")
	set["token"], set["license_key"] = "", cmsLicense
	rec = f.do(t, http.MethodPatch, path, set, f.owner, "owner")
	testutil.AssertStatus(t, rec, http.StatusBadRequest)
	if !strings.Contains(rec.Body.String(), `"field":"license_key"`) {
		t.Errorf("want a license_key field error, got %s", rec.Body.String())
	}
}
