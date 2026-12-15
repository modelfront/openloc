package vendorwork_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"openloc/internal/testutil"
)

// answerState is what a task's answer columns hold.
type answerState struct {
	answer, reason   *string
	vendor, declined *int64
	sentBy           *int64
	proposed         *time.Time
	deadline         *time.Time
	assignedTo       *int64
}

func (f vendorFixture) answer(t *testing.T, id int64) answerState {
	t.Helper()
	var a answerState
	err := f.pool.QueryRow(context.Background(), `
		SELECT vendor_answer, vendor_decline_reason, vendor_tenant_id, vendor_declined_by, vendor_sent_by,
		       vendor_proposed_deadline, deadline, assigned_to
		FROM job_step_assignments WHERE id = $1`, id).
		Scan(&a.answer, &a.reason, &a.vendor, &a.declined, &a.sentBy, &a.proposed, &a.deadline, &a.assignedTo)
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func wantAnswer(t *testing.T, label string, got answerState, answer string) {
	t.Helper()
	if got.answer == nil || *got.answer != answer {
		t.Fatalf("%s: answer %v, want %q", label, deref(got.answer), answer)
	}
}

func deref(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// sendToVendor has the client's owner put a task in the vendor's queue.
func (f vendorFixture) sendToVendor(t *testing.T, task int64) {
	t.Helper()
	want(t, "send to the vendor", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, task), map[string]any{"vendor_org_id": f.vendor.ID}), http.StatusOK)
}

// taskIDs lists the step assignment ids of a vendor task list response.
func taskIDs(t *testing.T, r *testRec) []int64 {
	t.Helper()
	var body struct {
		Data []struct {
			ID int64 `json:"step_assignment_id"`
		} `json:"data"`
	}
	if err := json.Unmarshal([]byte(r.body), &body); err != nil {
		t.Fatalf("decode %s: %v", r.body, err)
	}
	out := make([]int64, len(body.Data))
	for i, d := range body.Data {
		out[i] = d.ID
	}
	return out
}

// A task the client sends waits for the vendor's answer: it is on the "to
// answer" list, not in the queue, and nobody at the vendor opens it until a
// manager accepts it. Only the vendor's admins and project managers answer,
// and only for their own vendor.
func TestIntegrationVendorAcceptsTask(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	got := f.answer(t, f.translation)
	wantAnswer(t, "a sent task", got, "waiting")
	if got.sentBy == nil || *got.sentBy != f.owner.ID {
		t.Errorf("sent by %v, want the owner %d", got.sentBy, f.owner.ID)
	}

	index := fmt.Sprintf("/api/jobs/%d/editor/index", f.job.ID)
	wantRefused(t, "the admin opens a task not accepted", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), "vendor_task_required")

	toAnswer := f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks?view=answer", nil)
	want(t, "the to-answer list", toAnswer, http.StatusOK)
	if ids := taskIDs(t, toAnswer); len(ids) != 1 || ids[0] != f.translation {
		t.Fatalf("to answer: %v, want [%d]", ids, f.translation)
	}
	if ids := taskIDs(t, f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks?view=queued", nil)); len(ids) != 0 {
		t.Fatalf("the queue holds a task not accepted: %v", ids)
	}
	count := f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks/answer-count", nil)
	want(t, "the to-answer count", count, http.StatusOK)
	if !strings.Contains(count.body, `"count":1`) {
		t.Errorf("to-answer count: %s, want 1", count.body)
	}

	accept := map[string]any{"task_ids": []int64{f.translation}}
	want(t, "a linguist accepts", f.as(t, f.vLing, f.vendor, "linguist", "POST", "/api/vendor-work/tasks/accept", accept), http.StatusForbidden)
	want(t, "another vendor accepts", f.as(t, f.otherAdmin, f.otherVendor, "admin", "POST", "/api/vendor-work/tasks/accept", accept), http.StatusNotFound)
	want(t, "the client accepts", f.as(t, f.owner, f.client, "owner", "POST", "/api/vendor-work/tasks/accept", accept), http.StatusBadRequest)
	wantAnswer(t, "after the refused answers", f.answer(t, f.translation), "waiting")

	want(t, "the project manager accepts", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/accept", accept), http.StatusOK)
	wantAnswer(t, "an accepted task", f.answer(t, f.translation), "accepted")
	want(t, "the admin opens the accepted task", f.as(t, f.vAdmin, f.vendor, "admin", "GET", index, nil), http.StatusOK)
	if ids := taskIDs(t, f.as(t, f.vPM, f.vendor, "project_manager", "GET", "/api/vendor-work/tasks?view=queued", nil)); len(ids) != 1 {
		t.Fatalf("the queue after accepting: %v, want the task", ids)
	}
	want(t, "accepting it again", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/accept", accept), http.StatusConflict)
}

// Giving a waiting task to a member accepts it in the same step; a task with
// a proposed deadline waits for the client and cannot be given to anyone.
func TestIntegrationVendorAssignAccepts(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	f.sendToVendor(t, f.review)

	assign := func(task int64) *testRec {
		return f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/assign", map[string]any{"task_ids": []int64{task}, "user_id": f.vLing.ID})
	}
	want(t, "assign a waiting task", assign(f.translation), http.StatusOK)
	got := f.answer(t, f.translation)
	wantAnswer(t, "an assigned task", got, "accepted")
	if got.assignedTo == nil || *got.assignedTo != f.vLing.ID {
		t.Fatalf("assigned to %v, want the linguist", got.assignedTo)
	}

	propose := map[string]any{"task_ids": []int64{f.review}, "deadline": time.Now().Add(72 * time.Hour).UTC().Format(time.RFC3339)}
	want(t, "propose a deadline", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/propose-deadline", propose), http.StatusOK)
	want(t, "assign a task with a proposal", assign(f.review), http.StatusBadRequest)
	wantAnswer(t, "after the refused assignment", f.answer(t, f.review), "proposed")
}

// Declining needs a reason; the task leaves the vendor and goes back to the
// client unassigned, which sees who declined it and why until it assigns the
// task again.
func TestIntegrationVendorDeclinesTask(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	decline := func(reason string) *testRec {
		return f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/decline", map[string]any{"task_ids": []int64{f.translation}, "reason": reason})
	}
	want(t, "decline without a reason", decline("  "), http.StatusBadRequest)
	want(t, "decline", decline("No reviewer free this week"), http.StatusOK)

	got := f.answer(t, f.translation)
	wantAnswer(t, "a declined task", got, "declined")
	if got.vendor != nil || got.assignedTo != nil {
		t.Fatalf("a declined task is still with vendor %v / person %v", got.vendor, got.assignedTo)
	}
	if got.declined == nil || *got.declined != f.vendor.ID || deref(got.reason) != "No reviewer free this week" {
		t.Fatalf("declined by %v with %q", got.declined, deref(got.reason))
	}

	steps := f.as(t, f.owner, f.client, "owner", "GET", fmt.Sprintf("/api/jobs/%d/workflow/steps", f.job.ID), nil)
	want(t, "the client's job steps", steps, http.StatusOK)
	for _, s := range []string{`"vendor_answer":"declined"`, `"declined_by_vendor_name":"Vendor One"`, `"vendor_decline_reason":"No reviewer free this week"`} {
		if !strings.Contains(steps.body, s) {
			t.Errorf("the client's job steps miss %s: %s", s, steps.body)
		}
	}
	if ids := taskIDs(t, f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/tasks?view=all", nil)); len(ids) != 0 {
		t.Errorf("the vendor still lists the declined task: %v", ids)
	}
	want(t, "decline it again", decline("again"), http.StatusNotFound)

	want(t, "the client assigns it in house", f.as(t, f.owner, f.client, "owner", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.translation), map[string]any{"user_id": f.inLinguist.ID}), http.StatusOK)
	got = f.answer(t, f.translation)
	if got.answer != nil || got.declined != nil || got.reason != nil {
		t.Fatalf("the decline outlived the new assignment: %+v", got)
	}
}

// A declined step that comes up in the workflow does not go back to its
// default vendor: it starts with nobody, so the client decides.
func TestIntegrationDeclinedStepKeepsOffItsDefaultVendor(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	f.sendToVendor(t, f.review)
	want(t, "decline the review", f.as(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/decline",
		map[string]any{"task_ids": []int64{f.review}, "reason": "Out of scope"}), http.StatusOK)

	want(t, "the client completes the translation", f.as(t, f.inLinguist, f.client, "linguist", "POST",
		fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	got := f.answer(t, f.review)
	if got.vendor != nil {
		t.Fatalf("the declined review went back to vendor %d", *got.vendor)
	}
	wantAnswer(t, "the started review", got, "declined")
}

// The vendor proposes another deadline; the client approves it (the deadline
// changes and the task is accepted) or rejects it (the task waits for the
// vendor again). Only the client's managers decide, on their own jobs.
func TestIntegrationVendorProposesDeadline(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	proposed := time.Now().Add(96 * time.Hour).UTC().Truncate(time.Second)
	propose := func(at time.Time) *testRec {
		return f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/propose-deadline",
			map[string]any{"task_ids": []int64{f.translation}, "deadline": at.Format(time.RFC3339)})
	}
	want(t, "propose a past deadline", propose(time.Now().Add(-time.Hour)), http.StatusBadRequest)
	want(t, "propose", propose(proposed), http.StatusOK)
	got := f.answer(t, f.translation)
	wantAnswer(t, "a proposal", got, "proposed")
	if got.proposed == nil || !got.proposed.Equal(proposed) {
		t.Fatalf("proposed %v, want %v", got.proposed, proposed)
	}

	verdict := fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/vendor-deadline", f.job.ID, f.translation)
	want(t, "a client linguist decides", f.as(t, f.inLinguist, f.client, "linguist", "POST", verdict, map[string]any{"approve": true}), http.StatusForbidden)
	otherOwner := testutil.SeedUserWithRole(t, f.q, f.otherClient.ID, "owner@other.test", "pw", "owner")
	want(t, "another client decides", f.as(t, otherOwner, f.otherClient, "owner", "POST", verdict, map[string]any{"approve": true}), http.StatusNotFound)

	want(t, "the client rejects it", f.as(t, f.owner, f.client, "owner", "POST", verdict, map[string]any{"approve": false}), http.StatusOK)
	got = f.answer(t, f.translation)
	wantAnswer(t, "a rejected proposal", got, "waiting")
	if got.proposed != nil || (got.deadline != nil && got.deadline.Equal(proposed)) {
		t.Fatalf("a rejected proposal changed the task: %+v", got)
	}
	want(t, "deciding with no proposal", f.as(t, f.owner, f.client, "owner", "POST", verdict, map[string]any{"approve": true}), http.StatusConflict)

	want(t, "propose again", propose(proposed), http.StatusOK)
	want(t, "the client approves it", f.as(t, f.owner, f.client, "owner", "POST", verdict, map[string]any{"approve": true}), http.StatusOK)
	got = f.answer(t, f.translation)
	wantAnswer(t, "an approved proposal", got, "accepted")
	if got.deadline == nil || !got.deadline.Equal(proposed) || got.proposed != nil {
		t.Fatalf("approved: deadline %v proposed %v, want %v", got.deadline, got.proposed, proposed)
	}
}

// The client setting a new deadline on a task with a proposal answers it
// with its own date: the vendor is asked again.
func TestIntegrationClientDeadlineReopensProposal(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	want(t, "propose", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/propose-deadline",
		map[string]any{"task_ids": []int64{f.translation}, "deadline": time.Now().Add(96 * time.Hour).UTC().Format(time.RFC3339)}), http.StatusOK)
	want(t, "the client sets its own deadline", f.as(t, f.owner, f.client, "owner", "PATCH",
		fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/deadline", f.job.ID, f.translation),
		map[string]any{"deadline": time.Now().Add(48 * time.Hour).UTC().Format(time.RFC3339)}), http.StatusOK)
	got := f.answer(t, f.translation)
	wantAnswer(t, "after the client's deadline", got, "waiting")
	if got.proposed != nil {
		t.Fatalf("the proposal outlived the client's deadline: %v", got.proposed)
	}
}

// The vendor's answers are on the client's project History, under the
// vendor's name, never its member's.
func TestIntegrationVendorAnswersInHistory(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	f.sendToVendor(t, f.review)
	want(t, "accept", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/accept", map[string]any{"task_ids": []int64{f.translation}}), http.StatusOK)
	want(t, "decline", f.as(t, f.vPM, f.vendor, "project_manager", "POST", "/api/vendor-work/tasks/decline", map[string]any{"task_ids": []int64{f.review}, "reason": "Too short notice"}), http.StatusOK)

	rows, err := f.pool.Query(context.Background(),
		`SELECT actor_id, details FROM project_events WHERE project_id = $1 AND event_type = 'workflow.step_vendor_answered' ORDER BY id`, f.project.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	var answers []string
	for rows.Next() {
		var actor *int64
		var details map[string]any
		if err := rows.Scan(&actor, &details); err != nil {
			t.Fatal(err)
		}
		if actor != nil || details["actor_name"] != "Vendor One" {
			t.Errorf("an answer names actor %v / %v, want the vendor org only", actor, details["actor_name"])
		}
		answers = append(answers, fmt.Sprint(details["answer"], ":", details["step"]))
	}
	if strings.Join(answers, ",") != "accepted:Translation,declined:Review" {
		t.Fatalf("History has %v", answers)
	}
}

// The vendor's tasks list carries the answer and a proposed deadline.
func TestIntegrationVendorTaskListShowsAnswer(t *testing.T) {
	f := newVendorFixture(t)
	f.sendToVendor(t, f.translation)
	r := f.as(t, f.vAdmin, f.vendor, "admin", "GET", "/api/vendor-work/tasks?view=answer", nil)
	want(t, "the list", r, http.StatusOK)
	if !strings.Contains(r.body, `"vendor_answer":"waiting"`) {
		t.Errorf("the list misses the answer: %s", r.body)
	}
	project := f.as(t, f.vAdmin, f.vendor, "admin", "GET", fmt.Sprintf("/api/vendor-work/projects/%d", f.project.ID), nil)
	want(t, "the vendor's project", project, http.StatusOK)
	if !strings.Contains(project.body, `"vendor_answer":"waiting"`) {
		t.Errorf("the vendor's project misses the answer: %s", project.body)
	}
}
