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

// handoffNote is the hand-off note stored on a task, nil when it has none.
func (f vendorFixture) handoffNote(t *testing.T, id int64) *string {
	t.Helper()
	var note *string
	if err := f.pool.QueryRow(context.Background(), `SELECT handoff_note FROM job_step_assignments WHERE id = $1`, id).Scan(&note); err != nil {
		t.Fatal(err)
	}
	return note
}

func wantNote(t *testing.T, label string, got *string, want string) {
	t.Helper()
	switch {
	case want == "" && got != nil:
		t.Errorf("%s: hand-off note %q, want none", label, *got)
	case want != "" && got == nil:
		t.Errorf("%s: no hand-off note, want %q", label, want)
	case want != "" && *got != want:
		t.Errorf("%s: hand-off note %q, want %q", label, *got, want)
	}
}

// A delivery with no comment passes nothing on: the linguist's hand-in
// comment stays with the vendor, out of the client's next step and out of
// the project's history.
func TestIntegrationDeliveryWithNoCommentPassesNothingOn(t *testing.T) {
	f := newHandInFixture(t)
	advance := fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID)
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", advance, map[string]any{"comment": "Internal: ask Vera first"}), http.StatusOK)
	want(t, "deliver", f.as(t, f.vAdmin, f.vendor, "admin", "POST", advance, map[string]any{}), http.StatusOK)

	if got := f.task(t, f.translation); got.Status != "completed" {
		t.Fatalf("the client's task is %s after delivery", got.Status)
	}
	wantNote(t, "the next step", f.handoffNote(t, f.review), "")
	var advanced, quoted int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FILTER (WHERE event_type = 'workflow.step_advanced'),
		        count(*) FILTER (WHERE details::text LIKE '%ask Vera%')
		 FROM project_events WHERE project_id = $1`, f.project.ID).Scan(&advanced, &quoted); err != nil {
		t.Fatal(err)
	}
	if advanced != 1 {
		t.Fatalf("%d step-advanced events in the project's history, want 1", advanced)
	}
	if quoted != 0 {
		t.Errorf("the project's history quotes the linguist's hand-in comment")
	}
}

// One Complete request delivers several tasks, each with its own comment: a
// job named in "comments" gets that comment, and an empty one passes nothing
// on even when the request has a comment for the rest.
func TestIntegrationDeliveryCommentPerTask(t *testing.T) {
	f := newHandInFixture(t)
	// Two more German jobs of the project, each on a Translation step the
	// vendor's linguist holds, with a Review step after it.
	type task struct{ job, id, review int64 }
	tasks := []task{{f.job.ID, f.translation, f.review}}
	for _, name := range []string{"appendix.txt", "glossary.txt"} {
		file := testutil.SeedFile(t, f.q, f.project.ID, name, db.FileFormatTxt)
		job := testutil.SeedJob(t, f.q, file.ID, "de")
		id := testutil.AssignStep(t, f.q, job.ID, f.translationStep, testutil.WorkflowStepSpec{Status: "in_progress"})
		review := testutil.AssignStep(t, f.q, job.ID, f.reviewStep, testutil.WorkflowStepSpec{})
		want(t, "send "+name, f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", job.ID, id), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
		want(t, "assign "+name, f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign",
			map[string]any{"task_ids": []int64{id}, "user_id": f.vLing.ID}), http.StatusOK)
		tasks = append(tasks, task{job.ID, id, review})
	}
	steps := map[string]int64{}
	for i, k := range tasks {
		want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", k.job),
			map[string]any{"comment": fmt.Sprintf("Internal note %d", i)}), http.StatusOK)
		steps[fmt.Sprint(k.job)] = k.id
	}

	own, empty, rest := tasks[0], tasks[1], tasks[2]
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d,%d,%d", f.project.ID, own.job, empty.job, rest.job)
	r := f.as(t, f.vAdmin, f.vendor, "admin", "POST", complete, map[string]any{
		"comment":  "For every reviewer",
		"comments": map[string]string{fmt.Sprint(own.job): "For the handbook's reviewer", fmt.Sprint(empty.job): ""},
		"steps":    steps,
	})
	want(t, "deliver the three tasks", r, http.StatusOK)
	for _, k := range tasks {
		if got := f.task(t, k.id); got.Status != "completed" {
			t.Fatalf("task %d is %s after delivery: %s", k.id, got.Status, r.body)
		}
	}
	wantNote(t, "a comment of its own", f.handoffNote(t, own.review), "For the handbook's reviewer")
	wantNote(t, "an empty comment of its own", f.handoffNote(t, empty.review), "")
	wantNote(t, "the request's comment", f.handoffNote(t, rest.review), "For every reviewer")
}

// A comment for a job outside the request, or one that is too long, refuses
// the whole request before any task is delivered.
func TestIntegrationDeliveryCommentPerTaskIsChecked(t *testing.T) {
	f := newHandInFixture(t)
	want(t, "hand in", f.as(t, f.vLing, f.vendor, "linguist", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	complete := fmt.Sprintf("/api/projects/%d/editor/complete?jobs=%d", f.project.ID, f.job.ID)
	steps := map[string]int64{fmt.Sprint(f.job.ID): f.translation}
	for label, comments := range map[string]map[string]string{
		"a job outside the request":  {fmt.Sprint(f.job.ID + 1000): "Not yours"},
		"a comment that is too long": {fmt.Sprint(f.job.ID): strings.Repeat("a", 4001)},
	} {
		r := f.as(t, f.vAdmin, f.vendor, "admin", "POST", complete, map[string]any{"comments": comments, "steps": steps})
		want(t, label, r, http.StatusBadRequest)
		if got := f.task(t, f.translation); got.Status != "in_progress" {
			t.Fatalf("%s: the task is %s after a refused request", label, got.Status)
		}
	}
}
