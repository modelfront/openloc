package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/file"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// actingFixture is a vendorFixture whose Translation task (in progress) the
// vendor gave to its linguist, with one German segment to work on.
type actingFixture struct {
	vendorFixture
	fileID, translationID int64
}

func newActingFixture(t *testing.T) actingFixture {
	t.Helper()
	f := actingFixture{vendorFixture: newVendorFixture(t)}
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID}), http.StatusOK)
	f.fileID = f.job.FileID
	seg := testutil.SeedSegment(t, f.q, f.fileID, "Hello", 0)
	// A key, as a parsed file gives every segment: the XLIFF round trip needs it.
	if _, err := f.pool.Exec(context.Background(), `UPDATE segments SET segment_key = 'u1' WHERE id = $1`, seg.ID); err != nil {
		t.Fatal(err)
	}
	f.translationID = testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview).ID
	return f
}

// handInAndDeliver has the vendor's linguist complete the Translation step,
// which hands it in, and the vendor's admin deliver it.
func (f actingFixture) handInAndDeliver(t *testing.T) {
	t.Helper()
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{})
	want(t, "the linguist completes the step", r, http.StatusOK)
	if !strings.Contains(r.body, `"handed_in"`) {
		t.Fatalf("the linguist's completion was not a hand-in: %s", r.body)
	}
	want(t, "the admin delivers it", f.as(t, f.vAdmin, f.vendor, "admin", "POST", advance, map[string]any{}), http.StatusOK)
}

func errCode(r *testRec) string {
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	_ = json.Unmarshal([]byte(r.body), &body)
	return body.Error.Code
}

func wantRefused(t *testing.T, label string, r *testRec, code string) {
	t.Helper()
	if r.code != http.StatusForbidden || errCode(r) != code {
		t.Errorf("%s: got %d %q, want 403 %s: %s", label, r.code, errCode(r), code, r.body)
	}
}

// The member the vendor gave the task to works it in the editor; nobody else
// of the vendor, no other vendor and no disabled member can, and the routes
// that spend the client's money stay closed.
func TestIntegrationVendorMemberWorksTheTask(t *testing.T) {
	f := newActingFixture(t)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	comments := fmt.Sprintf("/api/translations/%d/comments", f.translationID)

	want(t, "the editor's index", f.as(t, f.vLing, f.vendor, "linguist", "GET", index, nil), http.StatusOK)
	want(t, "the job's steps", f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil), http.StatusOK)
	want(t, "a comment", f.as(t, f.vLing, f.vendor, "linguist", "POST", comments, map[string]any{"content": "Checked"}), http.StatusCreated)

	wantRefused(t, "a member without the task", f.as(t, f.vNoPair, f.vendor, "linguist", "GET", index, nil), "vendor_task_required")
	wantRefused(t, "another vendor", f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", index, nil), "vendor_task_required")
	wantRefused(t, "a disabled member", f.as(t, f.vDisabled, f.vendor, "linguist", "GET", index, nil), "membership_disabled")
	wantRefused(t, "machine translation", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/mt-apply", f.job.ID), map[string]any{}), "vendor_org_restricted")
	wantRefused(t, "a manager route", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/assign", f.job.ID), map[string]any{"user_id": f.owner.ID}), "vendor_org_restricted")

	// The client sees the comment's author by name, never by email.
	r := f.as(t, f.owner, f.client, "owner", "GET", comments, nil)
	want(t, "the client's comments", r, http.StatusOK)
	if strings.Contains(r.body, "secret-person@vendor.test\",\"from") || strings.Contains(r.body, `"author_email":"secret-person`) {
		t.Errorf("the client sees the vendor member's email: %s", r.body)
	}
}

// The member with the task loads the job's document preview, under the
// export's gate; one without the task cannot.
func TestIntegrationVendorMemberSeesThePreview(t *testing.T) {
	f := newActingFixture(t)
	// An empty store: the file has no original, so a preview that reached the
	// client's job and file answers 200 "unavailable".
	f.router = apptest.NewTestRouterWithStorage(f.pool, nil, file.NewMemoryStore())
	preview := fmt.Sprintf("/api/jobs/%d/preview", f.job.ID)

	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", preview, nil)
	want(t, "the document preview", r, http.StatusOK)
	var body struct {
		Data struct {
			Kind string `json:"kind"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil || body.Data.Kind != "unavailable" {
		t.Errorf("the document preview: kind %q, want unavailable: %s", body.Data.Kind, r.body)
	}
	wantRefused(t, "the preview without the task", f.as(t, f.vNoPair, f.vendor, "linguist", "GET", preview, nil), "vendor_task_required")
}

// The vendor's admins and project managers open any open task of their
// vendor, assigned to someone or still in the queue, and work it like its
// member; a linguist of the vendor only the task given to them.
func TestIntegrationVendorManagersOpenTheVendorsTasks(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Hello", 0)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	rows := fmt.Sprintf("/api/files/%d/translations?lang=de", f.job.FileID)
	comments := fmt.Sprintf("/api/translations/%d/comments", tr.ID)

	// Accepted, in the queue.
	f.accepted(t, f.translation)
	want(t, "the admin opens a queued task", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), http.StatusOK)
	want(t, "the project manager opens it", f.as(t, f.vPM, f.vendor, "project_manager", "GET", index, nil), http.StatusOK)
	want(t, "the project manager reads its rows", f.as(t, f.vPM, f.vendor, "project_manager", "GET", rows, nil), http.StatusOK)
	wantRefused(t, "a linguist without the task", f.as(t, f.vLing, f.vendor, "linguist", "GET", index, nil), "vendor_task_required")
	wantRefused(t, "another vendor's admin", f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", index, nil), "vendor_task_required")

	// Assigned to the linguist: the admin still works it, to the end.
	want(t, "assign", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.translation}, "user_id": f.vLing.ID}), http.StatusOK)
	want(t, "the admin comments", f.as(t, f.vAdmin, f.vendor, "admin", "POST", comments, map[string]any{"content": "Checked"}), http.StatusCreated)
	want(t, "the admin completes the step", f.as(t, f.vAdmin, f.vendor, "admin", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	wantRefused(t, "the admin after the step is done", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), "vendor_task_required")
}

// A second vendor of the same client, whose admin holds a task of the same
// file in French, reaches none of the first vendor's German job: not its
// editor, its rows, its segments or its step.
func TestIntegrationVendorManagersStayOnTheirVendor(t *testing.T) {
	f := newActingFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET target_languages = '{de,fr}' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	fr := testutil.SeedJob(t, f.q, f.fileID, "fr")
	sibling, admin := f.siblingVendor(t, fr.ID)

	want(t, "the sibling's own job", f.as(t, admin, sibling, "admin", "GET", fmt.Sprintf("/api/jobs/%d/editor/index", fr.ID), nil), http.StatusOK)
	wantRefused(t, "the vendor's editor", f.as(t, admin, sibling, "admin", "GET", fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID), nil), "vendor_task_required")
	wantRefused(t, "a comment on the vendor's segment", f.as(t, admin, sibling, "admin", "POST",
		fmt.Sprintf("/api/translations/%d/comments", f.translationID), map[string]any{"content": "Mine?"}), "vendor_task_required")
	wantRefused(t, "the vendor's step", f.as(t, admin, sibling, "admin", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), "vendor_task_required")
	// The file route opens on the sibling's French task; the German rows stay closed.
	r := f.as(t, admin, sibling, "admin", "GET", fmt.Sprintf("/api/files/%d/translations?lang=de", f.fileID), nil)
	if r.code != http.StatusForbidden {
		t.Errorf("the sibling read the vendor's German rows: %d %s", r.code, r.body)
	}
}

// While the vendor holds only a task that waits for an earlier step, its
// admins and project managers may read the job but not change it.
func TestIntegrationVendorManagersWaitForTheirStep(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "assign review", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	f.accepted(t, f.review)
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Hello", 0)
	tr := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusNeedsReview)

	for _, m := range []struct {
		user db.User
		role string
	}{{f.vAdmin, "admin"}, {f.vPM, "project_manager"}} {
		want(t, m.role+" reads", f.as(t, m.user, f.vendor, m.role, "GET", fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID), nil), http.StatusOK)
		wantRefused(t, m.role+" comments", f.as(t, m.user, f.vendor, m.role, "POST",
			fmt.Sprintf("/api/translations/%d/comments", tr.ID), map[string]any{"content": "Early"}), "vendor_task_required")
		wantRefused(t, m.role+" completes the client's step", f.as(t, m.user, f.vendor, m.role, "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), "vendor_task_required")
	}
}

// Only the member's own session works the task: an access key or an
// operator's impersonation of them stays inside the vendor org.
func TestIntegrationVendorWorkNeedsTheMembersSession(t *testing.T) {
	f := newActingFixture(t)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)

	pat := testutil.SeedAPIToken(t, f.q, f.vendor.ID, f.vLing.ID, "write", time.Hour)
	rec := testutil.DoRequestWithRawToken(t, f.router, "GET", index, nil, pat)
	if rec.Code != http.StatusForbidden {
		t.Errorf("an access key reached the client's job: %d %s", rec.Code, rec.Body.String())
	}
	imp, err := auth.GenerateImpersonationToken(auth.Session{}, f.vLing.ID, f.vendor.ID, "linguist", testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec = testutil.DoRequestWithRawToken(t, f.router, "GET", index, nil, imp)
	if rec.Code != http.StatusForbidden {
		t.Errorf("an impersonation reached the client's job: %d %s", rec.Code, rec.Body.String())
	}
}

// A task the member holds but that is not the job's current step can be read,
// not written; a job of the same project they do not hold stays closed; and
// a language of the same file the member works for the client in-house is
// not reachable through the vendor's task.
func TestIntegrationVendorWorkStaysOnTheTask(t *testing.T) {
	f := newActingFixture(t)
	// The Review task (not started) goes to another linguist of the vendor.
	reviewer := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "reviewer@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, f.q, f.vendor.ID, reviewer.ID, "en", "de")
	want(t, "assign review", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign review", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{f.review}, "user_id": reviewer.ID}), http.StatusOK)
	want(t, "reading a waiting task", f.as(t, reviewer, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID), nil), http.StatusOK)
	wantRefused(t, "writing on a waiting task", f.as(t, reviewer, f.vendor, "linguist", "POST",
		fmt.Sprintf("/api/translations/%d/comments", f.translationID), map[string]any{"content": "Early"}), "vendor_task_required")

	// The same file in French, which the vendor's linguist works in-house
	// as a linguist of the client.
	testutil.SeedMembership(t, f.q, f.vLing.ID, f.client.ID, "linguist")
	fr := testutil.SeedJob(t, f.q, f.fileID, "fr")
	testutil.AssignStep(t, f.q, fr.ID, f.translationStep, testutil.WorkflowStepSpec{Assignee: &f.vLing.ID, Status: "in_progress"})
	wantRefused(t, "the in-house job through the vendor", f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/editor/index", fr.ID), nil), "vendor_task_required")
	r := f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/files/%d/translations?lang=fr", f.fileID), nil)
	if r.code != http.StatusForbidden {
		t.Errorf("the vendor's task opened the in-house language: %d %s", r.code, r.body)
	}
	want(t, "the vendor's own language", f.as(t, f.vLing, f.vendor, "linguist", "GET", fmt.Sprintf("/api/files/%d/translations?lang=de", f.fileID), nil), http.StatusOK)
}

// Delivering the task, or the client taking the work back, ends the access;
// the client's History names the vendor, never its member.
func TestIntegrationVendorWorkEnds(t *testing.T) {
	f := newActingFixture(t)
	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	f.handInAndDeliver(t)
	wantRefused(t, "the admin after the step is done", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), "vendor_task_required")

	events := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/projects/%d/events", f.project.ID), nil)
	want(t, "History", events, http.StatusOK)
	if strings.Contains(events.body, "secret-person") {
		t.Errorf("History names the vendor's member: %s", events.body)
	}
	if !strings.Contains(events.body, "Vendor One") {
		t.Errorf("History does not name the vendor: %s", events.body)
	}

	g := newActingFixture(t)
	want(t, "assign to the client's own linguist", g.as(t, g.owner, g.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", g.job.ID, g.translation), map[string]any{"user_id": g.inLinguist.ID}), http.StatusOK)
	wantRefused(t, "after the task went back to the client", g.as(t, g.vLing, g.vendor, "linguist", "GET", fmt.Sprintf("/api/jobs/%d/editor/index", g.job.ID), nil), "vendor_task_required")
}

// The member downloads the QA report of the task's job, alone or in the
// multi-file editor, as they run QA; a member without the task cannot.
func TestIntegrationVendorMemberExportsTheQAReport(t *testing.T) {
	f := newActingFixture(t)
	r := f.as(t, f.owner, f.client, "owner", "POST", "/api/qa-profiles", map[string]string{"name": "Vendor QA"})
	want(t, "a QA profile", r, http.StatusCreated)
	var profile struct {
		Data struct {
			ID int64 `json:"id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &profile); err != nil {
		t.Fatal(err)
	}
	want(t, "a rule", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/qa-profiles/%d/rules", profile.Data.ID),
		map[string]any{"check_type": "number_consistency", "enabled": true, "severity": "error"}), http.StatusOK)
	want(t, "the project's profile", f.as(t, f.owner, f.client, "owner", "PATCH", fmt.Sprintf("/api/projects/%d/settings", f.project.ID),
		map[string]any{"qa_profile_id": profile.Data.ID}), http.StatusOK)

	job := fmt.Sprintf("/api/jobs/%d/qa-report/export", f.job.ID)
	scope := fmt.Sprintf("/api/projects/%d/editor/qa-report/export?jobs=%d", f.project.ID, f.job.ID)
	for label, path := range map[string]string{"the job's report": job, "the editor's report": scope} {
		r := f.as(t, f.vLing, f.vendor, "linguist", "POST", path, nil)
		want(t, label, r, http.StatusOK)
		if !strings.Contains(r.body, "1 segment checked") || !strings.HasSuffix(strings.TrimSpace(r.body), "</html>") {
			t.Errorf("%s: want the whole page on the task's segment: %s", label, r.body)
		}
		wantRefused(t, label+" without the task", f.as(t, f.vNoPair, f.vendor, "linguist", "POST", path, nil), "vendor_task_required")
	}
}
