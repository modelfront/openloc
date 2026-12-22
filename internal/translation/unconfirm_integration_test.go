package translation_test

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/qa"
	"openloc/internal/segmentbulk"
	"openloc/internal/testutil"
	"openloc/internal/translation"
)

// Unconfirm takes a segment's confirmation away and changes nothing else:
// the text, where it came from, the AI verdict, the QA findings and the
// translation memory stay. Anyone who may confirm may unconfirm.

func (f *lockFixture) unconfirmOne(t *testing.T, id, userID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", f.fileID, id), userID, role, nil)
}

func (f *lockFixture) unconfirmSelection(t *testing.T, ids []int64, userID int64, role string) *httptest.ResponseRecorder {
	t.Helper()
	return f.post(t, fmt.Sprintf("/api/jobs/%d/translations/unconfirm", f.jobID), userID, role,
		map[string]any{"translation_ids": ids})
}

func (f *lockFixture) exec(t *testing.T, sql string, args ...any) {
	t.Helper()
	if _, err := f.pool.Exec(context.Background(), sql, args...); err != nil {
		t.Fatalf("%s: %v", sql, err)
	}
}

// unconfirmedEvents are the segment's `unconfirmed` history rows, newest first.
func (f *lockFixture) unconfirmedEvents(t *testing.T, id int64) []db.ListTranslationHistoryRow {
	t.Helper()
	rows, err := f.q.ListTranslationHistory(context.Background(), db.ListTranslationHistoryParams{TranslationID: id})
	if err != nil {
		t.Fatalf("history: %v", err)
	}
	var out []db.ListTranslationHistoryRow
	for _, r := range rows {
		if r.Kind == db.TranslationHistoryKindUnconfirmed {
			out = append(out, r)
		}
	}
	return out
}

func (f *lockFixture) qaFindings(t *testing.T, id int64) int {
	t.Helper()
	var n int
	if err := f.pool.QueryRow(context.Background(),
		`SELECT count(*) FROM qa_results WHERE translation_id = $1`, id).Scan(&n); err != nil {
		t.Fatalf("count QA findings: %v", err)
	}
	return n
}

// sameButStatus fails unless after is before with only the status (and the
// version) changed to want.
func sameButStatus(t *testing.T, before, after db.Translation, want db.TranslationStatus) {
	t.Helper()
	if after.Status != want {
		t.Errorf("status = %s, want %s", after.Status, want)
	}
	if !after.UpdatedAt.Time.After(before.UpdatedAt.Time) {
		t.Error("updated_at did not move: an open editor would not see the change")
	}
	before.Status, before.UpdatedAt = after.Status, after.UpdatedAt
	if !reflect.DeepEqual(before, after) {
		t.Errorf("unconfirm changed more than the status:\nbefore %+v\nafter  %+v", before, after)
	}
}

// A linguist confirms a machine-translated segment and takes the confirmation
// back: the row is as the confirm left it but for the status, the TM entry the
// confirm wrote and the QA finding stay, and History records who did it, in
// the current step.
func TestIntegrationUnconfirm_ChangesOnlyTheStatus(t *testing.T) {
	f := setupLock(t)
	id := f.row(t, "Hello", db.TranslationStatusNeedsReview, "Hallo")
	f.exec(t, `UPDATE translations SET origin = 'mt', qe_note = 'score 80' WHERE id = $1`, id)
	rec := testutil.DoRequestWithRole(t, f.router, "PUT", fmt.Sprintf("/api/files/%d/translations/%d", f.fileID, id),
		map[string]any{"human_text": "Hallo"}, f.lingID, f.tenantID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)
	f.exec(t, `INSERT INTO qa_results (translation_id, check_type, severity, message) VALUES ($1, 'numbers', 'warning', 'a finding')`, id)
	before := f.get(t, id)
	if before.Status != db.TranslationStatusApproved || f.tmEntries(t) != 1 {
		t.Fatalf("setup: status=%s TM entries=%d, want approved with 1", before.Status, f.tmEntries(t))
	}

	rec = f.unconfirmOne(t, id, f.lingID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusOK)

	sameButStatus(t, before, f.get(t, id), db.TranslationStatusNeedsReview)
	var body struct {
		Data db.Translation `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode: %v (%s)", err, rec.Body.String())
	}
	if body.Data.ID != id || body.Data.Status != db.TranslationStatusNeedsReview {
		t.Errorf("response row = id %d status %s, want the unconfirmed row", body.Data.ID, body.Data.Status)
	}
	if n := f.tmEntries(t); n != 1 {
		t.Errorf("TM entries = %d, want 1 (unconfirm leaves the TM alone)", n)
	}
	if n := f.qaFindings(t, id); n != 1 {
		t.Errorf("QA findings = %d, want 1", n)
	}
	events := f.unconfirmedEvents(t, id)
	if len(events) != 1 || events[0].CreatedBy == nil || *events[0].CreatedBy != f.lingID ||
		events[0].JobStepAssignmentID == nil || *events[0].JobStepAssignmentID != f.stepID || events[0].Text != nil {
		t.Fatalf("unconfirmed history = %+v, want one text-less event by the linguist in the current step", events)
	}
	if !strings.Contains(string(events[0].Details), `"unconfirm"`) {
		t.Errorf("history details = %s, want source unconfirm", events[0].Details)
	}
}

// An auto-approved segment is unconfirmed the same way; its AI verdict stays.
func TestIntegrationUnconfirm_AutoApproved(t *testing.T) {
	f := setupLock(t)
	id := f.row(t, "Hello", db.TranslationStatusAutoApproved, "Hallo")
	f.exec(t, `UPDATE translations SET predict_outcome = 'approved' WHERE id = $1`, id)
	before := f.get(t, id)

	testutil.AssertStatus(t, f.unconfirmOne(t, id, f.pmID, "project_manager"), http.StatusOK)

	sameButStatus(t, before, f.get(t, id), db.TranslationStatusNeedsReview)
	if n := len(f.unconfirmedEvents(t, id)); n != 1 {
		t.Errorf("unconfirmed events = %d, want 1", n)
	}
}

// A locked segment is read-only: unlock it first.
func TestIntegrationUnconfirm_LockedRefused(t *testing.T) {
	f := setupLock(t)
	id := f.row(t, "Hello", db.TranslationStatusApproved, "Hallo")
	f.exec(t, `UPDATE translations SET locked = true WHERE id = $1`, id)

	testutil.AssertStatus(t, f.unconfirmOne(t, id, f.pmID, "project_manager"), http.StatusConflict)

	if got := f.get(t, id); got.Status != db.TranslationStatusApproved || !got.Locked {
		t.Errorf("status=%s locked=%v, want approved and locked", got.Status, got.Locked)
	}
	if n := len(f.unconfirmedEvents(t, id)); n != 0 {
		t.Errorf("unconfirmed events = %d, want 0", n)
	}
}

// A segment that is not confirmed is already what the caller asked for:
// nothing is written.
func TestIntegrationUnconfirm_NotConfirmedWritesNothing(t *testing.T) {
	f := setupLock(t)
	id := f.row(t, "Hello", db.TranslationStatusNeedsReview, "Hallo")
	before := f.get(t, id)

	testutil.AssertStatus(t, f.unconfirmOne(t, id, f.lingID, "linguist"), http.StatusOK)

	if after := f.get(t, id); !reflect.DeepEqual(before, after) {
		t.Errorf("a draft was written:\nbefore %+v\nafter  %+v", before, after)
	}
	if n := len(f.unconfirmedEvents(t, id)); n != 0 {
		t.Errorf("unconfirmed events = %d, want 0", n)
	}
}

// A segment another user has open is left alone, in both routes.
func TestIntegrationUnconfirm_HeldByAnotherUser(t *testing.T) {
	f := setupLock(t)
	id := f.row(t, "Hello", db.TranslationStatusApproved, "Hallo")
	testutil.SeedHold(t, f.q, f.tenantID, f.jobID, id, f.lingID)

	rec := f.unconfirmOne(t, id, f.pmID, "project_manager")
	testutil.AssertStatus(t, rec, http.StatusConflict)
	if !strings.Contains(rec.Body.String(), `"segment_held"`) {
		t.Errorf("refused for another reason: %s", rec.Body.String())
	}
	res := decodeResult(t, f.unconfirmSelection(t, []int64{id}, f.pmID, "project_manager"))
	if len(res.Applied) != 0 || len(res.Skipped) != 1 || res.Skipped[0].Reason != segmentbulk.Held {
		t.Errorf("bulk result = %+v, want the row skipped as held", res)
	}
	if got := f.get(t, id); got.Status != db.TranslationStatusApproved {
		t.Errorf("status = %s, want approved", got.Status)
	}

	// The holder may unconfirm their own open segment.
	testutil.AssertStatus(t, f.unconfirmOne(t, id, f.lingID, "linguist"), http.StatusOK)
	if got := f.get(t, id); got.Status != db.TranslationStatusNeedsReview {
		t.Errorf("holder's unconfirm: status = %s, want needs_review", got.Status)
	}
}

// Another organization's segment does not exist for the caller, in the single
// route and in a selection.
func TestIntegrationUnconfirm_OtherTenant(t *testing.T) {
	f := setupLock(t)
	own := f.row(t, "Hello", db.TranslationStatusApproved, "Hallo")

	other := testutil.SeedTenant(t, f.q, "UnconfirmOtherCo")
	project := testutil.SeedProject(t, f.q, other.ID, "Theirs", "en", []string{"de"})
	file := testutil.SeedFile(t, f.q, project.ID, "theirs.txt", db.FileFormatTxt)
	testutil.SeedJob(t, f.q, file.ID, "de")
	seg := testutil.SeedSegment(t, f.q, file.ID, "Theirs", 1)
	theirs := testutil.SeedTranslation(t, f.q, seg.ID, "de", db.TranslationStatusApproved)
	f.exec(t, `UPDATE translations SET active_text = 'Ihres' WHERE id = $1`, theirs.ID)

	testutil.AssertStatus(t, f.unconfirmOne(t, theirs.ID, f.pmID, "project_manager"), http.StatusNotFound)
	testutil.AssertStatus(t,
		f.post(t, fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", file.ID, theirs.ID), f.pmID, "project_manager", nil),
		http.StatusNotFound)

	res := decodeResult(t, f.unconfirmSelection(t, []int64{own, theirs.ID}, f.pmID, "project_manager"))
	if !reflect.DeepEqual(res.Applied, []int64{own}) || len(res.Skipped) != 1 || res.Skipped[0].Reason != segmentbulk.NotFound {
		t.Errorf("bulk result = %+v, want own applied and theirs not_found", res)
	}
	if got := f.get(t, theirs.ID); got.Status != db.TranslationStatusApproved {
		t.Errorf("other tenant's row: status = %s, want approved", got.Status)
	}
}

// A selection: confirmed rows are written, each with its history event; a
// draft is already unconfirmed, and a locked row is skipped and says so.
func TestIntegrationUnconfirmSelection(t *testing.T) {
	f := setupLock(t)
	approved := f.row(t, "One", db.TranslationStatusApproved, "Eins")
	auto := f.row(t, "Two", db.TranslationStatusAutoApproved, "Zwei")
	draft := f.row(t, "Three", db.TranslationStatusNeedsReview, "Drei")
	locked := f.row(t, "Four", db.TranslationStatusApproved, "Vier")
	f.exec(t, `UPDATE translations SET locked = true WHERE id = $1`, locked)
	empty := f.row(t, "Five", db.TranslationStatusNeedsReview, "")

	res := decodeResult(t, f.unconfirmSelection(t, []int64{approved, auto, draft, locked, empty}, f.lingID, "linguist"))

	if !reflect.DeepEqual(res.Applied, []int64{approved, auto}) {
		t.Errorf("applied = %v, want [%d %d]", res.Applied, approved, auto)
	}
	got := map[int64]segmentbulk.SkipReason{}
	for _, s := range res.Skipped {
		got[s.ID] = s.Reason
	}
	want := map[int64]segmentbulk.SkipReason{draft: segmentbulk.Unchanged, locked: segmentbulk.Locked, empty: segmentbulk.Unchanged}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("skipped = %v, want %v", got, want)
	}
	for name, id := range map[string]int64{"approved": approved, "auto-approved": auto} {
		if st := f.get(t, id).Status; st != db.TranslationStatusNeedsReview {
			t.Errorf("%s row: status = %s, want needs_review", name, st)
		}
		events := f.unconfirmedEvents(t, id)
		if len(events) != 1 || events[0].CreatedBy == nil || *events[0].CreatedBy != f.lingID ||
			events[0].JobStepAssignmentID == nil || *events[0].JobStepAssignmentID != f.stepID {
			t.Errorf("%s row: unconfirmed history = %+v, want one event by the linguist in the current step", name, events)
		}
	}
	if st := f.get(t, locked).Status; st != db.TranslationStatusApproved {
		t.Errorf("locked row: status = %s, want approved", st)
	}
	for name, id := range map[string]int64{"draft": draft, "locked": locked, "empty": empty} {
		if n := len(f.unconfirmedEvents(t, id)); n != 0 {
			t.Errorf("%s row: unconfirmed events = %d, want 0", name, n)
		}
	}
}

// The task guard holds for unconfirm as for a confirm: on a completed task a
// linguist is refused and nothing is written, a manager's unconfirm reopens
// the task, and a request with nothing to write reopens nothing.
func TestIntegrationUnconfirm_CompletedTask(t *testing.T) {
	f := newConfirmFixture(t)
	testutil.SeedWorkflow(t, f.q, f.settingsProfile, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &f.userID, Status: "completed"})

	rec := f.bulk(t, "unconfirm", []int64{f.approved}, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if !strings.Contains(rec.Body.String(), `"task_completed"`) {
		t.Fatalf("refused for another reason: %s", rec.Body.String())
	}
	single := fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", f.job.FileID, f.approved)
	rec = testutil.DoRequestWithRole(t, f.router, "POST", single, nil, f.userID, f.tenantID, "linguist")
	testutil.AssertStatus(t, rec, http.StatusForbidden)
	if st, _ := f.status(t, f.approved); st != db.TranslationStatusApproved {
		t.Fatalf("row written despite refusal: %s", st)
	}

	res := decodeResult(t, f.bulk(t, "unconfirm", []int64{f.draft, f.locked}, "owner"))
	if res.TaskReopened || len(res.Applied) != 0 {
		t.Errorf("nothing to write: %+v, want nothing applied and no reopen", res)
	}
	if _, err := f.q.GetActiveStepForJob(context.Background(), f.job.ID); err == nil {
		t.Fatal("task reopened although nothing was unconfirmed")
	}

	res = decodeResult(t, f.bulk(t, "unconfirm", []int64{f.approved}, "owner"))
	if !res.TaskReopened || !reflect.DeepEqual(res.Applied, []int64{f.approved}) {
		t.Errorf("manager unconfirm: %+v, want applied [%d] with task_reopened", res, f.approved)
	}
	if st, _ := f.status(t, f.approved); st != db.TranslationStatusNeedsReview {
		t.Errorf("status = %s, want needs_review", st)
	}
}

// A manager's single unconfirm on a completed task reopens it and says so.
func TestIntegrationUnconfirm_SingleReopensCompletedTask(t *testing.T) {
	f := newConfirmFixture(t)
	testutil.SeedWorkflow(t, f.q, f.settingsProfile, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &f.userID, Status: "completed"})
	if err := f.q.UpdateMembershipRole(context.Background(), db.UpdateMembershipRoleParams{
		UserID: f.userID, TenantID: f.tenantID, Role: "owner",
	}); err != nil {
		t.Fatalf("set role: %v", err)
	}

	rec := testutil.DoRequestWithRole(t, f.router, "POST",
		fmt.Sprintf("/api/files/%d/translations/%d/unconfirm", f.job.FileID, f.autoApproved), nil, f.userID, f.tenantID, "owner")
	testutil.AssertStatus(t, rec, http.StatusOK)

	if !strings.Contains(rec.Body.String(), `"task_reopened":true`) {
		t.Errorf("response does not report the reopen: %s", rec.Body.String())
	}
	if st, _ := f.status(t, f.autoApproved); st != db.TranslationStatusNeedsReview {
		t.Errorf("status = %s, want needs_review", st)
	}
	if _, err := f.q.GetActiveStepForJob(context.Background(), f.job.ID); err != nil {
		t.Errorf("the task is not in progress again: %v", err)
	}
}

// losingQuerier stands in for a colleague whose edit takes the approval off a
// segment right after an unconfirm read it, so the unconfirm's write finds
// nothing to do.
type losingQuerier struct {
	db.Querier
	pool   *pgxpool.Pool
	target int64
	t      *testing.T
}

func (q *losingQuerier) takeApproval(ctx context.Context) {
	if _, err := q.pool.Exec(ctx, "UPDATE translations SET status = 'needs_review' WHERE id = $1", q.target); err != nil {
		q.t.Fatal(err)
	}
}

func (q *losingQuerier) ListJobTranslationsByIDs(ctx context.Context, arg db.ListJobTranslationsByIDsParams) ([]db.ListJobTranslationsByIDsRow, error) {
	rows, err := q.Querier.ListJobTranslationsByIDs(ctx, arg)
	q.takeApproval(ctx)
	return rows, err
}

func (q *losingQuerier) GetTranslationInFileTenant(ctx context.Context, arg db.GetTranslationInFileTenantParams) (db.Translation, error) {
	row, err := q.Querier.GetTranslationInFileTenant(ctx, arg)
	q.takeApproval(ctx)
	return row, err
}

// A manager's unconfirm that writes nothing, because the segment lost its
// approval between the read and the write, leaves a completed task completed.
func TestIntegrationUnconfirm_ConflictLeavesTheTaskCompleted(t *testing.T) {
	f := newConfirmFixture(t)
	testutil.SeedWorkflow(t, f.q, f.settingsProfile, f.job.ID,
		testutil.WorkflowStepSpec{Name: "Translate", Assignee: &f.userID, Status: "completed"})
	ctx := auth.WithClaims(context.Background(), &auth.Claims{TenantID: f.tenantID, UserID: f.userID, Role: auth.RoleOwner})
	q := &losingQuerier{Querier: f.q, pool: f.pool, target: f.approved, t: t}
	svc := translation.NewService(q, f.pool, nil, qa.NewService(f.q))

	res, err := svc.UnconfirmSelection(ctx, f.job, f.tenantID, f.userID, []int64{f.approved})
	if err != nil {
		t.Fatal(err)
	}
	want := []segmentbulk.Skip{{ID: f.approved, Reason: segmentbulk.Conflict}}
	if res.TaskReopened || len(res.Applied) != 0 || !reflect.DeepEqual(res.Skipped, want) {
		t.Errorf("selection: %+v, want %d skipped as a conflict and no reopen", res, f.approved)
	}
	if _, err := f.q.GetActiveStepForJob(ctx, f.job.ID); err == nil {
		t.Error("the selection reopened the task although it wrote nothing")
	}

	f.exec(t, "UPDATE translations SET status = 'approved' WHERE id = $1", f.approved)
	if _, err := svc.UnconfirmOne(ctx, f.tenantID, f.userID, f.job.FileID, f.approved); !errors.Is(err, translation.ErrConflict) {
		t.Fatalf("single: err = %v, want ErrConflict", err)
	}
	if _, err := f.q.GetActiveStepForJob(ctx, f.job.ID); err == nil {
		t.Error("the single unconfirm reopened the task although it wrote nothing")
	}
}
