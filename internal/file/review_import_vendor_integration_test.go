package file_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// The comments of a review file that a vendor's member imports are the
// vendor's internal threads, like the ones its people write in the editor:
// the vendor reads them, marked internal, and the client does not.
func TestIntegrationReviewDOCX_VendorImportKeepsCommentsInternal(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	fx := seedReviewFixture(t, pool, q, "ReviewVendorImport")

	// The file's French job is the vendor's task, with its linguist.
	vendor := testutil.SeedVendorTenant(t, q, fx.TenantID, "Vendor One")
	linguist := testutil.SeedUserWithRole(t, q, vendor.ID, "linguist@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, q, vendor.ID, linguist.ID, "en", "fr")
	job := testutil.SeedJob(t, q, fx.FileID, "fr")
	steps := testutil.SeedWorkflow(t, q, fx.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})
	if _, err := pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = $2, vendor_answer = 'accepted' WHERE id = $3`,
		vendor.ID, linguist.ID, steps[0]); err != nil {
		t.Fatal(err)
	}

	edited := reviewerEdits(t, exportReview(t, router, fx.FileID, "fr", linguist.ID, vendor.ID, "linguist"))
	rec := testutil.DoFileUploadWithRole(t, router, importReviewPath(fx.FileID, "fr", "&force=true&confirm_changed=true&reviewer=Anna"),
		"guide_fr_review.docx", string(edited), linguist.ID, vendor.ID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if r := decodeReview(t, rec.Body.Bytes()).Data; !r.Applied || r.Comments != 2 {
		t.Fatalf("the vendor's import: %+v", r)
	}

	type listed struct {
		Content  string `json:"content"`
		Internal bool   `json:"internal"`
	}
	list := func(label string, userID, tenantID int64, role string) []listed {
		t.Helper()
		rec := testutil.DoRequestWithRole(t, router, http.MethodGet,
			fmt.Sprintf("/api/translations/%d/comments", fx.TranslationByKey["u1"]), nil, userID, tenantID, role)
		testutil.AssertStatus(t, rec, http.StatusOK)
		var out struct {
			Data []listed `json:"data"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
			t.Fatalf("%s: %v", label, err)
		}
		return out.Data
	}
	// u1 carries the team's own comment and the reviewer's Word comment.
	if got := list("the client", fx.AdminID, fx.TenantID, "admin"); len(got) != 1 || got[0].Content != "Keep it short." {
		t.Errorf("the client reads %+v, want only its own comment", got)
	}
	got := list("the vendor", linguist.ID, vendor.ID, "linguist")
	if len(got) != 2 || got[1].Content != "Too casual?" || !got[1].Internal || got[0].Internal {
		t.Errorf("the vendor's member reads %+v, want the team's comment and the imported one, marked internal", got)
	}
	var shared int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM segment_comments WHERE vendor_tenant_id = $1 AND shared_at IS NOT NULL`, vendor.ID).Scan(&shared); err != nil {
		t.Fatal(err)
	}
	if shared != 0 {
		t.Errorf("%d of the vendor's imported comments are shared with the client", shared)
	}
}
