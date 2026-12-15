package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// A manager gives several of its tasks to one member at once, or back to
// the queue. The member must fit every task, every task must be the vendor's
// and open, and a refusal changes nothing.
func TestIntegrationVendorBulkAssign(t *testing.T) {
	f := newVendorFixture(t)
	for _, id := range []int64{f.translation, f.review} {
		want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, id), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	}
	both := []int64{f.translation, f.review}
	const path = "/api/vendor-work/tasks/assign"
	queued := func(label string) {
		t.Helper()
		for _, id := range both {
			if a := f.task(t, id); a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
				t.Fatalf("%s: task %d has person %v vendor %v, want the vendor's queue", label, id, a.AssignedTo, a.VendorTenantID)
			}
		}
	}

	want(t, "a member without the pair", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": both, "user_id": f.vNoPair.ID}), http.StatusBadRequest)
	for name, id := range map[string]int64{
		"a disabled member":      f.vDisabled.ID,
		"another vendor's admin": f.otherAdmin.ID,
		"the client's linguist":  f.inLinguist.ID,
	} {
		want(t, name, f.as(t, f.vPM, f.vendor, "project_manager", "POST", path, map[string]any{"task_ids": both, "user_id": id}), http.StatusBadRequest)
	}
	want(t, "no tasks", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": []int64{}, "user_id": f.vLing.ID}), http.StatusBadRequest)
	want(t, "a linguist", f.as(t, f.vLing, f.vendor, "linguist", "POST", path,
		map[string]any{"task_ids": both, "user_id": f.vLing.ID}), http.StatusForbidden)
	want(t, "another vendor", f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", path,
		map[string]any{"task_ids": both, "user_id": f.otherAdmin.ID}), http.StatusNotFound)
	queued("after the refusals")

	// A task the vendor does not have spoils the whole request.
	other := testutil.SeedFile(t, f.q, f.project.ID, "other.txt", db.FileFormatTxt)
	inHouse := testutil.SeedJob(t, f.q, other.ID, "de")
	ids := testutil.SeedWorkflow(t, f.q, f.project.SettingsProfileID, inHouse.ID,
		testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Assignee: &f.inLinguist.ID, Status: "in_progress"})
	want(t, "a task of the client's own", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": append(append([]int64{}, both...), ids[0]), "user_id": f.vLing.ID}), http.StatusNotFound)
	queued("after a foreign task")

	r := f.as(t, f.vPM, f.vendor, "project_manager", "POST", path, map[string]any{"task_ids": both, "user_id": f.vLing.ID})
	want(t, "assign both", r, http.StatusOK)
	if !strings.Contains(r.body, `"assigned":2`) {
		t.Fatalf("assign result: %s", r.body)
	}
	for _, id := range both {
		if a := f.task(t, id); a.AssignedTo == nil || *a.AssignedTo != f.vLing.ID {
			t.Fatalf("task %d after assignment: person %v, want the member", id, a.AssignedTo)
		}
	}
	if a := f.task(t, ids[0]); a.AssignedTo == nil || *a.AssignedTo != f.inLinguist.ID || a.VendorTenantID != nil {
		t.Fatalf("the client's own task changed: person %v vendor %v", a.AssignedTo, a.VendorTenantID)
	}

	want(t, "back to the queue", f.as(t, f.vAdmin, f.vendor, "admin", "POST", path, map[string]any{"task_ids": both, "user_id": nil}), http.StatusOK)
	queued("after the return")

	if _, err := f.pool.Exec(context.Background(), `UPDATE job_step_assignments SET status = 'completed' WHERE id = $1`, f.translation); err != nil {
		t.Fatal(err)
	}
	want(t, "a completed task", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": both, "user_id": f.vLing.ID}), http.StatusBadRequest)
	if a := f.task(t, f.review); a.AssignedTo != nil {
		t.Fatal("a refused bulk assignment gave the open task away")
	}
}

// Every client write that names a vendor refuses one that is not the
// client's own, and writes nothing.
func TestIntegrationVendorAssignRefusesOtherVendors(t *testing.T) {
	f := newVendorFixture(t)
	key := testutil.SeedAPIToken(t, f.q, f.client.ID, f.owner.ID, "write", time.Hour)
	for name, vendorID := range map[string]int64{"another client's vendor": f.otherVendor.ID, "an ordinary org": f.otherClient.ID} {
		want(t, name+" on the job", f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/assign", f.job.ID), map[string]any{"vendor_org_id": vendorID}), http.StatusBadRequest)

		rec := testutil.DoRequestWithRawToken(t, f.router, "POST", fmt.Sprintf("/api/v1/jobs/%d/assign", f.job.ID), map[string]any{"vendor_org_id": vendorID}, key)
		if rec.Code != http.StatusBadRequest {
			t.Fatalf("%s through the API: got %d, want 400: %s", name, rec.Code, rec.Body.String())
		}

		want(t, name+" as a step default", f.as(t, f.owner, f.client, "owner", "PUT",
			fmt.Sprintf("/api/projects/%d/workflow-steps", f.project.ID), map[string]any{"steps": []map[string]any{
				{"existing_step_id": f.translationStep, "default_vendor_tenant_id": vendorID},
				{"existing_step_id": f.reviewStep},
			}}), http.StatusBadRequest)
	}
	for _, id := range []int64{f.translation, f.review} {
		if a := f.task(t, id); a.VendorTenantID != nil {
			t.Fatalf("task %d went to vendor %d", id, *a.VendorTenantID)
		}
	}
	if a := f.task(t, f.translation); a.AssignedTo == nil || *a.AssignedTo != f.inLinguist.ID {
		t.Fatalf("the refused assign moved the task: person %v", a.AssignedTo)
	}
	steps, err := f.q.ListSettingsWorkflowSteps(context.Background(), f.project.SettingsProfileID)
	if err != nil {
		t.Fatal(err)
	}
	for _, s := range steps {
		if s.DefaultVendorTenantID != nil {
			t.Fatalf("step %q defaults to vendor %d", s.Name, *s.DefaultVendorTenantID)
		}
	}
}

// The assign pickers list only the caller's own vendors, and only to managers.
func TestIntegrationAssignableVendorsAreScoped(t *testing.T) {
	f := newVendorFixture(t)
	otherOwner := testutil.SeedUserWithRole(t, f.q, f.otherClient.ID, "owner@other.test", "pw", "owner")
	mine := f.as(t, f.owner, f.client, "owner", "GET", "/api/assignable-vendors", nil)
	want(t, "the client's vendors", mine, http.StatusOK)
	if !strings.Contains(mine.body, "Vendor One") {
		t.Fatalf("the client's picker lacks its vendor: %s", mine.body)
	}
	theirs := f.as(t, otherOwner, f.otherClient, "owner", "GET", "/api/assignable-vendors", nil)
	want(t, "the other client's vendors", theirs, http.StatusOK)
	if strings.Contains(theirs.body, "Vendor One") || !strings.Contains(theirs.body, "Vendor Two") {
		t.Fatalf("the other client's picker: %s", theirs.body)
	}
	want(t, "a linguist's picker", f.as(t, f.inLinguist, f.client, "linguist", "GET", "/api/assignable-vendors", nil), http.StatusForbidden)
}

// A completed task keeps who did it: assigning it to a vendor is refused.
func TestIntegrationVendorAssignLeavesCompletedTasks(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE job_step_assignments SET status = 'completed', vendor_tenant_id = NULL, assigned_to = $1 WHERE id = $2`, f.inLinguist.ID, f.translation); err != nil {
		t.Fatal(err)
	}
	want(t, "a completed step to a vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusBadRequest)
	if a := f.task(t, f.translation); a.VendorTenantID != nil || a.AssignedTo == nil || *a.AssignedTo != f.inLinguist.ID {
		t.Fatalf("the completed task changed hands: person %v vendor %v", a.AssignedTo, a.VendorTenantID)
	}

	// The step completed after the caller read it as in progress: the write
	// itself refuses it.
	err := workflow.AssignToVendor(context.Background(), f.q, f.translation, "in_progress", f.vendor.ID)
	if _, ok := httputil.AsClientError(err); !ok {
		t.Fatalf("assigning a step completed meanwhile: %v, want a client error", err)
	}
	if a := f.task(t, f.translation); a.VendorTenantID != nil || a.AssignedTo == nil || *a.AssignedTo != f.inLinguist.ID {
		t.Fatalf("the step completed meanwhile changed hands: person %v vendor %v", a.AssignedTo, a.VendorTenantID)
	}
}

// A member must have every task's language pair, by base language; the
// picker lists the people who do, and an assignment to anyone else changes
// nothing.
func TestIntegrationVendorCandidatesFitEveryTask(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	both := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "both@vendor.test", "pw", "linguist")
	testutil.SeedLanguagePair(t, f.q, f.vendor.ID, both.ID, "en", "de")
	testutil.SeedLanguagePair(t, f.q, f.vendor.ID, both.ID, "en", "fr")
	task := func(lang string) int64 {
		file := testutil.SeedFile(t, f.q, f.project.ID, "to-"+lang+".txt", db.FileFormatTxt)
		job := testutil.SeedJob(t, f.q, file.ID, lang)
		id := testutil.SeedWorkflow(t, f.q, f.project.SettingsProfileID, job.ID,
			testutil.WorkflowStepSpec{Name: "Translation", StepType: "human", Status: "in_progress"})[0]
		if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, id); err != nil {
			t.Fatal(err)
		}
		return id
	}
	de, fr, deAT := task("de"), task("fr"), task("de-AT")

	type verdict struct{ listed, covers, qualified bool }
	candidates := func(ids ...int64) map[int64]verdict {
		t.Helper()
		parts := make([]string, len(ids))
		for i, id := range ids {
			parts[i] = fmt.Sprint(id)
		}
		r := f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/candidates?task_ids="+strings.Join(parts, ","), nil)
		want(t, "candidates", r, http.StatusOK)
		var body struct {
			Data []struct {
				ID         int64 `json:"id"`
				CoversPair bool  `json:"covers_pair"`
				Qualified  bool  `json:"qualified"`
			} `json:"data"`
		}
		if err := json.Unmarshal([]byte(r.body), &body); err != nil {
			t.Fatal(err)
		}
		out := map[int64]verdict{}
		for _, c := range body.Data {
			out[c.ID] = verdict{true, c.CoversPair, c.Qualified}
		}
		return out
	}
	got := candidates(de, fr)
	if v := got[both.ID]; !v.listed || !v.covers || !v.qualified {
		t.Errorf("the member with both pairs: %+v", v)
	}
	for name, u := range map[string]db.User{"the admin": f.vAdmin, "the project manager": f.vPM} {
		if v := got[u.ID]; !v.listed || v.covers || !v.qualified {
			t.Errorf("%s: %+v; want qualified without the pairs", name, v)
		}
	}
	for name, u := range map[string]db.User{"German only": f.vLing, "French only": f.vNoPair} {
		if v := got[u.ID]; !v.listed || v.qualified {
			t.Errorf("%s for a German and a French task: %+v; want listed, not qualified", name, v)
		}
	}
	if _, ok := got[f.vDisabled.ID]; ok {
		t.Error("a disabled member is listed")
	}
	if v := candidates(deAT)[f.vLing.ID]; !v.qualified || !v.covers {
		t.Errorf("en→de covers en→de-AT: %+v", v)
	}

	const path = "/api/vendor-work/tasks/assign"
	want(t, "German only, to both", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": []int64{de, fr}, "user_id": f.vLing.ID}), http.StatusBadRequest)
	for _, id := range []int64{de, fr} {
		if a := f.task(t, id); a.AssignedTo != nil {
			t.Fatalf("a refused assignment gave task %d away", id)
		}
	}
	want(t, "both pairs, to both", f.as(t, f.vPM, f.vendor, "project_manager", "POST", path,
		map[string]any{"task_ids": []int64{de, fr}, "user_id": both.ID}), http.StatusOK)
}

// The picker is the vendor's managers' own: another vendor gets 404 and
// none of this vendor's people, a linguist 403, a bad list 400.
func TestIntegrationVendorCandidatesAreScoped(t *testing.T) {
	f := newVendorFixture(t)
	want(t, "assign", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
	path := fmt.Sprintf("/api/vendor-work/candidates?task_ids=%d", f.translation)
	want(t, "the vendor's admin", f.as(t, f.vAdmin, f.vendor, "admin", "GET", path, nil), http.StatusOK)
	r := f.as(t, f.otherAdmin, f.otherVendor, "admin", "GET", path, nil)
	want(t, "another vendor", r, http.StatusNotFound)
	if strings.Contains(r.body, "@vendor.test") {
		t.Fatalf("another vendor sees this vendor's people: %s", r.body)
	}
	want(t, "a linguist", f.as(t, f.vLing, f.vendor, "linguist", "GET", path, nil), http.StatusForbidden)
	many := make([]string, 201)
	for i := range many {
		many[i] = fmt.Sprint(i + 1)
	}
	for name, list := range map[string]string{"no ids": "", "a word": "abc", "201 ids": strings.Join(many, ",")} {
		want(t, name, f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/candidates?task_ids="+list, nil), http.StatusBadRequest)
	}
}

// A task completed while an assignment waits for it fails the whole assignment:
// the check and the write see the same locked rows, so the other task is not
// given away.
func TestIntegrationVendorAssignRace(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	for _, id := range []int64{f.translation, f.review} {
		if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = NULL WHERE id = $2`, f.vendor.ID, id); err != nil {
			t.Fatal(err)
		}
	}
	tx, err := f.pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(ctx) //nolint:errcheck // a no-op after Commit
	if _, err := tx.Exec(ctx, `SELECT id FROM job_step_assignments WHERE id = $1 FOR UPDATE`, f.translation); err != nil {
		t.Fatal(err)
	}

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/assign",
			map[string]any{"task_ids": []int64{f.translation, f.review}, "user_id": f.vLing.ID})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	if _, err := tx.Exec(ctx, `UPDATE job_step_assignments SET status = 'completed' WHERE id = $1`, f.translation); err != nil {
		t.Fatal(err)
	}
	if err := tx.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	want(t, "the assignment", <-done, http.StatusBadRequest)
	if a := f.task(t, f.review); a.AssignedTo != nil {
		t.Fatalf("the assignment gave the open task away: person %v", a.AssignedTo)
	}
}
