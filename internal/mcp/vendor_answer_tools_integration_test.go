package mcp_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	"openloc/internal/testutil"
)

// vendorAnswer is a task's answer as the database holds it.
type vendorAnswer struct {
	answer, reason *string
	proposed, due  pgtype.Timestamptz
	vendorTenantID *int64
}

func (f *vendorMCPFixture) answerOf(t *testing.T, taskID int64) vendorAnswer {
	t.Helper()
	var a vendorAnswer
	if err := f.pool.QueryRow(context.Background(), `
		SELECT vendor_answer, vendor_decline_reason, vendor_proposed_deadline, deadline, vendor_tenant_id
		FROM job_step_assignments WHERE id = $1`, taskID).
		Scan(&a.answer, &a.reason, &a.proposed, &a.due, &a.vendorTenantID); err != nil {
		t.Fatal(err)
	}
	return a
}

// sendBackToAnswer puts the fixture's tasks back in the vendor's queue,
// waiting for its answer, as a fresh assignment leaves them.
func (f *vendorMCPFixture) sendBackToAnswer(t *testing.T, taskIDs ...int64) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(),
		`UPDATE job_step_assignments SET assigned_to = NULL, vendor_answer = 'waiting' WHERE id = ANY($1)`, taskIDs); err != nil {
		t.Fatal(err)
	}
}

func strOr(s *string) string {
	if s == nil {
		return "<nil>"
	}
	return *s
}

// A vendor's manager answers the client's tasks with the AI tool: accept,
// propose another deadline, decline with a reason. Another vendor's admin
// answers none of them.
func TestIntegrationMCPAnswerVendorTasks(t *testing.T) {
	f := newVendorMCPFixture(t)
	f.sendBackToAnswer(t, f.translationTask, f.reviewTask)
	admin := connect(t, f.url, f.tokAdmin)
	answer := func(args map[string]any) (bool, string) {
		return callTool(t, admin, "openloc_answer_vendor_tasks", args, nil)
	}

	if isErr, _ := answer(map[string]any{"task_ids": []int64{f.translationTask}, "answer": "maybe"}); !isErr {
		t.Error("an unknown answer was taken")
	}
	if isErr, _ := answer(map[string]any{"task_ids": []int64{f.reviewTask}, "answer": "propose_deadline", "deadline": "next friday"}); !isErr {
		t.Error("a deadline that is not RFC 3339 was taken")
	}
	if a := f.answerOf(t, f.reviewTask); strOr(a.answer) != "waiting" {
		t.Fatalf("after the refused calls the task's answer is %s, want waiting", strOr(a.answer))
	}

	if isErr, text := answer(map[string]any{"task_ids": []int64{f.translationTask}, "answer": "accept"}); isErr {
		t.Fatalf("accept: %s", text)
	}
	if a := f.answerOf(t, f.translationTask); strOr(a.answer) != "accepted" {
		t.Errorf("the accepted task's answer is %s", strOr(a.answer))
	}

	proposed := time.Now().UTC().Add(96 * time.Hour).Truncate(time.Second)
	if isErr, text := answer(map[string]any{"task_ids": []int64{f.reviewTask}, "answer": "propose_deadline", "deadline": proposed.Format(time.RFC3339)}); isErr {
		t.Fatalf("propose a deadline: %s", text)
	}
	if a := f.answerOf(t, f.reviewTask); strOr(a.answer) != "proposed" || !a.proposed.Valid || !a.proposed.Time.Equal(proposed) {
		t.Errorf("the task after the proposal: answer %s, proposed %v, want proposed %v", strOr(a.answer), a.proposed.Time, proposed)
	}

	other := connect(t, f.url, f.tokOtherAdmin)
	for _, a := range []map[string]any{
		{"task_ids": []int64{f.reviewTask}, "answer": "accept"},
		{"task_ids": []int64{f.reviewTask}, "answer": "decline", "reason": "Not ours"},
	} {
		if isErr, _ := callTool(t, other, "openloc_answer_vendor_tasks", a, nil); !isErr {
			t.Errorf("another vendor's admin answered %v on this vendor's task", a["answer"])
		}
	}
	if a := f.answerOf(t, f.reviewTask); strOr(a.answer) != "proposed" || !a.proposed.Time.Equal(proposed) {
		t.Errorf("another vendor's admin changed the task: answer %s, proposed %v", strOr(a.answer), a.proposed.Time)
	}

	if isErr, text := answer(map[string]any{"task_ids": []int64{f.reviewTask}, "answer": "decline", "reason": "Out of scope"}); isErr {
		t.Fatalf("decline: %s", text)
	}
	a := f.answerOf(t, f.reviewTask)
	if strOr(a.answer) != "declined" || strOr(a.reason) != "Out of scope" || a.vendorTenantID != nil || a.proposed.Valid {
		t.Errorf("the declined task: answer %s, reason %s, vendor %v, proposed %v; want declined, the reason, back with the client, no proposal",
			strOr(a.answer), strOr(a.reason), a.vendorTenantID, a.proposed.Valid)
	}
}

// The client's owner approves the deadline its vendor proposed with the AI
// tool: it becomes the task's deadline and the task is accepted. Another
// org's owner reaches neither the job nor the task.
func TestIntegrationMCPAnswerVendorDeadline(t *testing.T) {
	f := newVendorMCPFixture(t)
	f.sendBackToAnswer(t, f.translationTask)
	proposed := time.Now().UTC().Add(96 * time.Hour).Truncate(time.Second)
	f.http(t, f.vAdmin, f.vendor, "admin", "POST", "/api/vendor-work/tasks/propose-deadline",
		map[string]any{"task_ids": []int64{f.translationTask}, "deadline": proposed.Format(time.RFC3339)})
	args := map[string]any{"job_id": f.job.ID, "step_assignment_id": f.translationTask, "approve": true}

	stranger := testutil.SeedTenant(t, f.q, "Stranger Org")
	strangerOwner := testutil.SeedUserWithRole(t, f.q, stranger.ID, "owner@stranger.test", "pw", "owner")
	strangerTok := testutil.SeedAPIToken(t, f.q, stranger.ID, strangerOwner.ID, auth.CapabilityWrite, time.Hour)
	if isErr, _ := callTool(t, connect(t, f.url, strangerTok), "openloc_answer_vendor_deadline", args, nil); !isErr {
		t.Error("another org's owner answered this client's vendor deadline")
	}
	if a := f.answerOf(t, f.translationTask); strOr(a.answer) != "proposed" || a.due.Valid {
		t.Fatalf("after the stranger's call the task is %s with deadline %v, want still proposed with none", strOr(a.answer), a.due.Time)
	}

	ownerTok := testutil.SeedAPIToken(t, f.q, f.client.ID, f.owner.ID, auth.CapabilityWrite, time.Hour)
	var out struct {
		StepAssignmentID int64 `json:"step_assignment_id"`
		Approved         bool  `json:"approved"`
	}
	if isErr, text := callTool(t, connect(t, f.url, ownerTok), "openloc_answer_vendor_deadline", args, &out); isErr {
		t.Fatalf("approve: %s", text)
	}
	if out.StepAssignmentID != f.translationTask || !out.Approved {
		t.Errorf("the tool answered %+v", out)
	}
	a := f.answerOf(t, f.translationTask)
	if strOr(a.answer) != "accepted" || !a.due.Valid || !a.due.Time.Equal(proposed) || a.proposed.Valid {
		t.Errorf("the approved task: answer %s, deadline %v, proposal left %v; want accepted, due %v, no proposal",
			strOr(a.answer), a.due.Time, a.proposed.Valid, proposed)
	}
}
