package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A vendor's member working the task replies to the client's comment thread,
// resolves it and reopens it. The client sees the vendor org as the one who
// resolved it, never the member.
func TestIntegrationVendorMemberResolvesCommentThread(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	comments := fmt.Sprintf("/api/translations/%d/comments", f.translationID)

	r := f.as(t, f.owner, f.client, "owner", "POST", comments, map[string]any{"content": "Please check the term"})
	want(t, "the client's comment", r, http.StatusCreated)
	var root struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &root); err != nil {
		t.Fatal(err)
	}
	thread := fmt.Sprintf("%s/%d", comments, root.Data.ID)

	want(t, "the member's reply", f.as(t, f.vLing, f.vendor, "linguist", "POST", comments,
		map[string]any{"content": "Fixed", "parent_id": root.Data.ID}), http.StatusCreated)
	want(t, "the member resolves", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/resolve", nil), http.StatusNoContent)

	r = f.as(t, f.owner, f.client, "owner", "GET", comments, nil)
	want(t, "the client's list", r, http.StatusOK)
	if !strings.Contains(r.body, `"resolved_by_name":"Vendor One"`) || strings.Contains(r.body, "Vera Vendor") {
		t.Errorf("the client must see the vendor org resolve the thread, never its member: %s", r.body)
	}
	r = f.as(t, f.vLing, f.vendor, "linguist", "GET", comments, nil)
	want(t, "the member's list", r, http.StatusOK)
	if !strings.Contains(r.body, `"resolved_by_name":"Vera Vendor"`) {
		t.Errorf("the member sees their own name on the thread they resolved: %s", r.body)
	}

	want(t, "the member reopens", f.as(t, f.vLing, f.vendor, "linguist", "POST", thread+"/reopen", nil), http.StatusNoContent)
	r = f.as(t, f.owner, f.client, "owner", "GET", comments, nil)
	want(t, "the client's list after reopen", r, http.StatusOK)
	if strings.Contains(r.body, `"resolved_by_name":"Vendor One"`) {
		t.Errorf("the reopened thread must carry no resolved state: %s", r.body)
	}
}

// A vendor org is mentioned as the org: the client never sees its people in
// the list, and the mention rings the bells of the vendor's people on the
// job (its member with the task, its admins and project managers) in the
// vendor org. A reply tells the thread across both orgs, naming a vendor's
// member to the client as the vendor.
func TestIntegrationVendorCommentMentionsAndReplies(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	comments := fmt.Sprintf("/api/translations/%d/comments", f.translationID)

	r := f.as(t, f.owner, f.client, "owner", "GET", comments+"/mentionable", nil)
	want(t, "the client's mention list", r, http.StatusOK)
	vendorEntry := fmt.Sprintf(`{"kind":"vendor","id":%d,"name":"Vendor One"}`, f.vendor.ID)
	if !strings.Contains(r.body, vendorEntry) || strings.Contains(r.body, "Vera Vendor") {
		t.Fatalf("the client may mention the vendor as the org, never its member: %s", r.body)
	}

	// The vendor's member with the task opens the same list, in the client's
	// org: the client's people by name, its own org as the org, no emails.
	r = f.as(t, f.vLing, f.vendor, "linguist", "GET", comments+"/mentionable", nil)
	want(t, "the vendor member's mention list", r, http.StatusOK)
	wantList := fmt.Sprintf(`{"data":[{"kind":"user","id":%d,"name":"Olga Owner"},%s]}`, f.owner.ID, vendorEntry)
	if strings.TrimSpace(r.body) != wantList {
		t.Fatalf("the vendor member's mention list = %s, want %s", r.body, wantList)
	}

	r = f.as(t, f.owner, f.client, "owner", "POST", comments, map[string]any{"content": fmt.Sprintf("@[vendor:%d] please look", f.vendor.ID)})
	want(t, "the mention", r, http.StatusCreated)
	var root struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &root); err != nil {
		t.Fatal(err)
	}
	wantPeople := []int64{f.vAdmin.ID, f.vPM.ID, f.vLing.ID}
	got := f.commentNotices(t, f.vendor.ID, len(wantPeople))
	for _, id := range wantPeople {
		if got[id] != "comment_mention" {
			t.Errorf("vendor person %d: want a mention notice in the vendor org, got %v", id, got)
		}
	}
	if len(got) != len(wantPeople) {
		t.Errorf("only the vendor's people on the job hear: %v", got)
	}

	want(t, "the project manager's reply", f.as(t, f.vPM, f.vendor, "project_manager", "POST", comments,
		map[string]any{"content": "On it", "parent_id": root.Data.ID}), http.StatusCreated)
	var preview string
	testutil.WaitFor(t, func() bool {
		err := f.pool.QueryRow(context.Background(), `SELECT body_preview FROM notifications
			WHERE tenant_id = $1 AND user_id = $2 AND event_type = 'comment_reply'`, f.client.ID, f.owner.ID).Scan(&preview)
		return err == nil
	}, "the owner's reply notice")
	if !strings.HasPrefix(preview, "Vendor One replied") || strings.Contains(preview, "Vera") {
		t.Errorf("the client hears the vendor reply, never its member: %q", preview)
	}
}

// A vendor member who handed the task in can no longer open the segment, so
// a mention of the vendor reaches only its admins and project managers.
func TestIntegrationVendorCommentNoticesSkipHandedInMember(t *testing.T) {
	f := newActingFixture(t)
	f.named(t)
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{})
	want(t, "the member hands the task in", r, http.StatusOK)
	if !strings.Contains(r.body, `"handed_in"`) {
		t.Fatalf("the member's completion was not a hand-in: %s", r.body)
	}

	want(t, "the mention", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/translations/%d/comments", f.translationID),
		map[string]any{"content": fmt.Sprintf("@[vendor:%d] one more thing", f.vendor.ID)}), http.StatusCreated)
	got := f.commentNotices(t, f.vendor.ID, 2)
	if got[f.vAdmin.ID] != "comment_mention" || got[f.vPM.ID] != "comment_mention" {
		t.Errorf("the vendor's managers must hear: %v", got)
	}
	if _, ok := got[f.vLing.ID]; ok {
		t.Errorf("the member who handed the task in must not get the comment: %v", got)
	}
}

// commentNotices waits for at least n comment notices in org, then returns
// each recipient's event type.
func (f actingFixture) commentNotices(t *testing.T, org int64, n int) map[int64]string {
	t.Helper()
	out := map[int64]string{}
	read := func() bool {
		rows, err := f.pool.Query(context.Background(),
			`SELECT user_id, event_type FROM notifications WHERE tenant_id = $1 AND event_type LIKE 'comment_%'`, org)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		clear(out)
		for rows.Next() {
			var id int64
			var typ string
			if err := rows.Scan(&id, &typ); err != nil {
				t.Fatal(err)
			}
			out[id] = typ
		}
		return len(out) >= n
	}
	testutil.WaitFor(t, read, "comment notices")
	testutil.Settle()
	read()
	return out
}
