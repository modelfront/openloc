package translation_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"reflect"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/stepround"
	"openloc/internal/testutil"
)

// What automation and the bulk actions do with a segment after an Unconfirm.

// newestHistory is the kind and details.source of the row's newest history event.
func (f *confirmFixture) newestHistory(t *testing.T, id int64) (kind, source string) {
	t.Helper()
	if err := f.pool.QueryRow(context.Background(), `
		SELECT kind::text, COALESCE(details->>'source', '') FROM translation_history
		WHERE translation_id = $1 ORDER BY created_at DESC, id DESC LIMIT 1`, id).Scan(&kind, &source); err != nil {
		t.Fatalf("newest history of %d: %v", id, err)
	}
	return kind, source
}

func (f *confirmFixture) text(t *testing.T, id int64) string {
	t.Helper()
	var text string
	if err := f.pool.QueryRow(context.Background(),
		"SELECT COALESCE(active_text, '') FROM translations WHERE id = $1", id).Scan(&text); err != nil {
		t.Fatal(err)
	}
	return text
}

func (f *confirmFixture) autoApprovedRow(t *testing.T, source, target string, pos int32) int64 {
	t.Helper()
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, source, pos)
	id := testutil.SeedTranslation(t, f.q, seg.ID, "es", db.TranslationStatusAutoApproved).ID
	f.setText(t, id, target)
	return id
}

// A segment that was auto-approved stays a machine's approval through an
// Unconfirm: a bulk Confirm or a Lock puts it back to auto-approved and writes
// no TM entry, with the AI verdict that approved it or without one (as a
// bilingual import leaves it). History records the approval that came back.
func TestIntegrationUnconfirm_AutoApprovedStaysOutOfTM(t *testing.T) {
	f := newConfirmFixture(t)
	withVerdict := f.autoApprovedRow(t, "Perhaps", "Quizás", 21)
	f.exec(t, "UPDATE translations SET predict_outcome = 'approved' WHERE id = $1", withVerdict)
	toLock := f.autoApprovedRow(t, "Always", "Siempre", 22)

	ids := []int64{f.autoApproved, withVerdict, toLock}
	if res := decodeResult(t, f.bulk(t, "unconfirm", ids, "owner")); len(res.Applied) != len(ids) {
		t.Fatalf("unconfirm: %+v, want all of %v applied", res, ids)
	}

	confirmed := []int64{f.autoApproved, withVerdict}
	if res := decodeResult(t, f.bulk(t, "confirm", confirmed, "owner")); !reflect.DeepEqual(res.Applied, confirmed) {
		t.Fatalf("confirm: %+v, want %v applied", res, confirmed)
	}
	if res := decodeResult(t, f.bulk(t, "lock", []int64{toLock}, "owner")); !reflect.DeepEqual(res.Applied, []int64{toLock}) {
		t.Fatalf("lock: %+v, want [%d] applied", res, toLock)
	}

	for id, source := range map[int64]string{f.autoApproved: "No", withVerdict: "Perhaps", toLock: "Always"} {
		if st, _ := f.status(t, id); st != db.TranslationStatusAutoApproved {
			t.Errorf("%q: status = %s, want auto_approved again", source, st)
		}
		if f.inTM(t, source) {
			t.Errorf("%q: machine-approved text reached TM", source)
		}
	}
	for id, want := range map[int64]string{f.autoApproved: "confirm", withVerdict: "confirm", toLock: "lock"} {
		if kind, source := f.newestHistory(t, id); kind != "auto_approved" || source != want {
			t.Errorf("row %d: newest history = %s from %q, want auto_approved from %q", id, kind, source, want)
		}
	}
}

// A person's draft after the Unconfirm makes the segment theirs: the bulk
// Confirm approves it as a person's and writes TM.
func TestIntegrationUnconfirm_EditedAfterwardsIsAPersonsConfirm(t *testing.T) {
	f := newConfirmFixture(t)
	if res := decodeResult(t, f.bulk(t, "unconfirm", []int64{f.autoApproved}, "owner")); len(res.Applied) != 1 {
		t.Fatalf("unconfirm: %+v", res)
	}
	draft := fmt.Sprintf("/api/files/%d/translations/%d/draft", f.job.FileID, f.autoApproved)
	rec := testutil.DoRequestWithRole(t, f.router, "PUT", draft, map[string]any{"human_text": "Nop"}, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	if res := decodeResult(t, f.bulk(t, "confirm", []int64{f.autoApproved}, "owner")); len(res.Applied) != 1 {
		t.Fatalf("confirm: %+v", res)
	}
	if st, _ := f.status(t, f.autoApproved); st != db.TranslationStatusApproved {
		t.Errorf("status = %s, want approved (a person's confirm)", st)
	}
	if !f.inTM(t, "No") {
		t.Error("a person's confirmed edit did not reach TM")
	}
}

// A bulk Confirm that re-approves machine-approved text nobody unconfirmed
// records no history event: only an approval that comes back after an
// Unconfirm does.
func TestIntegrationConfirmSelection_ReapprovalWithoutUnconfirmWritesNoHistory(t *testing.T) {
	f := newConfirmFixture(t)
	id := f.autoApprovedRow(t, "Perhaps", "Quizás", 21)
	f.exec(t, "UPDATE translations SET status = 'needs_review', predict_outcome = 'approved' WHERE id = $1", id)

	if res := decodeResult(t, f.bulk(t, "confirm", []int64{id}, "owner")); len(res.Applied) != 1 {
		t.Fatalf("confirm: %+v", res)
	}
	if st, _ := f.status(t, id); st != db.TranslationStatusAutoApproved {
		t.Fatalf("status = %s, want auto_approved", st)
	}
	var events int
	if err := f.pool.QueryRow(context.Background(), "SELECT count(*) FROM translation_history WHERE translation_id = $1", id).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("history events = %d, want none", events)
	}
}

// Apply TM leaves a segment a person unconfirmed alone, with the text it has:
// it neither fills it from TM nor approves it again. A segment nobody
// unconfirmed is still filled in the same run.
func TestIntegrationUnconfirm_ApplyTMLeavesItAlone(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	testutil.SeedTMEntry(t, f.q, f.tmID, "en", "es", "Perhaps", "Tal vez")
	testutil.SeedTMEntry(t, f.q, f.tmID, "en", "es", "Always", "Siempre")
	row := func(source string, pos int32) int64 {
		seg := testutil.SeedSegment(t, f.q, f.job.FileID, source, pos)
		id := testutil.SeedTranslation(t, f.q, seg.ID, "es", db.TranslationStatusApproved).ID
		f.setText(t, id, "Quizás")
		return id
	}
	unconfirmed, untouched := row("Perhaps", 21), row("Always", 22)
	f.exec(t, "UPDATE translations SET status = 'needs_review' WHERE id = $1", untouched)
	if res := decodeResult(t, f.bulk(t, "unconfirm", []int64{unconfirmed}, "owner")); len(res.Applied) != 1 {
		t.Fatalf("unconfirm: %+v", res)
	}

	svc := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), nil)
	if _, err := svc.TranslateFile(ctx, f.tenantID, f.job.FileID, "en", "es", nil, pipeline.TranslatePhases{UseTM: true, TranslationIDs: []int64{unconfirmed, untouched}}); err != nil {
		t.Fatalf("TranslateFile: %v", err)
	}

	if st, _ := f.status(t, unconfirmed); st != db.TranslationStatusNeedsReview || f.text(t, unconfirmed) != "Quizás" {
		t.Errorf("unconfirmed segment = %s %q, want needs_review with its own text", st, f.text(t, unconfirmed))
	}
	if kind, source := f.newestHistory(t, unconfirmed); kind != "unconfirmed" || source != "unconfirm" {
		t.Errorf("unconfirmed segment: newest history = %s from %q, want the Unconfirm", kind, source)
	}
	if got := f.text(t, untouched); got != "Siempre" {
		t.Errorf("segment nobody unconfirmed = %q, want the TM match: Apply TM did not run", got)
	}

	// A run that read the segment before the Unconfirm reaches its write after
	// it: the write itself refuses the segment.
	tmText := "Tal vez"
	if _, err := f.q.UpdateTranslationTMFuzzy(ctx, db.UpdateTranslationTMFuzzyParams{ID: unconfirmed, ActiveText: &tmText}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("TM write on the unconfirmed segment: err = %v, want no row written", err)
	}
	if got := f.text(t, unconfirmed); got != "Quizás" {
		t.Errorf("unconfirmed segment after the late write = %q, want its own text", got)
	}
}

// An AI verdict that does not approve ends the machine's approval: a segment
// an AI step rejects after the Unconfirm is a person's to confirm, in bulk or
// by a lock.
func TestIntegrationUnconfirm_LaterAIRejectionIsAPersonsConfirm(t *testing.T) {
	f := newConfirmFixture(t)
	toLock := f.autoApprovedRow(t, "Always", "Siempre", 22)
	ids := []int64{f.autoApproved, toLock}
	if res := decodeResult(t, f.bulk(t, "unconfirm", ids, "owner")); len(res.Applied) != len(ids) {
		t.Fatalf("unconfirm: %+v, want all of %v applied", res, ids)
	}
	// An AI step that rejects a segment waiting for review stores its verdict
	// and writes no history event.
	f.exec(t, "UPDATE translations SET predict_outcome = 'rejected' WHERE id = ANY($1)", ids)

	if res := decodeResult(t, f.bulk(t, "confirm", []int64{f.autoApproved}, "owner")); len(res.Applied) != 1 {
		t.Fatalf("confirm: %+v, want [%d] applied", res, f.autoApproved)
	}
	if res := decodeResult(t, f.bulk(t, "lock", []int64{toLock}, "owner")); !reflect.DeepEqual(res.Applied, []int64{toLock}) {
		t.Fatalf("lock: %+v, want [%d] applied", res, toLock)
	}

	for id, source := range map[int64]string{f.autoApproved: "No", toLock: "Always"} {
		if st, _ := f.status(t, id); st != db.TranslationStatusApproved {
			t.Errorf("%q, rejected after the Unconfirm: status = %s, want approved (a person's)", source, st)
		}
	}
	if !f.inTM(t, "No") {
		t.Error("a person's bulk confirm of text the AI rejected did not reach TM")
	}
}

// A manager's Unconfirm on a completed task reopens the task, and the reopen
// gives every other segment the status its closed round recorded. The
// unconfirmed segments stay unconfirmed: the reopen does not approve them
// again.
func TestIntegrationUnconfirm_ReopenKeepsTheUnconfirm(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	steps := testutil.SeedWorkflow(t, f.q, f.settingsProfile, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &f.userID, Status: "completed"})
	seg := testutil.SeedSegment(t, f.q, f.job.FileID, "Perhaps", 21)
	other := testutil.SeedTranslation(t, f.q, seg.ID, "es", db.TranslationStatusApproved).ID
	f.setText(t, other, "Quizás")
	if err := stepround.Open(ctx, f.q, f.job.ID, steps[0], stepround.Keep); err != nil {
		t.Fatal(err)
	}
	if err := stepround.Close(ctx, f.q, steps[0], stepround.Completed); err != nil {
		t.Fatal(err)
	}

	res := decodeResult(t, f.bulk(t, "unconfirm", []int64{f.approved}, "owner"))
	if !res.TaskReopened || !reflect.DeepEqual(res.Applied, []int64{f.approved}) {
		t.Fatalf("selection: %+v, want applied [%d] with task_reopened", res, f.approved)
	}
	if st, _ := f.status(t, f.approved); st != db.TranslationStatusNeedsReview {
		t.Errorf("selection: status = %s, want needs_review after the reopen", st)
	}
	if st, _ := f.status(t, other); st != db.TranslationStatusApproved {
		t.Errorf("a segment nobody unconfirmed = %s, want approved as the round left it", st)
	}

	// The single route, on a task completed again.
	f.exec(t, "UPDATE job_step_assignments SET status = 'completed' WHERE id = $1", steps[0])
	if err := stepround.Close(ctx, f.q, steps[0], stepround.Completed); err != nil {
		t.Fatal(err)
	}
	single := fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", f.job.FileID, other)
	rec := testutil.DoRequestWithRole(t, f.router, "POST", single, nil, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	if st, _ := f.status(t, other); st != db.TranslationStatusNeedsReview {
		t.Errorf("single: status = %s, want needs_review after the reopen", st)
	}
}

// A lock approves a segment on a completed task without reopening it, so the
// segment is approved although the task's closed round recorded it as waiting
// for review. A manager's Unconfirm reopens the task, the reopen puts the
// segment back to the round's status, and the Unconfirm still counts it: it is
// applied, with its event, on both routes.
func TestIntegrationUnconfirm_ApprovedAfterTheRoundClosed(t *testing.T) {
	f := newConfirmFixture(t)
	ctx := context.Background()
	steps := testutil.SeedWorkflow(t, f.q, f.settingsProfile, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &f.userID, Status: "completed"})
	var ids []int64
	for i, source := range []string{"Perhaps", "Always"} {
		seg := testutil.SeedSegment(t, f.q, f.job.FileID, source, int32(21+i))
		id := testutil.SeedTranslation(t, f.q, seg.ID, "es", db.TranslationStatusNeedsReview).ID
		f.setText(t, id, source+" (es)")
		ids = append(ids, id)
	}
	closeRound := func() {
		t.Helper()
		f.exec(t, "UPDATE job_step_assignments SET status = 'completed' WHERE id = $1", steps[0])
		if err := stepround.Close(ctx, f.q, steps[0], stepround.Completed); err != nil {
			t.Fatal(err)
		}
	}
	lockAndUnlock := func(id int64) {
		t.Helper()
		for _, action := range []string{"lock", "unlock"} {
			if res := decodeResult(t, f.bulk(t, action, []int64{id}, "owner")); !reflect.DeepEqual(res.Applied, []int64{id}) {
				t.Fatalf("%s: %+v, want [%d] applied", action, res, id)
			}
		}
		if st, _ := f.status(t, id); st != db.TranslationStatusApproved {
			t.Fatalf("after lock and unlock: status = %s, want approved", st)
		}
	}
	unconfirmed := func(route string, id int64) {
		t.Helper()
		if st, _ := f.status(t, id); st != db.TranslationStatusNeedsReview {
			t.Errorf("%s: status = %s, want needs_review", route, st)
		}
		if kind, source := f.newestHistory(t, id); kind != "unconfirmed" || source != "unconfirm" {
			t.Errorf("%s: newest history = %s/%s, want the Unconfirm's event", route, kind, source)
		}
		var taskStatus string
		if err := f.pool.QueryRow(ctx, "SELECT status FROM job_step_assignments WHERE id = $1", steps[0]).Scan(&taskStatus); err != nil {
			t.Fatal(err)
		}
		if taskStatus == "completed" {
			t.Errorf("%s: the task is still completed, want it reopened", route)
		}
	}

	if err := stepround.Open(ctx, f.q, f.job.ID, steps[0], stepround.Keep); err != nil {
		t.Fatal(err)
	}
	closeRound()
	lockAndUnlock(ids[0])
	res := decodeResult(t, f.bulk(t, "unconfirm", []int64{ids[0]}, "owner"))
	if !res.TaskReopened || !reflect.DeepEqual(res.Applied, []int64{ids[0]}) {
		t.Errorf("selection: %+v, want applied [%d] with task_reopened", res, ids[0])
	}
	unconfirmed("selection", ids[0])

	closeRound()
	lockAndUnlock(ids[1])
	single := fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", f.job.FileID, ids[1])
	rec := testutil.DoRequestWithRole(t, f.router, "POST", single, nil, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)
	unconfirmed("single", ids[1])
}
