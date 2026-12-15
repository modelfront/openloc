package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// setLinguistComments sets the client's switch for the fixture's vendor:
// whether the vendor's linguists may write comments the client reads.
func (f vendorFixture) setLinguistComments(t *testing.T, on bool) {
	t.Helper()
	r := f.as(t, f.owner, f.client, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/linguist-comments", f.vendor.ID), map[string]bool{"allowed": on})
	want(t, "the client's comment switch", r, http.StatusOK)
	var got struct {
		Data struct {
			Allowed bool `json:"allowed"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &got); err != nil || got.Data.Allowed != on {
		t.Fatalf("the switch answered %s, want allowed %v", r.body, on)
	}
}

// Only the client's owners and admins set the switch, for their own vendor
// orgs; it is off by default, and the Vendors list and the vendor's
// /api/auth/me show it.
func TestIntegrationVendorLinguistCommentsSwitch(t *testing.T) {
	f := newVendorFixture(t)
	path := fmt.Sprintf("/api/vendor-orgs/%d/linguist-comments", f.vendor.ID)
	on := map[string]bool{"allowed": true}
	stored := func() bool {
		t.Helper()
		r := f.as(t, f.owner, f.client, "owner", "GET", "/api/vendor-orgs", nil)
		want(t, "the Vendors list", r, http.StatusOK)
		var list struct {
			Data []struct {
				ID               int64 `json:"id"`
				LinguistComments *bool `json:"linguist_comments"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &list); err != nil {
			t.Fatal(err)
		}
		for _, v := range list.Data {
			if v.ID == f.vendor.ID {
				if v.LinguistComments == nil {
					t.Fatalf("the Vendors list has no linguist_comments: %s", r.body)
				}
				return *v.LinguistComments
			}
		}
		t.Fatalf("the vendor is not on the list: %s", r.body)
		return false
	}
	shownToVendor := func() bool {
		t.Helper()
		r := f.as(t, f.vLing, f.vendor, "linguist", "GET", "/api/auth/me", nil)
		var me struct {
			Data struct {
				LinguistComments *bool `json:"vendor_linguist_comments"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &me); err != nil || me.Data.LinguistComments == nil {
			t.Fatalf("the vendor's /api/auth/me = %d %s, want vendor_linguist_comments", r.code, r.body)
		}
		return *me.Data.LinguistComments
	}
	if stored() || shownToVendor() {
		t.Fatal("a vendor's linguists reach the client by default")
	}

	want(t, "no value", f.as(t, f.owner, f.client, "owner", "PUT", path, map[string]any{}), http.StatusBadRequest)
	wantRefused(t, "the vendor itself", f.as(t, f.vAdmin, f.vendor, "admin", "PUT", path, on), "vendor_org_restricted")
	pm := testutil.SeedUserWithRole(t, f.q, f.client.ID, "pm@client.test", "pw", "project_manager")
	want(t, "the client's project manager", f.as(t, pm, f.client, "project_manager", "PUT", path, on), http.StatusForbidden)
	want(t, "another client's vendor", f.as(t, f.owner, f.client, "owner", "PUT",
		fmt.Sprintf("/api/vendor-orgs/%d/linguist-comments", f.otherVendor.ID), on), http.StatusNotFound)
	if stored() {
		t.Fatal("a refused request turned the switch on")
	}

	f.setLinguistComments(t, true)
	if !stored() || !shownToVendor() {
		t.Fatal("the switch is on, but the Vendors list or the vendor's /api/auth/me does not show it")
	}
	f.setLinguistComments(t, false)
	if stored() || shownToVendor() {
		t.Fatal("the switch is off again, but the Vendors list or the vendor's /api/auth/me still shows it on")
	}
}

// A linguist's reply that stays with the vendor tells the vendor's admins and
// project managers, who can pass it on, and nobody outside the vendor: not
// the client who asked, and not another vendor who wrote in the thread. A
// manager's reply, which they all read, tells them.
func TestIntegrationVendorOnlyReplyNotifiesTheVendorAlone(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	other, otherAdmin := f.reviewVendor(t)
	question := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Is this the product name?"})
	// The other vendor wrote in the thread, as its reviewer does once the
	// step is theirs.
	if _, err := f.pool.Exec(context.Background(),
		`INSERT INTO segment_comments (translation_id, user_id, content, vendor_tenant_id, parent_id) VALUES ($1, $2, 'We wonder too', $3, $4)`,
		f.translationID, otherAdmin.ID, other.ID, question); err != nil {
		t.Fatal(err)
	}
	replies := func(user, org int64) int { return f.noticeCount(t, user, org, "comment_reply") }

	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "I think so, please confirm", "parent_id": question})
	testutil.WaitFor(t, func() bool {
		return replies(f.vAdmin.ID, f.vendor.ID) == 1 && replies(f.vPM.ID, f.vendor.ID) == 1
	}, "the vendor's managers hear the linguist's reply")
	testutil.Settle()
	if n := replies(f.owner.ID, f.client.ID); n != 0 {
		t.Errorf("the client's owner got %d notices of a reply they cannot read", n)
	}
	if n := replies(otherAdmin.ID, other.ID); n != 0 {
		t.Errorf("another vendor's admin got %d notices of a reply they cannot read", n)
	}
	var leaked int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM notifications n WHERE n.tenant_id <> $1 AND n::text LIKE '%please confirm%'`, f.vendor.ID).Scan(&leaked); err != nil {
		t.Fatal(err)
	}
	if leaked != 0 {
		t.Errorf("%d notices outside the vendor quote its linguist's reply", leaked)
	}

	f.comment(t, f.vPM, f.vendor, "project_manager", map[string]any{"content": "Yes, it is", "parent_id": question})
	testutil.WaitFor(t, func() bool {
		return replies(f.owner.ID, f.client.ID) == 1 && replies(otherAdmin.ID, other.ID) == 1
	}, "the client and the other vendor hear the manager's reply")
}

// The customer API shows the client what the app does: the vendor manager's
// answer in the client's thread and not the linguist's reply, which the
// client cannot answer.
func TestIntegrationV1HidesVendorOnlyReply(t *testing.T) {
	f := newActingFixture(t)
	question := f.comment(t, f.owner, f.client, "owner", map[string]any{"content": "Is this the product name?"})
	reply := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "I think so, please confirm", "parent_id": question})
	answer := f.comment(t, f.vPM, f.vendor, "project_manager", map[string]any{"content": "Yes, it is", "parent_id": question})

	key := testutil.SeedAPIToken(t, f.q, f.client.ID, f.owner.ID, auth.CapabilityWrite, time.Hour)
	path := fmt.Sprintf("/api/v1/jobs/%d/segments/%d/comments", f.job.ID, f.translationID)
	v1 := func(method, path string, body any) *testRec {
		t.Helper()
		rec := testutil.DoRequestWithRawToken(t, f.router, method, path, body, key)
		return &testRec{code: rec.Code, body: rec.Body.String()}
	}
	r := v1("GET", path, nil)
	want(t, "the client's list over the customer API", r, http.StatusOK)
	var list struct {
		Data []struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &list); err != nil {
		t.Fatal(err)
	}
	if len(list.Data) != 2 || list.Data[0].ID != question || list.Data[1].ID != answer {
		t.Fatalf("the customer API lists %s, want the question %d and the manager's answer %d, never the reply %d", r.body, question, answer, reply)
	}
	want(t, "an answer to the hidden reply", v1("POST", path, map[string]any{"content": "What?", "parent_id": reply}), http.StatusNotFound)
}
