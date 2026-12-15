package pipeline_test

import (
	"context"
	"errors"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/jackc/pgx/v5"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
)

// confirmedEnv is a job whose AI step runs a QE+APE prompt against a stub
// that answers each segment (by its one-based position) with the verdict in
// verdicts, and records what it was sent.
type confirmedEnv struct {
	*aiUsageEnv
	jobID    int64
	stepID   int64
	routerID int64

	mu       sync.Mutex
	sent     []string
	verdicts map[string]string
}

func newConfirmedEnv(t *testing.T, scope string) *confirmedEnv {
	t.Helper()
	return newConfirmedEnvPrompt(t, scope, db.CreateAIPromptParams{OutStatus: true, OutText: true, OutNote: true, OutComments: true})
}

// newConfirmedEnvPrompt is newConfirmedEnv with the prompt's output flags
// from out (OutText alone: an APE-only prompt).
func newConfirmedEnvPrompt(t *testing.T, scope string, out db.CreateAIPromptParams) *confirmedEnv {
	t.Helper()
	e := &confirmedEnv{verdicts: map[string]string{}}
	e.aiUsageEnv = newAIUsageEnv(t, usageStub(t, func(id string) string {
		e.mu.Lock()
		defer e.mu.Unlock()
		pos := strings.Trim(id, `"`)
		e.sent = append(e.sent, pos)
		if v, ok := e.verdicts[pos]; ok {
			return v
		}
		return `"approved":false,"postedit":null,"score":50,"comment":null`
	}))
	ctx := context.Background()
	prompt, err := e.q.CreateAIPrompt(ctx, db.CreateAIPromptParams{
		TenantID: e.tenant.ID, Name: "APE prompt", PromptText: "Fix it.",
		OutStatus: out.OutStatus, OutText: out.OutText, OutNote: out.OutNote, OutComments: out.OutComments,
	})
	if err != nil {
		t.Fatalf("CreateAIPrompt: %v", err)
	}
	engine, err := e.q.CreateAIEngine(ctx, db.CreateAIEngineParams{TenantID: e.tenant.ID, Name: "Reviewer", Purpose: "qe_ape"})
	if err != nil {
		t.Fatalf("CreateAIEngine: %v", err)
	}
	if _, err := e.q.CreateAIEngineRow(ctx, db.CreateAIEngineRowParams{
		EngineID: engine.ID, SourceLang: "en", TargetLangs: []string{"fr"},
		SystemPromptID: &prompt.ID, TokenID: &e.tokenID, Model: "gpt-4o-mini", Settings: []byte("{}"),
	}); err != nil {
		t.Fatalf("CreateAIEngineRow: %v", err)
	}
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	e.jobID = job.ID
	e.routerID = testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	e.stepID = testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, e.routerID)
	e.setScope(t, e.stepID, scope)
	// The env's own segment (position 0) has no text: every run leaves it out.
	return e
}

func (e *confirmedEnv) setScope(t *testing.T, assignmentID int64, scope string) {
	t.Helper()
	if _, err := e.pool.Exec(context.Background(), `UPDATE workflow_steps SET scope = $2::jsonb
		WHERE id = (SELECT workflow_step_id FROM job_step_assignments WHERE id = $1)`, assignmentID, scope); err != nil {
		t.Fatal(err)
	}
}

// seg adds a segment at position pos with an fr row in the given state, set
// by the SQL assignments in set (on translations), and returns the row's id.
func (e *confirmedEnv) seg(t *testing.T, pos int32, status db.TranslationStatus, set string) int64 {
	t.Helper()
	tr := testutil.SeedTranslation(t, e.q, testutil.SeedSegment(t, e.q, e.file.ID, "Source text", pos).ID, "fr", status)
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET `+set+` WHERE id = $1`, tr.ID); err != nil {
		t.Fatalf("set segment %d: %v", pos, err)
	}
	return tr.ID
}

func (e *confirmedEnv) run(t *testing.T) (pipeline.AIStepResult, string) {
	t.Helper()
	e.mu.Lock()
	e.sent = nil
	e.mu.Unlock()
	res, err := e.svc.RunAIStep(context.Background(), e.tenant.ID, e.jobID, nil)
	if err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	sort.Strings(e.sent)
	return res, strings.Join(e.sent, ",")
}

type rowState struct {
	text, status, outcome, note string
	sentBy                      *int64
}

func (e *confirmedEnv) row(t *testing.T, id int64) rowState {
	t.Helper()
	var r rowState
	if err := e.pool.QueryRow(context.Background(), `
		SELECT coalesce(active_text, ''), status::text, coalesce(predict_outcome::text, ''), coalesce(qe_note, ''), ai_sent_step_id
		FROM translations WHERE id = $1`, id).Scan(&r.text, &r.status, &r.outcome, &r.note, &r.sentBy); err != nil {
		t.Fatalf("read row %d: %v", id, err)
	}
	return r
}

func (e *confirmedEnv) comments(t *testing.T, id int64) string {
	t.Helper()
	var all string
	if err := e.pool.QueryRow(context.Background(), `
		SELECT coalesce(string_agg(content, ' | ' ORDER BY id), '') FROM segment_comments
		WHERE translation_id = $1 AND deleted_at IS NULL`, id).Scan(&all); err != nil {
		t.Fatalf("read comments %d: %v", id, err)
	}
	return all
}

func (e *confirmedEnv) historyKinds(t *testing.T, id int64) string {
	t.Helper()
	var kinds string
	if err := e.pool.QueryRow(context.Background(), `
		SELECT coalesce(string_agg(kind::text, ',' ORDER BY id), '') FROM translation_history
		WHERE translation_id = $1`, id).Scan(&kinds); err != nil {
		t.Fatalf("read history %d: %v", id, err)
	}
	return kinds
}

// Score and comment only: the confirmed segments of a type in scope get a
// score and a comment with the text the AI suggests, and keep their text and
// status. An earlier step's verdict does not keep a confirmed segment out; a
// lock and the type scope still do. The step's task sends each one once.
func TestIntegrationRunAIStep_ScoresConfirmedSegmentsWithoutChangingThem(t *testing.T) {
	e := newConfirmedEnv(t, `{"exclude_types": ["human"], "confirmed": "score"}`)
	// 1: a 100% match the step approved.
	exact := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'Ancien terme', origin = 'tm', tm_match_percent = 100, confirmed_via = 'step'`)
	// 2: MT an earlier AI step auto-approved.
	earlier := e.seg(t, 2, db.TranslationStatusAutoApproved, `active_text = 'Machine', origin = 'mt', predict_outcome = 'approved'`)
	// 3: an approved, locked ICE match.
	locked := e.seg(t, 3, db.TranslationStatusApproved, `active_text = 'Verrou', origin = 'tm', tm_match_percent = 101, locked = true`)
	// 4: a person's confirmed text, out of the scope.
	human := e.seg(t, 4, db.TranslationStatusApproved, `active_text = 'À la main', origin = NULL`)
	// 5: MT waiting for review: reviewed as always.
	waiting := e.seg(t, 5, db.TranslationStatusNeedsReview, `active_text = 'Attente', origin = 'mt'`)
	e.verdicts["2"] = `"approved":false,"postedit":"Nouveau terme","postedit_approved":true,"score":30,"comment":"Old glossary term."`
	e.verdicts["3"] = `"approved":true,"postedit":null,"score":95,"comment":null`
	e.verdicts["6"] = `"approved":true,"postedit":null,"score":90,"comment":null`

	res, sent := e.run(t)

	if sent != "2,3,6" {
		t.Fatalf("segments sent: %s, want 2,3,6 (the two confirmed in scope and the waiting one)", sent)
	}
	if res.Scored != 2 {
		t.Errorf("Scored = %d, want 2", res.Scored)
	}
	got := e.row(t, exact)
	if got.text != "Ancien terme" || got.status != "approved" || got.outcome != "" || got.note != "30" {
		t.Errorf("scored 100%% match = %+v, want its text and approval kept, no verdict, score 30", got)
	}
	if c := e.comments(t, exact); !strings.Contains(c, "Old glossary term.") || !strings.Contains(c, "Suggested: Nouveau terme") {
		t.Errorf("comment = %q, want the AI's remark and its suggested text", c)
	}
	if got := e.row(t, earlier); got.status != "auto_approved" || got.text != "Machine" || got.outcome != "approved" || got.note != "95" {
		t.Errorf("earlier step's approval = %+v, want it kept with the new score", got)
	}
	if c := e.comments(t, earlier); c != "" {
		t.Errorf("a verdict with nothing to say added a comment: %q", c)
	}
	for name, id := range map[string]int64{"locked": locked, "person's": human} {
		if got := e.row(t, id); got.note != "" || got.sentBy != nil {
			t.Errorf("%s segment was written: %+v", name, got)
		}
	}
	if got := e.row(t, waiting); got.status != "auto_approved" || got.outcome != "approved" {
		t.Errorf("waiting segment = %+v, want the verdict applied as before", got)
	}
	if k := e.historyKinds(t, exact); strings.Contains(k, "ape") || strings.Contains(k, "unconfirmed") {
		t.Errorf("a scored segment got history %q", k)
	}
	wantSkips := map[pipeline.AIStepSkip]bool{
		{Reason: pipeline.AISkipLocked, Type: "ice", Count: 1}:         true,
		{Reason: pipeline.AISkipOutOfScope, Type: "human", Count: 1}:   true,
		{Reason: pipeline.AISkipEmpty, Type: "untranslated", Count: 1}: true,
	}
	for _, s := range res.Skipped {
		if !wantSkips[s] {
			t.Errorf("unexpected skip %+v", s)
		}
		delete(wantSkips, s)
	}
	if len(wantSkips) > 0 {
		t.Errorf("missing skips %+v", wantSkips)
	}

	// A re-run of the same task sends none of them again.
	res, sent = e.run(t)
	if sent != "" {
		t.Errorf("re-run sent %s, want nothing", sent)
	}
	scored := 0
	for _, s := range res.Skipped {
		if s.Reason == pipeline.AISkipAlreadyScored {
			scored += s.Count
		}
	}
	if scored != 3 {
		t.Errorf("re-run counts %d as already scored, want 3: %+v", scored, res.Skipped)
	}
}

// Allow rewrite: a confirmed segment is reviewed like one waiting for review.
// A postedit replaces its text; an approval without one keeps the approval it
// has; a rejection without one sends it back to review and says so in its
// history.
func TestIntegrationRunAIStep_RewritesConfirmedSegments(t *testing.T) {
	e := newConfirmedEnv(t, `{"confirmed": "rewrite"}`)
	fixed := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'Ancien terme', origin = 'tm', tm_match_percent = 100`)
	kept := e.seg(t, 2, db.TranslationStatusApproved, `active_text = 'Correct', origin = 'tm', tm_match_percent = 100`)
	rejected := e.seg(t, 3, db.TranslationStatusAutoApproved, `active_text = 'Douteux', origin = 'mt', predict_outcome = 'approved'`)
	e.verdicts["2"] = `"approved":false,"postedit":"Nouveau terme","postedit_approved":true,"score":40,"comment":null`
	e.verdicts["3"] = `"approved":true,"postedit":null,"score":95,"comment":null`
	e.verdicts["4"] = `"approved":false,"postedit":null,"score":20,"comment":"Wrong term."`

	res, sent := e.run(t)

	if sent != "2,3,4" {
		t.Fatalf("segments sent: %s, want 2,3,4", sent)
	}
	if got := e.row(t, fixed); got.text != "Nouveau terme" || got.status != "auto_approved" || got.outcome != "ape_approved" {
		t.Errorf("rewritten segment = %+v, want the postedit, auto-approved", got)
	}
	if k := e.historyKinds(t, fixed); !strings.Contains(k, "ape") {
		t.Errorf("rewritten segment history = %q, want an ape row", k)
	}
	if got := e.row(t, kept); got.status != "approved" || got.text != "Correct" || got.outcome != "approved" {
		t.Errorf("approved again = %+v, want the person's approval kept", got)
	}
	if k := e.historyKinds(t, kept); k != "" {
		t.Errorf("a segment the AI left as it was got history %q", k)
	}
	if got := e.row(t, rejected); got.status != "needs_review" || got.text != "Douteux" || got.outcome != "rejected" {
		t.Errorf("rejected = %+v, want it back in review", got)
	}
	if k := e.historyKinds(t, rejected); k != "unconfirmed" {
		t.Errorf("rejected segment history = %q, want unconfirmed", k)
	}
	if res.NeedsReview != 1 || res.AutoApproved != 2 {
		t.Errorf("counts = %d approved, %d need review; want 2, 1", res.AutoApproved, res.NeedsReview)
	}

	// The same task sends nothing again; the next AI step's task does.
	if _, sent = e.run(t); sent != "" {
		t.Errorf("re-run sent %s, want nothing", sent)
	}
	ctx := context.Background()
	next, err := e.q.CreateSettingsWorkflowStep(ctx, db.CreateSettingsWorkflowStepParams{
		SettingsProfileID: e.project.SettingsProfileID, Name: "Tag check", StepOrder: 1,
		RoleRequired: "linguist", AiRouterID: &e.routerID, StepType: "ai",
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := e.pool.Exec(ctx, `UPDATE job_step_assignments SET status = 'completed' WHERE id = $1`, e.stepID); err != nil {
		t.Fatal(err)
	}
	a, err := e.q.CreateJobStepAssignment(ctx, db.CreateJobStepAssignmentParams{JobID: e.jobID, WorkflowStepID: next.ID, Status: "in_progress"})
	if err != nil {
		t.Fatal(err)
	}
	if err := e.q.SetJobCurrentStep(ctx, db.SetJobCurrentStepParams{ID: e.jobID, CurrentStepID: &a.ID}); err != nil {
		t.Fatal(err)
	}
	e.setScope(t, a.ID, `{"confirmed": "score"}`)
	// 2 and 3 are still confirmed; 4 waits for review with this step's
	// verdict, which a step that scores confirmed segments sends again.
	if _, sent = e.run(t); sent != "2,3,4" {
		t.Errorf("next step sent %s, want 2,3,4", sent)
	}
	if got := e.row(t, rejected); got.sentBy == nil || *got.sentBy != a.ID || got.outcome != "rejected" {
		t.Errorf("segment 4 after the next step = %+v, want it sent and judged again by task %d", got, a.ID)
	}
}

// The write guards refuse what the list would no longer send: a score on a
// row that is waiting for review or locked, or that the task already sent,
// and a rewrite of a confirmed row the scope does not let the AI rewrite.
func TestIntegrationConfirmedWriteGuards(t *testing.T) {
	e := newConfirmedEnv(t, `{"confirmed": "score"}`)
	ctx := context.Background()
	waiting := e.seg(t, 1, db.TranslationStatusNeedsReview, `active_text = 'A', origin = 'mt'`)
	locked := e.seg(t, 2, db.TranslationStatusApproved, `active_text = 'B', origin = 'mt', locked = true`)
	confirmed := e.seg(t, 3, db.TranslationStatusApproved, `active_text = 'C', origin = 'mt'`)
	unsent := e.seg(t, 4, db.TranslationStatusApproved, `active_text = 'E', origin = 'mt'`)
	note := "10"
	tagged := e.seg(t, 5, db.TranslationStatusApproved, `active_text = 'F', active_rich_text = '<b>F</b>', origin = 'mt'`)
	score := func(id int64, status db.TranslationStatus, listed, listedRich string) error {
		var rich *string
		if listedRich != "" {
			rich = &listedRich
		}
		_, err := e.q.UpdateTranslationAIScore(ctx, db.UpdateTranslationAIScoreParams{
			ID: id, QeNote: &note, AssignmentID: &e.stepID, ListedStatus: status, ListedText: &listed, ListedRichText: rich,
		})
		return err
	}
	approved, waitingStatus := db.TranslationStatusApproved, db.TranslationStatusNeedsReview
	// A person moved only the tags of the tagged row after the list read it.
	if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_rich_text = '<i>F</i>' WHERE id = $1`, tagged); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		id     int64
		status db.TranslationStatus
		text   string
		rich   string
	}{
		"waiting and never judged":      {waiting, waitingStatus, "A", ""},
		"locked":                        {locked, approved, "B", ""},
		"text changed since the list":   {confirmed, approved, "old", ""},
		"status changed since the list": {confirmed, waitingStatus, "C", ""},
		"tags changed since the list":   {tagged, approved, "F", "<b>F</b>"},
	} {
		if err := score(c.id, c.status, c.text, c.rich); !errors.Is(err, pgx.ErrNoRows) {
			t.Errorf("score on a row %s: err = %v, want no row", name, err)
		}
	}
	if err := score(confirmed, approved, "C", ""); err != nil {
		t.Fatalf("score on confirmed row: %v", err)
	}
	if err := score(confirmed, approved, "C", ""); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("second score by the same task: err = %v, want no row", err)
	}
	text := "D"
	_, err := e.q.UpdateTranslationPredict(ctx, db.UpdateTranslationPredictParams{
		ID: unsent, ActiveText: &text, Status: db.TranslationStatusAutoApproved, AssignmentID: &e.stepID,
		PredictOutcome: db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApeApproved, Valid: true},
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rewrite of a confirmed row without rewrite_confirmed: err = %v, want no row", err)
	}
}

// An APE-only prompt never judges. Allow rewrite: a confirmed segment it
// leaves unchanged keeps its approval, one it fixes takes the fix. Score and
// comment only: its fix goes into the comment, and the segment counts as
// scored.
func TestIntegrationRunAIStep_APEOnlyPromptOnConfirmedSegments(t *testing.T) {
	apeOnly := db.CreateAIPromptParams{OutText: true, OutComments: true}
	t.Run("allow rewrite", func(t *testing.T) {
		e := newConfirmedEnvPrompt(t, `{"confirmed": "rewrite"}`, apeOnly)
		fine := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'Correct', origin = 'tm', tm_match_percent = 100`)
		fixed := e.seg(t, 2, db.TranslationStatusApproved, `active_text = 'Ancien terme', origin = 'tm', tm_match_percent = 100`)
		e.verdicts["2"] = `"postedit":null,"comment":null`
		e.verdicts["3"] = `"postedit":"Nouveau terme","comment":null`
		res, sent := e.run(t)
		if sent != "2,3" {
			t.Fatalf("sent %s, want 2,3", sent)
		}
		if got := e.row(t, fine); got.status != "approved" || got.text != "Correct" || got.outcome != "" {
			t.Errorf("unchanged segment = %+v, want its approval kept and no verdict", got)
		}
		if res.AutoApproved+res.NeedsReview != 1 {
			t.Errorf("counts = %d approved, %d need review; want only the fixed segment counted", res.AutoApproved, res.NeedsReview)
		}
		if k := e.historyKinds(t, fine); strings.Contains(k, "unconfirmed") {
			t.Errorf("unchanged segment history = %q, want no unconfirmed row", k)
		}
		if got := e.row(t, fixed); got.text != "Nouveau terme" {
			t.Errorf("fixed segment = %+v, want the postedit", got)
		}
	})
	t.Run("an earlier step's verdict", func(t *testing.T) {
		e := newConfirmedEnvPrompt(t, `{"confirmed": "rewrite"}`, apeOnly)
		// An earlier AI step's approval, put back to waiting by this step's start.
		id := e.seg(t, 1, db.TranslationStatusNeedsReview, `active_text = 'Machine', origin = 'mt', predict_outcome = 'approved', qe_note = '80'`)
		e.verdicts["2"] = `"postedit":null,"comment":null`
		res, sent := e.run(t)
		if sent != "2" {
			t.Fatalf("sent %s, want 2", sent)
		}
		got := e.row(t, id)
		if got.outcome != "approved" || got.note != "80" || got.status != "needs_review" {
			t.Errorf("segment = %+v, want the earlier verdict and score kept", got)
		}
		if got.sentBy == nil || *got.sentBy != e.stepID {
			t.Errorf("sent by %v, want this step's task %d", got.sentBy, e.stepID)
		}
		if res.AutoApproved+res.NeedsReview != 0 {
			t.Errorf("counts = %d approved, %d need review; want none", res.AutoApproved, res.NeedsReview)
		}
	})
	t.Run("score and comment only", func(t *testing.T) {
		e := newConfirmedEnvPrompt(t, `{"confirmed": "score"}`, apeOnly)
		id := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'Ancien terme', origin = 'tm', tm_match_percent = 100`)
		e.verdicts["2"] = `"postedit":"Nouveau terme","comment":null`
		res, sent := e.run(t)
		if sent != "2" || res.Scored != 1 {
			t.Fatalf("sent %s, scored %d; want 2, 1", sent, res.Scored)
		}
		if got := e.row(t, id); got.text != "Ancien terme" || got.status != "approved" {
			t.Errorf("segment = %+v, want text and status kept", got)
		}
		if c := e.comments(t, id); !strings.Contains(c, "Suggested: Nouveau terme") {
			t.Errorf("comment = %q, want the suggested text", c)
		}
	})
}

// The rewrite write refuses a locked row, a row the task already sent, and a
// row whose status or text changed since the list read it.
func TestIntegrationConfirmedRewriteGuards(t *testing.T) {
	e := newConfirmedEnv(t, `{"confirmed": "rewrite"}`)
	ctx := context.Background()
	locked := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'A', origin = 'mt', locked = true`)
	once := e.seg(t, 2, db.TranslationStatusApproved, `active_text = 'B', origin = 'mt'`)
	moved := e.seg(t, 3, db.TranslationStatusNeedsReview, `active_text = 'C', origin = 'mt'`)
	edited := e.seg(t, 4, db.TranslationStatusApproved, `active_text = 'D', origin = 'mt'`)
	newText := "X"
	rewrite := func(id int64, listed db.TranslationStatus, listedText string) error {
		_, err := e.q.UpdateTranslationPredict(ctx, db.UpdateTranslationPredictParams{
			ID: id, ActiveText: &newText, Status: db.TranslationStatusAutoApproved, AssignmentID: &e.stepID,
			PredictOutcome:   db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApeApproved, Valid: true},
			ListedStatus:     db.NullTranslationStatus{TranslationStatus: listed, Valid: true},
			ListedText:       &listedText,
			RewriteConfirmed: true, ResendScored: true,
		})
		return err
	}
	if err := rewrite(locked, db.TranslationStatusApproved, "A"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rewrite of a locked row: err = %v, want no row", err)
	}
	if err := rewrite(once, db.TranslationStatusApproved, "B"); err != nil {
		t.Fatalf("first rewrite: %v", err)
	}
	if err := rewrite(once, db.TranslationStatusAutoApproved, "X"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("second rewrite by the same task: err = %v, want no row", err)
	}
	// Listed waiting for review, confirmed by a person since.
	if _, err := e.pool.Exec(ctx, `UPDATE translations SET status = 'approved' WHERE id = $1`, moved); err != nil {
		t.Fatal(err)
	}
	if err := rewrite(moved, db.TranslationStatusNeedsReview, "C"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rewrite of a row confirmed since the list: err = %v, want no row", err)
	}
	// Listed with text D, changed and re-confirmed since.
	if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'D2' WHERE id = $1`, edited); err != nil {
		t.Fatal(err)
	}
	if err := rewrite(edited, db.TranslationStatusApproved, "D"); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rewrite of a row edited since the list: err = %v, want no row", err)
	}
	if got := e.row(t, edited); got.text != "D2" {
		t.Errorf("edited row text = %q, want the person's D2", got.text)
	}
	// Listed with plain text E and tags <b>E</b>; a person moved only the tags.
	tags := e.seg(t, 5, db.TranslationStatusApproved, `active_text = 'E', active_rich_text = '<b>E</b>', origin = 'mt'`)
	if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_rich_text = '<i>E</i>' WHERE id = $1`, tags); err != nil {
		t.Fatal(err)
	}
	listedRich := "<b>E</b>"
	_, err := e.q.UpdateTranslationPredict(ctx, db.UpdateTranslationPredictParams{
		ID: tags, ActiveText: &newText, Status: db.TranslationStatusAutoApproved, AssignmentID: &e.stepID,
		PredictOutcome: db.NullPredictOutcome{PredictOutcome: db.PredictOutcomeApeApproved, Valid: true},
		ListedStatus:   db.NullTranslationStatus{TranslationStatus: db.TranslationStatusApproved, Valid: true},
		ListedText:     ptrTo("E"), ListedRichText: &listedRich,
		RewriteConfirmed: true, ResendScored: true,
	})
	if !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rewrite of a row whose tags changed since the list: err = %v, want no row", err)
	}
}

func ptrTo(s string) *string { return &s }

// A clear forgets which task sent the row, so a refilled segment is sent again.
func TestIntegrationClearForgetsTheSendingTask(t *testing.T) {
	e := newConfirmedEnv(t, `{"confirmed": "score"}`)
	id := e.seg(t, 1, db.TranslationStatusApproved, `active_text = 'A', origin = 'mt'`)
	if _, sent := e.run(t); sent != "2" {
		t.Fatalf("sent %s, want 2", sent)
	}
	if _, err := e.q.ClearTranslation(context.Background(), db.ClearTranslationParams{ID: id}); err != nil {
		t.Fatal(err)
	}
	if got := e.row(t, id); got.sentBy != nil {
		t.Errorf("cleared row still marked sent by task %d", *got.sentBy)
	}
	for name, clear := range map[string]func() error{
		"job": func() error {
			_, err := e.q.ClearTranslationsByJob(context.Background(), db.ClearTranslationsByJobParams{FileID: e.file.ID, TargetLanguage: "fr", ScopeAll: true})
			return err
		},
		"project": func() error {
			_, err := e.q.ClearTranslationsByProject(context.Background(), db.ClearTranslationsByProjectParams{ProjectID: e.project.ID, ScopeAll: true})
			return err
		},
	} {
		if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET active_text = 'A', status = 'approved', ai_sent_step_id = $2 WHERE id = $1`, id, e.stepID); err != nil {
			t.Fatal(err)
		}
		if err := clear(); err != nil {
			t.Fatalf("clear by %s: %v", name, err)
		}
		if got := e.row(t, id); got.sentBy != nil {
			t.Errorf("clear by %s left the row marked sent by task %d", name, *got.sentBy)
		}
	}
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET active_text = 'B', status = 'approved', origin = 'mt' WHERE id = $1`, id); err != nil {
		t.Fatal(err)
	}
	if _, sent := e.run(t); sent != "2" {
		t.Errorf("refilled segment: sent %s, want 2", sent)
	}
}
