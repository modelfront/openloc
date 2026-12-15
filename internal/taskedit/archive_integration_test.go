package taskedit_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/projectarchive"
	"openloc/internal/taskedit"
	"openloc/internal/testutil"
)

// The task edit guard reads the project's archive state itself, so an edit
// that reaches it on an archived project is refused with 409
// project_archived, by translation and by job, and changes nothing: not even
// an owner's edit that would reopen the completed task. Every HTTP route that
// edits a translation refuses earlier, by its URL; the guard covers a caller
// past that check.
func TestIntegrationTaskEdit_ArchivedProjectRefused(t *testing.T) {
	f := newFixture(t, "archived", 1, "completed", "completed")
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: f.tenantID, UserID: f.ownerID, Role: "owner"})
	guard := taskedit.New(f.q, f.pool)
	refs := map[string]taskedit.Ref{
		"by translation": {TranslationID: f.trs[0].ID},
		"by job":         {JobID: f.jobID},
	}

	// Before the archive the owner's edit passes: it would reopen the task.
	for name, ref := range refs {
		if _, err := guard.Check(ctx, f.tenantID, ref, taskedit.Opts{}); err != nil {
			t.Fatalf("%s before the archive: %v", name, err)
		}
	}

	testutil.SetProjectArchived(t, f.pool, f.projectID, true)

	for name, ref := range refs {
		_, err := guard.Ensure(ctx, f.tenantID, ref, taskedit.Opts{})
		var locked *taskedit.LockedError
		if !errors.As(err, &locked) || locked.Code != projectarchive.Code || locked.Status != http.StatusConflict {
			t.Errorf("%s: err = %v, want a 409 %s refusal", name, err, projectarchive.Code)
		}
	}

	req := httptest.NewRequest("PUT", "/", nil).WithContext(ctx)
	rec := httptest.NewRecorder()
	if _, ok := guard.CheckHTTP(rec, req, refs["by translation"], taskedit.Opts{}); ok {
		t.Fatal("CheckHTTP passed an edit on an archived project")
	}
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if code := errorCode(t, rec); code != projectarchive.Code {
		t.Errorf("code = %q, want %q", code, projectarchive.Code)
	}

	if got := f.statuses(t); !slices.Equal(got, []string{"completed", "completed"}) {
		t.Errorf("task statuses = %v, want both still completed", got)
	}
	job, err := f.q.GetJobTenant(context.Background(), db.GetJobTenantParams{ID: f.jobID, TenantID: f.tenantID})
	if err != nil {
		t.Fatal(err)
	}
	if job.Status != "completed" {
		t.Errorf("job status = %q, want still completed", job.Status)
	}
	if n := len(f.events(t, "workflow.step_reopened")); n != 0 {
		t.Errorf("History has %d reopen events, want none", n)
	}
}
