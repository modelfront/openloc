package workflow_test

import (
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/stepround"
	"openloc/internal/testutil"
)

// A step's scope: which segment types its AI run takes, and which it approves
// or locks when it starts.

// asTM makes segment i a TM match of percent (101 is ICE).
func (f roundsFixture) asTM(t *testing.T, i int, percent int16) {
	t.Helper()
	if err := f.q.UpdateTranslationActiveSource(f.ctx, db.UpdateTranslationActiveSourceParams{
		ID: f.tr(t, i).ID, Origin: db.NullTranslationOrigin{TranslationOrigin: db.TranslationOriginTm, Valid: true}, TmMatchPercent: &percent,
	}); err != nil {
		t.Fatalf("make segment %d a TM match: %v", i, err)
	}
}

func TestIntegrationStepScope_StartApprovesAndLocks(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"approve_types":["exact_tm"],"lock_types":["ice"]}`},
	)
	// 0 ICE, 1 100% TM, 2 85% fuzzy TM, 3 MT a person confirms in Translation.
	f.asTM(t, 0, 101)
	f.asTM(t, 1, 100)
	f.asTM(t, 2, 85)
	f.confirm(t, 3, "cuatro")
	f.advance(t)

	ice, exact, fuzzy, human := f.tr(t, 0), f.tr(t, 1), f.tr(t, 2), f.tr(t, 3)
	if !ice.Locked || ice.Status != db.TranslationStatusApproved {
		t.Errorf("ICE: locked=%v status=%s, want locked and approved", ice.Locked, ice.Status)
	}
	if exact.Locked || exact.Status != db.TranslationStatusApproved {
		t.Errorf("100%% TM: locked=%v status=%s, want approved, not locked", exact.Locked, exact.Status)
	}
	// A step's approval is not a person's: it is not written to the TM.
	if exact.ConfirmedVia != "step" || ice.ConfirmedVia != "step" {
		t.Errorf("confirmed_via: 100%% TM %q, ICE %q, want step", exact.ConfirmedVia, ice.ConfirmedVia)
	}
	if fuzzy.Locked || fuzzy.Status != db.TranslationStatusNeedsReview {
		t.Errorf("fuzzy TM: locked=%v status=%s, want needs_review", fuzzy.Locked, fuzzy.Status)
	}
	if human.Locked || human.Status != db.TranslationStatusNeedsReview {
		t.Errorf("Translation's confirm: locked=%v status=%s, want back to needs_review", human.Locked, human.Status)
	}
}

// A 100% match a bilingual file brought is a file import, not a 100% TM
// match: a step that approves 100% TM leaves it for review.
func TestIntegrationStepScope_FileMatchIsFileImport(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"approve_types":["exact_tm","ice"]}`},
	)
	f.asTM(t, 0, 100)
	f.asTM(t, 1, 100)
	if _, err := f.pool.Exec(f.ctx, `UPDATE translations SET match_from_file = true WHERE id = $1`, f.tr(t, 0).ID); err != nil {
		t.Fatal(err)
	}
	f.advance(t)

	if got := f.tr(t, 0).Status; got != db.TranslationStatusNeedsReview {
		t.Errorf("the file's 100%% match: status %s, want needs_review", got)
	}
	if got := f.tr(t, 1).Status; got != db.TranslationStatusApproved {
		t.Errorf("the TM's 100%% match: status %s, want approved", got)
	}
}

// A lock keeps an AI approval an AI approval.
func TestIntegrationStepScope_LockKeepsAIApproval(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"lock_types":["mt"]}`},
	)
	if _, err := f.pool.Exec(f.ctx, `UPDATE translations SET status = 'auto_approved', predict_outcome = 'approved' WHERE id = $1`, f.tr(t, 0).ID); err != nil {
		t.Fatal(err)
	}
	f.advance(t)

	ai, mt := f.tr(t, 0), f.tr(t, 1)
	if !ai.Locked || ai.Status != db.TranslationStatusAutoApproved {
		t.Errorf("AI-approved MT: locked=%v status=%s, want locked and auto_approved", ai.Locked, ai.Status)
	}
	if !mt.Locked || mt.Status != db.TranslationStatusApproved || mt.ConfirmedVia != "step" {
		t.Errorf("MT: locked=%v status=%s via %q, want locked, approved via step", mt.Locked, mt.Status, mt.ConfirmedVia)
	}
}

// A lock keeps an auto-approval a machine's when a person unconfirmed it and
// no AI verdict stands behind it, as a bilingual import leaves it.
func TestIntegrationStepScope_LockKeepsUnconfirmedAutoApproval(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"lock_types":["mt"]}`},
	)
	id := f.tr(t, 0).ID
	if _, err := f.pool.Exec(f.ctx, `UPDATE translations SET status = 'auto_approved' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if err := f.q.UnconfirmJobTranslations(f.ctx, db.UnconfirmJobTranslationsParams{
		FileID: f.fileID, TargetLanguage: "es", Ids: []int64{id},
	}); err != nil {
		t.Fatalf("unconfirm: %v", err)
	}
	if err := f.q.InsertUnconfirmedHistoryBatch(f.ctx, db.InsertUnconfirmedHistoryBatchParams{
		TranslationIds: []int64{id}, PriorStatuses: []string{string(db.TranslationStatusAutoApproved)}, CreatedBy: f.ownerID,
	}); err != nil {
		t.Fatal(err)
	}
	f.advance(t)

	if got := f.tr(t, 0); !got.Locked || got.Status != db.TranslationStatusAutoApproved {
		t.Errorf("unconfirmed auto-approval: locked=%v status=%s, want locked and auto_approved", got.Locked, got.Status)
	}
}

// A step the job moves forward into again, after a send-back past it,
// applies its scope once more.
func TestIntegrationStepScope_ResumeAppliesScope(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"approve_types":["mt"]}`},
	)
	f.advance(t)
	f.reject(t)
	for i := range f.segs {
		if got := f.tr(t, i).Status; got != db.TranslationStatusNeedsReview {
			t.Fatalf("segment %d back in Translation: status %s, want needs_review", i, got)
		}
	}
	f.advance(t)
	for i := range f.segs {
		if tr := f.tr(t, i); tr.Status != db.TranslationStatusApproved || tr.ConfirmedVia != "step" {
			t.Errorf("segment %d back in Review: status %s via %q, want approved via step", i, tr.Status, tr.ConfirmedVia)
		}
	}
}

// The first step opens in Keep mode, which resets nothing; its scope still
// applies to every type, not only to what pre-translation fills.
func TestIntegrationStepScope_FirstStepAppliesScope(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation", Scope: `{"lock_types":["mt"]}`},
		testutil.WorkflowStepSpec{Name: "Review"},
	)
	for i := range f.segs {
		tr := f.tr(t, i)
		if !tr.Locked || tr.Status != db.TranslationStatusApproved {
			t.Errorf("MT segment %d: locked=%v status=%s, want locked and approved", i, tr.Locked, tr.Status)
		}
	}
}

// The AI run takes the segments waiting for review whose type its scope
// keeps; an approved segment stays out.
func TestIntegrationStepScope_AIRunTakesItsScope(t *testing.T) {
	f := setupRoundsSteps(t, testutil.WorkflowStepSpec{Name: "Check", StepType: "hybrid"})
	// 0 ICE waiting for review, 1 100% TM approved, 2 a person's draft, 3 an
	// 85% fuzzy TM match.
	f.asTM(t, 0, 101)
	f.asTM(t, 1, 100)
	f.asTM(t, 3, 85)
	if _, err := f.pool.Exec(f.ctx, `UPDATE translations SET status = 'approved' WHERE id = $1`, f.tr(t, 1).ID); err != nil {
		t.Fatal(err)
	}
	f.draft(t, 2, "tres")

	taken := func(scope string) []bool {
		t.Helper()
		var sc []byte
		if scope != "" {
			sc = []byte(scope)
		}
		rows, err := f.q.ListPreTranslatedByFile(f.ctx, db.ListPreTranslatedByFileParams{FileID: f.fileID, TargetLanguage: "es", Scope: sc})
		if err != nil {
			t.Fatal(err)
		}
		got := map[int64]bool{}
		for _, r := range rows {
			got[r.ID] = true
		}
		out := make([]bool, len(f.segs))
		for i := range f.segs {
			out[i] = got[f.tr(t, i).ID]
		}
		return out
	}
	cases := []struct {
		name  string
		scope string
		want  []bool
	}{
		{name: "the default skips people's text", scope: "", want: []bool{true, false, false, true}},
		{name: "ICE left out", scope: `{"exclude_types":["ice","human"]}`, want: []bool{false, false, false, true}},
		{name: "people's text in scope", scope: `{}`, want: []bool{true, false, true, true}},
		{name: "fuzzy only: ICE and people's text stay out", scope: `{"exclude_types":["untranslated","mt","exact_tm","ice","file_import","human"]}`, want: []bool{false, false, false, true}},
		{name: "fuzzy left out", scope: `{"exclude_types":["fuzzy_tm","human"]}`, want: []bool{true, false, false, false}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := taken(tc.scope)
			for i := range tc.want {
				if got[i] != tc.want[i] {
					t.Errorf("segment %d taken = %v, want %v", i, got[i], tc.want[i])
				}
			}
		})
	}
}

// The AI's write follows the same scope: people's text takes a verdict only
// when the step's scope keeps it.
func TestIntegrationStepScope_AIWriteGuardFollowsScope(t *testing.T) {
	f := setupRoundsSteps(t, testutil.WorkflowStepSpec{Name: "Check", StepType: "hybrid"})
	f.draft(t, 0, "uno")
	write := func(takesHuman bool) error {
		_, err := f.q.UpdateTranslationPredict(f.ctx, db.UpdateTranslationPredictParams{
			ID: f.tr(t, 0).ID, Status: db.TranslationStatusAutoApproved, ScopeTakesHuman: takesHuman,
			PredictOutcome: db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApproved, Valid: true},
		})
		return err
	}
	if err := write(false); !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("a scope without human text wrote a person's draft: err = %v", err)
	}
	if err := write(true); err != nil {
		t.Fatalf("a scope with human text: %v", err)
	}
	if got := f.tr(t, 0).Status; got != db.TranslationStatusAutoApproved {
		t.Errorf("status = %s, want auto_approved", got)
	}
}

// On a job's first step (Keep mode, which resets nothing) a lock keeps an
// approval's confirmed_via: a file's or the assistant's confirmation does not
// become a person's.
func TestIntegrationStepScope_LockKeepsConfirmedVia(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation", Scope: `{"lock_types":["mt"]}`},
		testutil.WorkflowStepSpec{Name: "Review"},
	)
	for i, via := range map[int]string{0: "file_import", 1: "assistant"} {
		if _, err := f.pool.Exec(f.ctx, `UPDATE translations SET locked = false, status = 'approved', confirmed_via = $2 WHERE id = $1`, f.tr(t, i).ID, via); err != nil {
			t.Fatal(err)
		}
	}
	if err := stepround.Open(f.ctx, f.q, f.jobID, f.steps[0], stepround.Keep); err != nil {
		t.Fatalf("open: %v", err)
	}
	for i, via := range map[int]string{0: "file_import", 1: "assistant"} {
		if tr := f.tr(t, i); !tr.Locked || tr.Status != db.TranslationStatusApproved || tr.ConfirmedVia != via {
			t.Errorf("segment %d: locked=%v status=%s via %q, want locked, approved via %s", i, tr.Locked, tr.Status, tr.ConfirmedVia, via)
		}
	}
}

// A step that approves people's text does not confirm it for them: job
// completion leaves it out of the TM until someone confirms it in the step.
func TestIntegrationStepScope_ApprovedHumanStaysOutOfTM(t *testing.T) {
	f := setupRoundsSteps(t,
		testutil.WorkflowStepSpec{Name: "Translation"},
		testutil.WorkflowStepSpec{Name: "Review", Scope: `{"approve_types":["human"]}`},
	)
	f.confirm(t, 0, "uno")
	f.advance(t)
	if tr := f.tr(t, 0); tr.Status != db.TranslationStatusApproved || tr.ConfirmedVia != "step" {
		t.Errorf("translator's text: status %s via %q, want approved via step", tr.Status, tr.ConfirmedVia)
	}
	rows, err := f.q.ListApprovedForTM(f.ctx, db.ListApprovedForTMParams{FileID: f.fileID, TargetLanguage: "es"})
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Errorf("rows for TM write-back = %d, want 0", len(rows))
	}
}
