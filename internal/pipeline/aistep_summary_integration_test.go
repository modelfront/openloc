package pipeline_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/testutil"
	"openloc/pkg/extsdk"
)

// summaryEnv is a job whose AI step runs a QE prompt with the default scope
// against a stub that records the segments it was sent and asks for review
// of each.
type summaryEnv struct {
	*aiUsageEnv
	jobID  int64
	stepID int64

	mu   sync.Mutex
	sent []string
}

func newSummaryEnv(t *testing.T) *summaryEnv {
	t.Helper()
	e := &summaryEnv{}
	return e.setUp(t, usageStub(t, func(id string) string {
		e.mu.Lock()
		defer e.mu.Unlock()
		e.sent = append(e.sent, strings.Trim(id, `"`))
		return `"approved":false,"score":40`
	}))
}

func (e *summaryEnv) setUp(t *testing.T, engines *testutil.FakeEngines) *summaryEnv {
	t.Helper()
	e.aiUsageEnv = newAIUsageEnv(t, engines)
	engine := e.engine(t, "Reviewer", "qe_ape", true)
	job := testutil.SeedJob(t, e.q, e.file.ID, "fr")
	routerID := testutil.SeedRouterForEngine(t, e.q, e.tenant.ID, engine.ID)
	e.stepID = testutil.SeedAIJobStepWithRouter(t, e.q, e.project.SettingsProfileID, job.ID, routerID)
	e.jobID = job.ID
	return e
}

// seg adds a segment at position pos with an fr row in the given state, set
// by the SQL assignments in set (on translations t).
func (e *summaryEnv) seg(t *testing.T, pos int32, status db.TranslationStatus, set string) {
	t.Helper()
	tr := testutil.SeedTranslation(t, e.q, testutil.SeedSegment(t, e.q, e.file.ID, "Source text", pos).ID, "fr", status)
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET `+set+` WHERE id = $1`, tr.ID); err != nil {
		t.Fatalf("set segment %d: %v", pos, err)
	}
}

func (e *summaryEnv) run(t *testing.T) pipeline.AIStepResult {
	t.Helper()
	e.mu.Lock()
	e.sent = nil
	e.mu.Unlock()
	res, err := e.svc.RunAIStep(context.Background(), e.tenant.ID, e.jobID, nil)
	if err != nil {
		t.Fatalf("RunAIStep: %v", err)
	}
	return res
}

func (e *summaryEnv) lastRun(t *testing.T) pipeline.AIStepSummary {
	t.Helper()
	var raw []byte
	if err := e.pool.QueryRow(context.Background(),
		`SELECT ai_last_run FROM job_step_assignments WHERE id = $1`, e.stepID).Scan(&raw); err != nil {
		t.Fatalf("read ai_last_run: %v", err)
	}
	var out pipeline.AIStepSummary
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("decode ai_last_run %q: %v", raw, err)
	}
	return out
}

func sortSkips(s []pipeline.AIStepSkip) []pipeline.AIStepSkip {
	out := append([]pipeline.AIStepSkip{}, s...)
	sort.Slice(out, func(i, j int) bool {
		if out[i].Reason != out[j].Reason {
			return out[i].Reason < out[j].Reason
		}
		return out[i].Type < out[j].Type
	})
	return out
}

// A run sends exactly the segments the skip rule keeps, counts every other
// one once under the first reason that leaves it out, with its segment type,
// and keeps that summary on the step's task.
func TestIntegrationRunAIStep_SummaryCountsWhyEachSegmentWasLeftOut(t *testing.T) {
	e := newSummaryEnv(t)
	// Position 0 (seeded by the env): machine translation, waiting — sent.
	if _, err := e.pool.Exec(context.Background(),
		`UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
		t.Fatal(err)
	}
	// Fuzzy TM match, waiting — sent.
	e.seg(t, 1, db.TranslationStatusNeedsReview, `active_text = 'Flou', origin = 'tm', tm_match_percent = 80`)
	// 100% match from a bilingual file, approved: approved, file import.
	e.seg(t, 2, db.TranslationStatusApproved, `active_text = 'Importé', origin = 'tm', tm_match_percent = 100, match_from_file = true`)
	// 101% match, auto-approved: approved, ICE.
	e.seg(t, 3, db.TranslationStatusAutoApproved, `active_text = 'Contexte', origin = 'tm', tm_match_percent = 101`)
	// No target text: empty.
	e.seg(t, 4, db.TranslationStatusNeedsReview, `active_text = NULL`)
	// A person's text, waiting: out of the default scope, human.
	e.seg(t, 5, db.TranslationStatusNeedsReview, `active_text = 'À la main', origin = NULL`)
	// Locked machine translation, waiting: locked.
	e.seg(t, 6, db.TranslationStatusNeedsReview, `active_text = 'Verrou', origin = 'mt', locked = true`)
	// Already given a verdict: already scored.
	e.seg(t, 7, db.TranslationStatusNeedsReview, `active_text = 'Noté', origin = 'mt', predict_outcome = 'rejected'`)

	res := e.run(t)

	sort.Strings(e.sent)
	// The AI reads the position the editor shows, one-based.
	if got := strings.Join(e.sent, ","); got != "1,2" {
		t.Errorf("segments sent to the AI: %s, want 1,2", got)
	}
	if res.Total != 2 {
		t.Errorf("Total = %d, want 2 sent", res.Total)
	}
	want := []pipeline.AIStepSkip{
		{Reason: pipeline.AISkipAlreadyScored, Type: "mt", Count: 1},
		{Reason: pipeline.AISkipApproved, Type: "file_import", Count: 1},
		{Reason: pipeline.AISkipApproved, Type: "ice", Count: 1},
		{Reason: pipeline.AISkipEmpty, Type: "untranslated", Count: 1},
		{Reason: pipeline.AISkipLocked, Type: "mt", Count: 1},
		{Reason: pipeline.AISkipOutOfScope, Type: "human", Count: 1},
	}
	if got := sortSkips(res.Skipped); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %+v\nwant      %+v", got, want)
	}
	last := e.lastRun(t)
	if last.Sent != 2 || !reflect.DeepEqual(sortSkips(last.Skipped), want) {
		t.Errorf("step's ai_last_run = %+v, want sent 2 and the same skips", last)
	}
}

// A run with nothing to send still says why, in its result and on the task.
func TestIntegrationRunAIStep_SummaryWhenNothingIsSent(t *testing.T) {
	e := newSummaryEnv(t)
	// The env's segment: an approved file import.
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET active_text = 'Importé', status = 'approved',
		origin = 'file_import', match_from_file = true WHERE id = $1`, e.tr.ID); err != nil {
		t.Fatal(err)
	}
	e.seg(t, 1, db.TranslationStatusNeedsReview, `active_text = NULL`)

	res := e.run(t)

	if res.SkipReason != pipeline.PhaseSkipNoSegments || res.Total != 0 || len(e.sent) != 0 {
		t.Fatalf("SkipReason=%q Total=%d sent=%v, want no_segments and nothing sent", res.SkipReason, res.Total, e.sent)
	}
	want := []pipeline.AIStepSkip{
		{Reason: pipeline.AISkipApproved, Type: "file_import", Count: 1},
		{Reason: pipeline.AISkipEmpty, Type: "untranslated", Count: 1},
	}
	if got := sortSkips(res.Skipped); !reflect.DeepEqual(got, want) {
		t.Errorf("Skipped = %+v\nwant      %+v", got, want)
	}
	if last := e.lastRun(t); last.Sent != 0 || !reflect.DeepEqual(sortSkips(last.Skipped), want) {
		t.Errorf("step's ai_last_run = %+v, want sent 0 and the same skips", last)
	}
}

// A run that fails part-way still replaces the step's last run: the task
// never shows an older run's numbers for a run that did send segments.
func TestIntegrationRunAIStep_FailedRunReplacesTheLastRun(t *testing.T) {
	e := (&summaryEnv{}).setUp(t, &testutil.FakeEngines{Reply: func(string, extsdk.CompleteRequest) (extsdk.CompleteResponse, error) {
		return extsdk.CompleteResponse{}, errors.New("provider down")
	}})
	if _, err := e.pool.Exec(context.Background(), `UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
		t.Fatal(err)
	}
	// What an earlier run left on the task.
	if _, err := e.pool.Exec(context.Background(),
		`UPDATE job_step_assignments SET ai_last_run = '{"sent": 0, "skipped": []}' WHERE id = $1`, e.stepID); err != nil {
		t.Fatal(err)
	}

	if _, err := e.svc.RunAIStep(context.Background(), e.tenant.ID, e.jobID, nil); err == nil {
		t.Fatal("RunAIStep succeeded with a failing provider")
	}

	if last := e.lastRun(t); last.Sent != 1 {
		t.Errorf("step's ai_last_run = %+v, want this run's 1 sent", last)
	}
}

// The counts follow the step's own scope, and a round that reviews all
// ignores it, just as the list of rows sent does.
func TestIntegrationRunAIStep_SummaryFollowsTheStepScope(t *testing.T) {
	for name, reviewAll := range map[string]bool{"the step's scope": false, "a round that reviews all": true} {
		t.Run(name, func(t *testing.T) {
			e := newSummaryEnv(t)
			ctx := context.Background()
			// The scope leaves out machine translation and keeps people's text.
			if _, err := e.pool.Exec(ctx, `UPDATE workflow_steps SET scope = '{"exclude_types": ["mt"]}'
				WHERE id = (SELECT workflow_step_id FROM job_step_assignments WHERE id = $1)`, e.stepID); err != nil {
				t.Fatal(err)
			}
			if _, err := e.pool.Exec(ctx, `UPDATE job_step_assignments SET ai_review_all = $2 WHERE id = $1`, e.stepID, reviewAll); err != nil {
				t.Fatal(err)
			}
			// Position 0: machine translation, waiting.
			if _, err := e.pool.Exec(ctx, `UPDATE translations SET active_text = 'Bonjour', origin = 'mt' WHERE id = $1`, e.tr.ID); err != nil {
				t.Fatal(err)
			}
			// A person's text, waiting.
			e.seg(t, 1, db.TranslationStatusNeedsReview, `active_text = 'À la main', origin = NULL`)

			res := e.run(t)

			sort.Strings(e.sent)
			want, wantSkipped := "2", []pipeline.AIStepSkip{{Reason: pipeline.AISkipOutOfScope, Type: "mt", Count: 1}}
			if reviewAll {
				want, wantSkipped = "1,2", nil
			}
			if got := strings.Join(e.sent, ","); got != want {
				t.Errorf("segments sent: %s, want %s", got, want)
			}
			if got := sortSkips(res.Skipped); len(got) != len(wantSkipped) || (len(got) > 0 && !reflect.DeepEqual(got, wantSkipped)) {
				t.Errorf("Skipped = %+v, want %+v", got, wantSkipped)
			}
		})
	}
}
