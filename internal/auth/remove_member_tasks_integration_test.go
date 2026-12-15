package auth_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// orgWork is one org's workflow pieces that name a person: a project step's
// default, a library workflow step's default, and a job with a done, a
// running and a waiting step on that person.
type orgWork struct {
	projectStep, libraryStep int64
	done, running, waiting   int64
}

func seedOrgWork(t *testing.T, pool *pgxpool.Pool, q db.Querier, tenantID, userID int64) orgWork {
	t.Helper()
	ctx := context.Background()
	p := testutil.SeedProject(t, q, tenantID, fmt.Sprintf("Work %d", tenantID), "en", []string{"de"})
	job := testutil.SeedJob(t, q, testutil.SeedFile(t, q, p.ID, "w.txt", db.FileFormatTxt).ID, "de")
	steps := testutil.SeedWorkflow(t, q, p.SettingsProfileID, job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", StepType: "human", Status: "completed", Assignee: &userID, DefaultAssignee: &userID},
		testutil.WorkflowStepSpec{Name: "Review", StepType: "human", Status: "in_progress", Assignee: &userID},
		testutil.WorkflowStepSpec{Name: "Sign-off", StepType: "human", Assignee: &userID})
	w := orgWork{done: steps[0], running: steps[1], waiting: steps[2]}
	if err := pool.QueryRow(ctx, `SELECT workflow_step_id FROM job_step_assignments WHERE id = $1`, steps[0]).Scan(&w.projectStep); err != nil {
		t.Fatal(err)
	}
	wf := testutil.LibraryWorkflow(t, q, tenantID)
	if err := pool.QueryRow(ctx,
		`UPDATE workflow_definition_steps SET default_assignee = $2
		 WHERE id = (SELECT min(id) FROM workflow_definition_steps WHERE workflow_id = $1) RETURNING id`,
		wf, userID).Scan(&w.libraryStep); err != nil {
		t.Fatal(err)
	}
	return w
}

// Removing a member takes them off the org's work: no step or library
// workflow names them as default, and their running and waiting tasks go back
// to the unassigned queue. Done tasks keep who did them, and their work in
// another org stays.
func TestIntegrationRemoveMember_ReleasesTheirTasks(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)
	tenant := testutil.SeedTenant(t, q, "TaskLeave")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@taskleave.test", "pw", "owner")
	target := testutil.SeedUserWithRole(t, q, tenant.ID, "ana@taskleave.test", "pw", "linguist")
	other := testutil.SeedTenant(t, q, "TaskStay")
	testutil.SeedMembership(t, q, target.ID, other.ID, "linguist")
	here := seedOrgWork(t, pool, q, tenant.ID, target.ID)
	there := seedOrgWork(t, pool, q, other.ID, target.ID)

	rec := testutil.DoRequestWithRole(t, router, http.MethodDelete,
		fmt.Sprintf("/api/members/%d", target.ID), nil, owner.ID, tenant.ID, "owner")
	testutil.AssertStatus(t, rec, http.StatusNoContent)

	on := func(query string, id int64) bool {
		return testutil.CountRows(t, pool, query, id, target.ID) > 0
	}
	const stepDefault = "SELECT count(*) FROM workflow_steps WHERE id = $1 AND default_assignee = $2"
	const libDefault = "SELECT count(*) FROM workflow_definition_steps WHERE id = $1 AND default_assignee = $2"
	const task = "SELECT count(*) FROM job_step_assignments WHERE id = $1 AND assigned_to = $2"

	for _, c := range []struct {
		name  string
		query string
		id    int64
		want  bool
	}{
		{"project step default", stepDefault, here.projectStep, false},
		{"library step default", libDefault, here.libraryStep, false},
		{"running task", task, here.running, false},
		{"waiting task", task, here.waiting, false},
		{"done task", task, here.done, true},
		{"other org: project step default", stepDefault, there.projectStep, true},
		{"other org: library step default", libDefault, there.libraryStep, true},
		{"other org: running task", task, there.running, true},
		{"other org: waiting task", task, there.waiting, true},
	} {
		if got := on(c.query, c.id); got != c.want {
			t.Errorf("%s names the removed member: %v, want %v", c.name, got, c.want)
		}
	}
}
