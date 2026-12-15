package vendorwork_test

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
)

// threadState reads a thread's row: whether it is shared, and its live replies.
func (f actingFixture) threadState(t *testing.T, id int64) (shared bool, replies int) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(),
		`SELECT shared_at IS NOT NULL, (SELECT count(*) FROM segment_comments r WHERE r.parent_id = c.id)
		 FROM segment_comments c WHERE c.id = $1`, id).Scan(&shared, &replies); err != nil {
		t.Fatal(err)
	}
	return shared, replies
}

// Delivering with "share_comments" shares the vendor's open internal threads
// of the delivered job; a resolved one stays internal, and so does every
// thread when the delivery does not ask for it.
func TestIntegrationDeliverySharesOpenInternalThreads(t *testing.T) {
	for _, share := range []bool{true, false} {
		t.Run(fmt.Sprintf("share_comments=%v", share), func(t *testing.T) {
			f := newHandInFixture(t)
			f.named(t)
			open := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "The source is unclear here"})
			settled := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: settled with Vera"})
			want(t, "resolve", f.as(t, f.vLing, f.vendor, "linguist", "POST",
				fmt.Sprintf("/api/translations/%d/comments/%d/resolve", f.translationID, settled), nil), http.StatusNoContent)

			// The Deliver dialog reads how many open internal threads each job has.
			r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/internal-comments?job_ids=%d", f.job.ID), nil)
			want(t, "internal thread counts", r, http.StatusOK)
			if wantBody := fmt.Sprintf(`{"data":[{"job_id":%d,"open_threads":1}]}`, f.job.ID); strings.TrimSpace(r.body) != wantBody {
				t.Errorf("internal thread counts %s, want %s", r.body, wantBody)
			}

			want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
			complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
			r = f.as(t, f.vAdmin, f.vendor, "admin", "POST", complete, map[string]any{
				"share_comments": share, "steps": map[string]int64{fmt.Sprint(f.job.ID): f.translation},
			})
			want(t, "deliver", r, http.StatusOK)
			if got := f.task(t, f.translation); got.Status != "completed" {
				t.Fatalf("the task is %s after delivery: %s", got.Status, r.body)
			}

			var ids []int64
			for _, c := range f.comments(t, f.owner, f.client, "owner") {
				ids = append(ids, c.ID)
			}
			wantIDs := []int64{}
			if share {
				wantIDs = []int64{open}
			}
			if fmt.Sprint(ids) != fmt.Sprint(wantIDs) && !(len(ids) == 0 && len(wantIDs) == 0) {
				t.Errorf("after delivery the client reads comments %v, want %v", ids, wantIDs)
			}
		})
	}
}

// A client completing a step its vendor handed in shares nothing, whatever
// the request says: the threads are the vendor's to share.
func TestIntegrationClientCompletingNeverSharesVendorThreads(t *testing.T) {
	f := newHandInFixture(t)
	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: ask Vera first"})
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
	r := f.as(t, f.owner, f.client, "owner", "POST", complete, map[string]any{
		"share_comments": true, "steps": map[string]int64{fmt.Sprint(f.job.ID): f.translation},
	})
	want(t, "the client completes the step", r, http.StatusOK)
	if got := f.task(t, f.translation); got.Status != "completed" {
		t.Fatalf("the task is %s: %s", got.Status, r.body)
	}
	if got := f.comments(t, f.owner, f.client, "owner"); len(got) != 0 {
		t.Errorf("the client reads the vendor's internal thread after completing the step itself: %+v", got)
	}
}

// A second vendor working a later step of the same job never touches the
// first vendor's internal thread: it cannot reply to, resolve or share it,
// and its own delivery with "share_comments" shares its own threads only.
func TestIntegrationSecondVendorNeverSharesAnotherVendorsThread(t *testing.T) {
	f := newHandInFixture(t)
	f.named(t)
	other, otherAdmin := f.reviewVendor(t)
	first := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: a guess at the product name"})
	// The first vendor delivers without sharing; Review starts, with the second vendor.
	f.handInAndDeliver(t)
	if got := f.task(t, f.review); got.Status != "in_progress" {
		t.Fatalf("Review is %s after the first vendor's delivery", got.Status)
	}

	base := fmt.Sprintf("/api/translations/%d/comments", f.translationID)
	thread := fmt.Sprintf("%s/%d", base, first)
	want(t, "the second vendor replies to it", f.as(t, otherAdmin, other, "admin", "POST", base,
		map[string]any{"content": "What is this?", "parent_id": first}), http.StatusNotFound)
	want(t, "the second vendor resolves it", f.as(t, otherAdmin, other, "admin", "POST", thread+"/resolve", nil), http.StatusNotFound)
	want(t, "the second vendor shares it", f.as(t, otherAdmin, other, "admin", "POST", thread+"/share", nil), http.StatusNotFound)
	if shared, replies := f.threadState(t, first); shared || replies != 0 {
		t.Fatalf("the first vendor's thread: shared %v, %d replies, after the second vendor's tries", shared, replies)
	}

	// The second vendor's own thread, and its delivery with share_comments.
	own := f.comment(t, otherAdmin, other, "admin", map[string]any{"content": "The source has a typo"})
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
	r := f.as(t, otherAdmin, other, "admin", "POST", complete, map[string]any{
		"share_comments": true, "steps": map[string]int64{fmt.Sprint(f.job.ID): f.review},
	})
	want(t, "the second vendor delivers", r, http.StatusOK)
	if got := f.task(t, f.review); got.Status != "completed" {
		t.Fatalf("Review is %s after the second vendor's delivery: %s", got.Status, r.body)
	}
	if shared, _ := f.threadState(t, own); !shared {
		t.Error("the delivery did not share the delivering vendor's own thread")
	}
	if shared, _ := f.threadState(t, first); shared {
		t.Error("the delivery shared another vendor's internal thread")
	}
	got := f.comments(t, f.owner, f.client, "owner")
	if len(got) != 1 || got[0].ID != own {
		t.Errorf("the client reads %+v, want only the second vendor's shared thread", got)
	}
}

// A delivery shares the threads of the job it delivers and no other: the
// vendor's internal thread on another job stays internal, and the count the
// delivery dialogs read is per job.
func TestIntegrationDeliverySharesOnlyTheDeliveredJobsThreads(t *testing.T) {
	f := newHandInFixture(t)
	ctx := context.Background()
	// A second file of the project, its German job with the same linguist.
	file := testutil.SeedFile(t, f.q, f.project.ID, "appendix.txt", db.FileFormatTxt)
	other := testutil.SeedJob(t, f.q, file.ID, "de")
	task := testutil.AssignStep(t, f.q, other.ID, f.translationStep, testutil.WorkflowStepSpec{Status: "in_progress"})
	testutil.AssignStep(t, f.q, other.ID, f.reviewStep, testutil.WorkflowStepSpec{})
	want(t, "send the second job", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", other.ID, task), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	want(t, "assign the second job", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
		map[string]any{"task_ids": []int64{task}, "user_id": f.vLing.ID}), http.StatusOK)
	otherTranslation := testutil.SeedTranslation(t, f.q, testutil.SeedSegment(t, f.q, file.ID, "Goodbye", 0).ID, "de", db.TranslationStatusNeedsReview).ID

	delivered := f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "The source is unclear here"})
	r := f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/translations/%d/comments", otherTranslation),
		map[string]any{"content": "Internal: the appendix is not final"})
	want(t, "a thread on the second job", r, http.StatusCreated)
	var kept int64
	if err := f.pool.QueryRow(ctx, `SELECT id FROM segment_comments WHERE translation_id = $1`, otherTranslation).Scan(&kept); err != nil {
		t.Fatal(err)
	}

	// The count is per job, and only for the jobs asked about.
	counts := func(jobIDs ...int64) string {
		t.Helper()
		ids := make([]string, len(jobIDs))
		for i, id := range jobIDs {
			ids[i] = fmt.Sprint(id)
		}
		r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/internal-comments?job_ids="+strings.Join(ids, ","), nil)
		want(t, "internal thread counts", r, http.StatusOK)
		return strings.TrimSpace(r.body)
	}
	if got, wantBody := counts(f.job.ID), fmt.Sprintf(`{"data":[{"job_id":%d,"open_threads":1}]}`, f.job.ID); got != wantBody {
		t.Errorf("the count for the first job is %s, want %s", got, wantBody)
	}
	both := fmt.Sprintf(`{"data":[{"job_id":%d,"open_threads":1},{"job_id":%d,"open_threads":1}]}`, f.job.ID, other.ID)
	if got := counts(f.job.ID, other.ID); got != both {
		t.Errorf("the count for both jobs is %s, want %s", got, both)
	}

	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
	want(t, "deliver the first job", f.as(t, f.vAdmin, f.vendor, "admin", "POST", complete, map[string]any{
		"share_comments": true, "steps": map[string]int64{fmt.Sprint(f.job.ID): f.translation},
	}), http.StatusOK)
	if shared, _ := f.threadState(t, delivered); !shared {
		t.Fatal("the delivery did not share the delivered job's thread")
	}
	if shared, _ := f.threadState(t, kept); shared {
		t.Error("the delivery shared the vendor's internal thread on another job")
	}
	if got, wantBody := counts(f.job.ID, other.ID), fmt.Sprintf(`{"data":[{"job_id":%d,"open_threads":1}]}`, other.ID); got != wantBody {
		t.Errorf("after the delivery the counts are %s, want %s", got, wantBody)
	}
}

// The delivery dialogs' count of internal threads and the Sent back count are
// the vendor's own: another vendor of the client and a vendor of another
// client read nothing of them, and they are for admins and project managers.
func TestIntegrationVendorCountsStayWithTheVendor(t *testing.T) {
	f := newHandInFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE projects SET target_languages = '{de,fr}' WHERE id = $1`, f.project.ID); err != nil {
		t.Fatal(err)
	}
	sibling, sibAdmin := f.siblingVendor(t, testutil.SeedJob(t, f.q, f.fileID, "fr").ID)
	f.comment(t, f.vLing, f.vendor, "linguist", map[string]any{"content": "Internal: ask Vera first"})
	f.deliverAndReject(t, "Wrong terms")

	threads := fmt.Sprintf("/api/vendor-work/internal-comments?job_ids=%d", f.job.ID)
	const returned = "/api/vendor-work/tasks/returned-count"
	r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", threads, nil)
	want(t, "the vendor's own thread count", r, http.StatusOK)
	if wantBody := fmt.Sprintf(`{"data":[{"job_id":%d,"open_threads":1}]}`, f.job.ID); strings.TrimSpace(r.body) != wantBody {
		t.Fatalf("the vendor's own thread count %s, want %s", r.body, wantBody)
	}
	if n := f.returnedCount(t); n != 1 {
		t.Fatalf("the vendor's own returned count %d, want 1", n)
	}

	outsiders := []struct {
		label  string
		user   db.User
		tenant db.Tenant
	}{
		{"another vendor of the client", sibAdmin, sibling},
		{"a vendor of another client", f.otherAdmin, f.otherVendor},
	}
	for _, o := range outsiders {
		r := f.as(t, o.user, o.tenant, "admin", "GET", threads, nil)
		want(t, o.label+": thread count", r, http.StatusOK)
		if strings.TrimSpace(r.body) != `{"data":[]}` {
			t.Errorf("%s counts the vendor's internal threads: %s", o.label, r.body)
		}
		r = f.as(t, o.user, o.tenant, "admin", "GET", returned, nil)
		want(t, o.label+": returned count", r, http.StatusOK)
		if !strings.Contains(r.body, `"count":0`) {
			t.Errorf("%s counts the vendor's sent-back task: %s", o.label, r.body)
		}
		r = f.as(t, o.user, o.tenant, "admin", "GET", "/api/vendor-work/tasks?view=returned", nil)
		want(t, o.label+": returned list", r, http.StatusOK)
		if !strings.Contains(r.body, `"data":[]`) {
			t.Errorf("%s lists the vendor's sent-back task: %s", o.label, r.body)
		}
	}
	for _, path := range []string{threads, returned} {
		want(t, "a linguist reads "+path, f.as(t, f.vLing, f.vendor, "linguist", "GET", path, nil), http.StatusForbidden)
	}
}
