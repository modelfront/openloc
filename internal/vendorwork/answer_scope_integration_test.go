package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A vendor that accepted the German job of a file reaches only German: the
// French job of the same file, sent to it but not accepted yet, stays closed
// to its managers for reading, export and writing.
func TestIntegrationVendorUnacceptedLanguageStaysClosed(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE projects SET target_languages = '{de,fr}' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	f.sendToVendor(t, f.translation)
	f.accepted(t, f.translation)
	fr := testutil.SeedJob(t, f.q, f.job.FileID, "fr")
	frTask := testutil.AssignStep(t, f.q, fr.ID, f.translationStep, testutil.WorkflowStepSpec{Status: "in_progress"})
	want(t, "send the French task", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", fr.ID, frTask), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	wantAnswer(t, "the French task", f.answer(t, frTask), "waiting")

	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Hello", 0)
	// A key, as a parsed file gives every segment: the XLIFF export needs it.
	if _, err := f.pool.Exec(ctx, `UPDATE segments SET segment_key = 'u1' WHERE id = $1`, seg.ID); err != nil {
		t.Fatal(err)
	}
	de := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	frRow := testutil.SeedTranslation(t, f.q, seg.ID, "fr", db.TranslationStatusNeedsReview)

	rows := func(lang string) string { return fmt.Sprintf("/api/files/%d/translations?lang=%s", f.job.FileID, lang) }
	export := func(lang string) string {
		return fmt.Sprintf("/api/files/%d/export?lang=%s&format=xliff", f.job.FileID, lang)
	}
	for _, m := range []struct {
		user db.User
		role string
	}{{f.vAdmin, "admin"}, {f.vPM, "project_manager"}} {
		want(t, m.role+" reads German", f.as(t, m.user, f.vendor, m.role, "GET", rows("de"), nil), http.StatusOK)
		want(t, m.role+" reads French", f.as(t, m.user, f.vendor, m.role, "GET", rows("fr"), nil), http.StatusForbidden)
		want(t, m.role+" exports German", f.as(t, m.user, f.vendor, m.role, "GET", export("de"), nil), http.StatusOK)
		want(t, m.role+" exports French", f.as(t, m.user, f.vendor, m.role, "GET", export("fr"), nil), http.StatusForbidden)
	}

	batch := func(id int64) *testRec {
		return f.as(t, f.vPM, f.vendor, "project_manager", "PUT", fmt.Sprintf("/api/files/%d/translations/batch-draft", f.job.FileID),
			map[string]any{"fixes": []map[string]any{{"translation_id": id, "human_text": "Bonjour"}}})
	}
	r := batch(frRow.ID)
	want(t, "a French draft", r, http.StatusOK)
	if !strings.Contains(r.body, fmt.Sprintf(`"rejected":[%d]`, frRow.ID)) {
		t.Errorf("the French draft was not rejected: %s", r.body)
	}
	var text *string
	if err := f.pool.QueryRow(ctx, `SELECT active_text FROM translations WHERE id = $1`, frRow.ID).Scan(&text); err != nil {
		t.Fatal(err)
	}
	if text != nil && *text == "Bonjour" {
		t.Error("the vendor wrote the French row it has not accepted")
	}
	r = batch(de.ID)
	want(t, "a German draft", r, http.StatusOK)
	if !strings.Contains(r.body, `"rejected":[]`) {
		t.Errorf("the German draft was rejected: %s", r.body)
	}
}

// jobStep is the part of a job's step that says how its vendor answered.
type jobStep struct {
	ID                   int64   `json:"id"`
	VendorAnswer         *string `json:"vendor_answer"`
	VendorSentAt         *string `json:"vendor_sent_at"`
	VendorSentBy         *int64  `json:"vendor_sent_by"`
	VendorDeclinedBy     *int64  `json:"vendor_declined_by"`
	VendorDeclineReason  *string `json:"vendor_decline_reason"`
	DeclinedByVendorName string  `json:"declined_by_vendor_name"`
}

func (f vendorFixture) jobSteps(t *testing.T, u db.User, tenant db.Tenant, role string) map[int64]jobStep {
	t.Helper()
	r := f.as(t, u, tenant, role, "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, role+"'s job steps", r, http.StatusOK)
	var body struct {
		Data []jobStep `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	out := map[int64]jobStep{}
	for _, s := range body.Data {
		out[s.ID] = s
	}
	return out
}

// How a vendor answered a task, and who sent it, is between the client and
// that vendor: another vendor working the same job sees neither, in the job's
// steps or the job itself.
func TestIntegrationVendorAnswerStaysWithItsVendor(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	want(t, "decline", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/decline",
		map[string]any{"task_ids": []int64{f.translation}, "reason": "Booked solid"}), http.StatusOK)
	other := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Three")
	otherAdmin := testutil.SeedUserWithRole(t, f.q, other.ID, "admin@three.test", "pw", "admin")
	want(t, "send the review", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": other.ID}), http.StatusOK)
	want(t, "accept the review", f.as(t, otherAdmin, other, "admin", "POST", "/api/vendor-work/tasks/accept",
		map[string]any{"task_ids": []int64{f.review}}), http.StatusOK)

	client := f.jobSteps(t, f.owner, f.client, "owner")
	declined := client[f.translation]
	if deref(declined.VendorAnswer) != "declined" || deref(declined.VendorDeclineReason) != "Booked solid" ||
		declined.DeclinedByVendorName != "Vendor One" || declined.VendorDeclinedBy == nil || declined.VendorSentAt == nil {
		t.Errorf("the client's declined step: %+v", declined)
	}
	for _, id := range []int64{f.translation, f.review} {
		if s := client[id]; s.VendorSentBy == nil || *s.VendorSentBy != f.owner.ID {
			t.Errorf("the client's step %d: sent by %v, want the owner", id, s.VendorSentBy)
		}
	}

	acting := f.jobSteps(t, otherAdmin, other, "admin")
	if s := acting[f.translation]; s.VendorAnswer != nil || s.VendorSentAt != nil || s.VendorDeclinedBy != nil ||
		s.VendorDeclineReason != nil || s.DeclinedByVendorName != "" || s.VendorSentBy != nil {
		t.Errorf("another vendor sees the declined step's answer: %+v", s)
	}
	own := acting[f.review]
	if deref(own.VendorAnswer) != "accepted" || own.VendorSentAt == nil {
		t.Errorf("the vendor's own step lost its answer: %+v", own)
	}
	if own.VendorSentBy != nil {
		t.Errorf("a vendor sees who sent its task: %v", *own.VendorSentBy)
	}

	job := fmt.Sprintf("/api/jobs/%d", f.job.ID)
	r := f.as(t, otherAdmin, other, "admin", "GET", job, nil)
	want(t, "the other vendor's job", r, http.StatusOK)
	for _, s := range []string{"Booked solid", "declined_by_vendor_name", `"vendor_answer":"declined"`} {
		if strings.Contains(r.body, s) {
			t.Errorf("another vendor's job read has %s: %s", s, r.body)
		}
	}
	r = f.as(t, f.owner, f.client, "owner", "GET", job, nil)
	want(t, "the client's job", r, http.StatusOK)
	if !strings.Contains(r.body, `"vendor_decline_reason":"Booked solid"`) {
		t.Errorf("the client's job read misses the decline: %s", r.body)
	}
}

// Only a vendor that accepted a task of the segment's job can open the
// segment, so only it is offered as a mention and hears of a comment.
func TestIntegrationWaitingVendorIsNotMentioned(t *testing.T) {
	f := newVendorFixture(t)
	f.router, _ = apptest.NewTestRouterWithNotifications(f.pool, nil, nil)
	f.sendToVendor(t, f.translation)
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Hello", 0)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	comments := fmt.Sprintf("/api/translations/%d/comments", tr.ID)
	vendorEntry := fmt.Sprintf(`{"kind":"vendor","id":%d,"name":"Vendor One"}`, f.vendor.ID)
	mention := map[string]any{"content": fmt.Sprintf("@[vendor:%d] please look", f.vendor.ID)}
	recipients := func() []int64 {
		t.Helper()
		ids, err := f.q.ListVendorCommentRecipients(context.Background(), db.ListVendorCommentRecipientsParams{JobID: f.job.ID, VendorTenantID: f.vendor.ID})
		if err != nil {
			t.Fatal(err)
		}
		return ids
	}

	r := f.as(t, f.owner, f.client, "owner", "GET", comments+"/mentionable", nil)
	want(t, "the mention list", r, http.StatusOK)
	if strings.Contains(r.body, vendorEntry) {
		t.Errorf("a vendor that has not accepted is mentionable: %s", r.body)
	}
	want(t, "a mention of the waiting vendor", f.as(t, f.owner, f.client, "owner", "POST", comments, mention), http.StatusBadRequest)
	if ids := recipients(); len(ids) != 0 {
		t.Errorf("a waiting vendor's people hear of comments: %v", ids)
	}

	f.accepted(t, f.translation)
	r = f.as(t, f.owner, f.client, "owner", "GET", comments+"/mentionable", nil)
	want(t, "the mention list after the answer", r, http.StatusOK)
	if !strings.Contains(r.body, vendorEntry) {
		t.Errorf("the accepting vendor is not mentionable: %s", r.body)
	}
	if ids := recipients(); len(ids) != 2 || ids[0] != f.vAdmin.ID || ids[1] != f.vPM.ID {
		t.Errorf("the accepting vendor's recipients: %v, want its admin %d and project manager %d", ids, f.vAdmin.ID, f.vPM.ID)
	}
	want(t, "a mention of the accepting vendor", f.as(t, f.owner, f.client, "owner", "POST", comments, mention), http.StatusCreated)
}

// A decline goes to whoever sent the task while they are still an enabled
// member of the client with an active account; else to the project's
// creator, while they are; else to the client's enabled, active owners and
// admins. Never to someone who left, whichever way they left.
func TestIntegrationVendorAnswerNoticeSkipsFormerMembers(t *testing.T) {
	for _, gone := range []struct {
		name string
		sql  func(clientID int64) (string, []any)
	}{
		{"a disabled membership", func(clientID int64) (string, []any) {
			return `UPDATE memberships SET disabled_at = now() WHERE user_id = $1 AND tenant_id = $2`, []any{clientID}
		}},
		{"a deactivated account", func(int64) (string, []any) {
			return `UPDATE users SET is_active = false WHERE id = $1`, nil
		}},
	} {
		t.Run(gone.name, func(t *testing.T) {
			f := newNoticeFixture(t)
			ctx := context.Background()
			leave := func(u db.User) {
				t.Helper()
				sql, rest := gone.sql(f.client.ID)
				if _, err := f.pool.Exec(ctx, sql, append([]any{u.ID}, rest...)...); err != nil {
					t.Fatal(err)
				}
			}
			sender := testutil.SeedUserWithRole(t, f.q, f.client.ID, "sender@client.test", "pw", "project_manager")
			creator := testutil.SeedUserWithRole(t, f.q, f.client.ID, "creator@client.test", "pw", "project_manager")
			if _, err := f.pool.Exec(ctx, `UPDATE projects SET created_by = $1 WHERE id = $2`, creator.ID, f.project.ID); err != nil {
				t.Fatal(err)
			}
			for _, task := range []int64{f.translation, f.review} {
				f.do(t, sender, f.client, "project_manager", "POST",
					fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, task), map[string]any{"vendor_org_id": f.vendor.ID})
			}
			// A client admin who left the same way is no fallback.
			goneAdmin := testutil.SeedUserWithRole(t, f.q, f.client.ID, "gone-admin@client.test", "pw", "admin")
			leave(goneAdmin)
			f.waitNotices(t, f.vAdmin, 1)
			decline := func(task int64) {
				f.do(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/decline",
					map[string]any{"task_ids": []int64{task}, "reason": "Booked solid"})
			}

			leave(sender)
			decline(f.translation)
			if got := f.waitNotices(t, creator, 1); got[0] != (notice{f.client.ID, "vendor_task_declined"}) {
				t.Fatalf("the creator's notices: %+v, want the decline", got)
			}

			leave(creator)
			decline(f.review)
			if got := f.waitNotices(t, f.owner, 1); got[0] != (notice{f.client.ID, "vendor_task_declined"}) {
				t.Fatalf("the owner's notices: %+v, want the decline", got)
			}
			testutil.Settle()
			if got := f.notices(t, sender); len(got) != 0 {
				t.Errorf("the sender who left got notices: %+v", got)
			}
			if got := f.notices(t, goneAdmin); len(got) != 0 {
				t.Errorf("a client admin who left got notices: %+v", got)
			}
			if got := f.notices(t, creator); len(got) != 1 {
				t.Errorf("the creator who left got %+v, want only the first decline", got)
			}
			if got := f.notices(t, f.inLinguist); len(got) != 0 {
				t.Errorf("a client linguist got notices: %+v", got)
			}
		})
	}
}
