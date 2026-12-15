package vendorwork_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// onlineOnlyDownloads are the requests that take a file of the task's job
// out of the app, or bring one back from offline work.
func (f actingFixture) onlineOnlyDownloads() map[string][2]string {
	return map[string][2]string{
		"the translated file":    {"GET", fmt.Sprintf("/api/jobs/%d/export", f.job.ID)},
		"the bilingual XLIFF":    {"GET", fmt.Sprintf("/api/jobs/%d/export?format=xliff", f.job.ID)},
		"the file's translation": {"GET", fmt.Sprintf("/api/files/%d/export?lang=de", f.fileID)},
		"the original file":      {"GET", fmt.Sprintf("/api/files/%d/download", f.fileID)},
		"the XLIFF re-import":    {"POST", fmt.Sprintf("/api/files/%d/reimport-xliff?lang=de", f.fileID)},
		"the file re-import":     {"POST", fmt.Sprintf("/api/files/%d/reimport?lang=de", f.fileID)},
		"the job's QA report":    {"POST", fmt.Sprintf("/api/jobs/%d/qa-report/export", f.job.ID)},
		"the editor's QA report": {"POST", fmt.Sprintf("/api/projects/%d/editor/qa-report/export?jobs=%d", f.project.ID, f.job.ID)},
	}
}

func (f actingFixture) setOnlineOnly(t *testing.T, on bool) {
	t.Helper()
	r := f.as(t, f.owner, f.client, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/online-only", f.vendor.ID), map[string]bool{"online_only": on})
	want(t, "the client's switch", r, http.StatusOK)
	var got struct {
		Data struct {
			OnlineOnly bool `json:"online_only"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.Data.OnlineOnly != on {
		t.Fatalf("the switch answered %s, want online_only %v", r.body, on)
	}
}

// A client keeps a vendor's work online: every download of the task's job
// and the XLIFF re-import refuse the vendor's linguist, admin and project
// manager, while the editor works on. The client itself still downloads, and
// the vendor downloads again once the client switches it off.
func TestIntegrationVendorOnlineOnlyRefusesDownloads(t *testing.T) {
	f := newActingFixture(t)
	members := []struct {
		label string
		user  db.User
		role  string
	}{{"the linguist", f.vLing, "linguist"}, {"the admin", f.vAdmin, "admin"}, {"the project manager", f.vPM, "project_manager"}}
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	xliff := fmt.Sprintf("/api/jobs/%d/export?format=xliff", f.job.ID)

	want(t, "the XLIFF before the switch", f.as(t, f.vLing, f.vendor, "linguist", "GET", xliff, nil), http.StatusOK)

	f.setOnlineOnly(t, true)
	for _, m := range members {
		for label, req := range f.onlineOnlyDownloads() {
			wantRefused(t, m.label+": "+label, f.as(t, m.user, f.vendor, m.role, req[0], req[1], nil), "vendor_online_only")
		}
		want(t, m.label+" opens the editor", f.as(t, m.user, f.vendor, m.role, "GET", index, nil), http.StatusOK)
	}
	want(t, "the client's own XLIFF", f.as(t, f.owner, f.client, "owner", "GET", xliff, nil), http.StatusOK)

	f.setOnlineOnly(t, false)
	want(t, "the XLIFF after the switch", f.as(t, f.vLing, f.vendor, "linguist", "GET", xliff, nil), http.StatusOK)
	for label, req := range f.onlineOnlyDownloads() {
		if r := f.as(t, f.vLing, f.vendor, "linguist", req[0], req[1], nil); errCode(r) == "vendor_online_only" {
			t.Errorf("%s after the switch: still refused: %s", label, r.body)
		}
	}
}

// Only the client's owners and admins set the switch, for their own vendor
// orgs; the Vendors list and the vendor's /api/auth/me show it.
func TestIntegrationVendorOnlineOnlySwitch(t *testing.T) {
	f := newVendorFixture(t)
	path := fmt.Sprintf("/api/vendor-orgs/%d/online-only", f.vendor.ID)
	on := map[string]bool{"online_only": true}
	stored := func() bool {
		t.Helper()
		r := f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs", nil)
		want(t, "the Vendors list", r, http.StatusOK)
		var list struct {
			Data []struct {
				ID         int64 `json:"id"`
				OnlineOnly bool  `json:"online_only"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &list); err != nil {
			t.Fatal(err)
		}
		for _, v := range list.Data {
			if v.ID == f.vendor.ID {
				return v.OnlineOnly
			}
		}
		t.Fatalf("the vendor is not on the list: %s", r.body)
		return false
	}
	if stored() {
		t.Fatal("a vendor is online only by default")
	}

	want(t, "no value", f.as(t, f.owner, f.client, "owner", "PUT", path, map[string]any{}), http.StatusBadRequest)
	wantRefused(t, "the vendor itself", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", path, on), "vendor_org_restricted")
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.test", "pw", "project_manager")
	want(t, "the client's project manager", f.as(t, pm, f.client, "project_manager", "PUT", path, on), http.StatusForbidden)
	want(t, "another client's vendor", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/vendor-orgs/%d/online-only", f.otherVendor.ID), on), http.StatusNotFound)
	if stored() {
		t.Fatal("a refused request switched the vendor to online only")
	}

	want(t, "the client's owner", f.as(t, f.owner, f.client, "owner", "PUT", path, on), http.StatusOK)
	if !stored() {
		t.Fatal("the Vendors list does not show the vendor online only")
	}
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/auth/me", nil)
	var me struct {
		Data struct {
			OnlineOnly *bool `json:"vendor_online_only"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &me); err != nil || me.Data.OnlineOnly == nil || !*me.Data.OnlineOnly {
		t.Errorf("the vendor's /api/auth/me = %d %s, want vendor_online_only true", r.code, r.body)
	}
}
