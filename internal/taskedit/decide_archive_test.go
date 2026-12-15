package taskedit

import (
	"net/http"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/projectarchive"
)

// An archived project refuses every edit, whatever the task's state and
// whoever edits: even a manager's edit that would reopen a completed task.
func TestDecide_ProjectArchivedRefusesEveryEdit(t *testing.T) {
	states := map[string]State{
		"no workflow":      {},
		"task in progress": {HasWorkflow: true, JobStatus: "in_progress", JobCurrentStep: "pre-translation complete", ActiveID: 7},
		"task completed":   {HasWorkflow: true, JobStatus: "completed", JobCurrentStep: "feedback sent", LastCompletedID: 9},
	}
	roles := []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleProjectManager, auth.RoleLinguist, auth.RoleCustomer}
	for name, st := range states {
		for _, role := range roles {
			// The same edit on a project that is not archived is not refused
			// for being archived.
			if _, lerr := decide(st, role, Opts{}); lerr != nil && lerr.Code == projectarchive.Code {
				t.Fatalf("%s, %s, not archived: refused as archived", name, role)
			}
			st.ProjectArchived = true
			v, lerr := decide(st, role, Opts{})
			if lerr == nil {
				t.Errorf("%s, %s: verdict %v, want the archived refusal", name, role, v)
				continue
			}
			if lerr.Code != projectarchive.Code || lerr.Status != http.StatusConflict || lerr.Message != projectarchive.Message {
				t.Errorf("%s, %s: refusal %+v, want 409 %q", name, role, lerr, projectarchive.Code)
			}
			st.ProjectArchived = false
		}
	}
}
