package job_test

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

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/job"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/worker"
	"openloc/internal/workflow"
)

var dayUsed = fmt.Errorf("the day's allowance: %w", planlimit.ErrWaits)

// waitFixture is a job whose runs use up the day's allowance of the plan, on
// a server whose queue keeps the rest of such a run.
func waitFixture(t *testing.T, fake *fakePipeline) detachFixture {
	t.Helper()
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	// The enqueuer keeps a waiting run in the database; nothing here reaches
	// its queue client.
	return seedWaitFixture(t, pool, q, fake, worker.NewEnqueuer(nil, q, ""))
}

func seedWaitFixture(t *testing.T, pool *pgxpool.Pool, q db.Querier, fake *fakePipeline, queue job.TaskEnqueuer) detachFixture {
	t.Helper()
	tenant := testutil.SeedTenant(t, q, "WaitCo-"+t.Name())
	user := testutil.SeedUser(t, q, tenant.ID, "u@wait.test", "pass")
	project := testutil.SeedProject(t, q, tenant.ID, "Wait Project", "en", []string{"de"})
	jobRow := testutil.SeedJob(t, q, testutil.SeedFile(t, q, project.ID, "f.txt", db.FileFormatTxt).ID, "de")
	h := job.NewHandler(q, pool, fake, queue)
	return detachFixture{q: q, pool: pool, h: h, fake: fake, r: detachRouter(h, user.ID, tenant.ID), jobID: jobRow.ID, userID: user.ID, tenant: tenant.ID}
}

func (fx detachFixture) post(endpoint string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	fx.r.ServeHTTP(rec, httptest.NewRequest("POST", fmt.Sprintf("/api/jobs/%d/%s", fx.jobID, endpoint), nil))
	return rec
}

func (fx detachFixture) job(t *testing.T) db.Job {
	t.Helper()
	got, err := fx.q.GetJob(context.Background(), fx.jobID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	return got
}

// keptRun is the run the job waits with; ok is false when it has none.
func (fx detachFixture) keptRun(t *testing.T) (taskType string, p worker.PipelinePayload, ok bool) {
	t.Helper()
	var raw []byte
	err := fx.pool.QueryRow(context.Background(), `SELECT task_type, payload FROM job_waits WHERE job_id = $1`, fx.jobID).Scan(&taskType, &raw)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", p, false
	}
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return taskType, p, true
}

func (fx detachFixture) waits(t *testing.T) {
	t.Helper()
	got := fx.job(t)
	if got.Status != "stopped" || !strings.HasPrefix(got.CurrentStep, pipeline.WaitingStepPrefix) || got.ErrorMessage != nil ||
		pipeline.IsPipelineRunning(got.Status, got.CurrentStep) {
		t.Fatalf("job = %q %q (error %v), want stopped under a waiting label and no error", got.Status, got.CurrentStep, got.ErrorMessage)
	}
}

// A run started from the job's buttons that uses up the day's allowance is
// not an error: the answer says it waits, the rest is kept for the queue, and
// the job reads as waiting and not as running.
func TestIntegrationRequestRunWaitsForTheNextDay(t *testing.T) {
	t.Run("machine translation", func(t *testing.T) {
		fx := waitFixture(t, &fakePipeline{failWith: dayUsed})
		rec := fx.post("mt-apply")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"waiting":true`) {
			t.Fatalf("answer = %d %s, want 200 with waiting:true", rec.Code, rec.Body)
		}
		taskType, p, ok := fx.keptRun(t)
		if !ok || taskType != worker.TaskPipeline || !p.Phases.UseMT || p.Phases.UseTM || !p.Phases.Manual ||
			p.JobID != fx.jobID || p.TenantID != fx.tenant || !p.Waited || p.TriggeredBy == nil || *p.TriggeredBy != fx.userID {
			t.Fatalf("kept run = %q %+v (found %v), want this user's manual MT run of this job", taskType, p, ok)
		}
		fx.waits(t)

		// A run that ends leaves the job reading as waiting, with no stop
		// request left. Another organization's id changes nothing.
		testutil.Exec(t, fx.pool, `UPDATE jobs SET status = 'in_progress', current_step = 'Running MT', stop_requested_at = now() WHERE id = $1`, fx.jobID)
		other := testutil.SeedTenant(t, fx.q, "ElseCo-"+t.Name())
		for _, c := range []struct{ tenantID, rows int64 }{{other.ID, 0}, {fx.tenant, 1}} {
			n, err := fx.q.RestJob(context.Background(), db.RestJobParams{
				ID: fx.jobID, TenantID: c.tenantID, Step: "mt-apply complete", WaitingStep: pipeline.WaitingStepPrefix,
			})
			if err != nil || n != c.rows {
				t.Fatalf("organization %d ended the run of %d jobs, %v; want %d", c.tenantID, n, err, c.rows)
			}
			if got := fx.job(t); got.StopRequestedAt.Valid != (c.rows == 0) {
				t.Fatalf("after organization %d: stop requested = %v", c.tenantID, got.StopRequestedAt.Valid)
			}
		}
		fx.waits(t)

		// Another run of the job that ends does not end the wait: a later
		// part of a selection with nothing left to do, or Apply TM.
		fx.fake.failWith = nil
		for _, endpoint := range []string{"mt-apply", "tm-apply"} {
			if rec := fx.post(endpoint); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"waiting":true`) {
				t.Fatalf("%s on the waiting job = %d %s, want 200 and no wait", endpoint, rec.Code, rec.Body)
			}
			if taskType, kept, ok := fx.keptRun(t); !ok || taskType != worker.TaskPipeline || !reflect.DeepEqual(kept, p) {
				t.Fatalf("kept run after %s = %q %+v (found %v), want the same run still kept", endpoint, taskType, kept, ok)
			}
			fx.waits(t)
		}
	})
	t.Run("AI step", func(t *testing.T) {
		third := pipeline.Reviewed{TranslationID: 7, Position: 2}
		fake := &fakePipeline{failWith: dayUsed, aiResult: pipeline.AIStepResult{Reviewed: third}}
		fx := waitFixture(t, fake)
		rec := fx.post("ai-step")
		if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"waiting":true`) {
			t.Fatalf("answer = %d %s, want 200 with waiting:true", rec.Code, rec.Body)
		}
		taskType, p, ok := fx.keptRun(t)
		if !ok || taskType != worker.TaskAIStep || p.JobID != fx.jobID || p.Reviewed != third {
			t.Fatalf("kept run = %q %+v (found %v), want this job's AI step with how far it got", taskType, p, ok)
		}
		fx.waits(t)

		// The button on a job that waits with an AI step goes on from there.
		if rec := fx.post("ai-step"); rec.Code != http.StatusOK {
			t.Fatalf("the second run: %d %s", rec.Code, rec.Body)
		}
		if want := []pipeline.Reviewed{{}, third}; !reflect.DeepEqual(fake.aiFrom, want) {
			t.Fatalf("where each run went on from = %+v, want %+v", fake.aiFrom, want)
		}
		fx.waits(t)

		// A run that finishes the step leaves nothing kept, so the step does
		// not run again by itself.
		fake.failWith = nil
		if rec := fx.post("ai-step"); rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), `"waiting":true`) {
			t.Fatalf("the run that finishes: %d %s", rec.Code, rec.Body)
		}
		if _, _, ok := fx.keptRun(t); ok {
			t.Fatal("a finished AI step left its kept run")
		}
		if got := fx.job(t); got.Status != "in_progress" || got.CurrentStep != "ai-step complete" {
			t.Fatalf("job = %q %q, want in_progress under ai-step complete", got.Status, got.CurrentStep)
		}
	})
}

// A person's stop, a failure and a completion each end a job's wait at once:
// the kept run goes with that write, so nothing done after it (a new run,
// dismissing the failure, reopening the task) starts it. Queueing a run keeps
// it.
func TestIntegrationStopFailureAndCompletionEndTheWait(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		end, after func(t *testing.T, fx detachFixture) error
		kept       bool
		step       string
	}{
		"a run is queued": {kept: true, step: "Queued for pre-translation",
			end: func(_ *testing.T, fx detachFixture) error {
				return fx.q.UpdateJobStatus(ctx, db.UpdateJobStatusParams{ID: fx.jobID, Status: "queued", CurrentStep: "Queued for pre-translation"})
			}},
		"a person stops a later run, then runs Apply TM": {step: "tm-apply complete",
			end: func(_ *testing.T, fx detachFixture) error {
				return fx.q.MarkJobStopped(ctx, db.MarkJobStoppedParams{ID: fx.jobID, CurrentStep: "Stopped — run Pre-translate again to resume"})
			},
			after: func(t *testing.T, fx detachFixture) error {
				fx.fake.failWith = nil
				if rec := fx.post("tm-apply"); rec.Code != http.StatusOK {
					t.Fatalf("Apply TM after the stop: %d %s", rec.Code, rec.Body)
				}
				return nil
			}},
		"a later run fails, then the failure is dismissed": {step: pipeline.ErrorDismissedStepLabel,
			end: func(t *testing.T, fx detachFixture) error {
				fx.fake.failWith = errors.New("the provider is down")
				if rec := fx.post("mt-apply"); rec.Code == http.StatusOK {
					t.Fatalf("the failing run answered %d %s", rec.Code, rec.Body)
				}
				return nil
			},
			after: func(_ *testing.T, fx detachFixture) error {
				_, err := workflow.DismissFailure(ctx, fx.q, fx.jobID)
				return err
			}},
		"the job is completed, then its task is reopened": {step: pipeline.ReopenedStepLabel,
			end: func(_ *testing.T, fx detachFixture) error {
				return fx.q.UpdateJobStatus(ctx, db.UpdateJobStatusParams{ID: fx.jobID, Status: "completed", CurrentStep: "completed"})
			},
			after: func(_ *testing.T, fx detachFixture) error {
				_, err := fx.q.MarkJobReopened(ctx, db.MarkJobReopenedParams{ID: fx.jobID, CurrentStep: pipeline.ReopenedStepLabel})
				return err
			}},
	} {
		t.Run(name, func(t *testing.T) {
			fx := waitFixture(t, &fakePipeline{failWith: dayUsed})
			if rec := fx.post("mt-apply"); rec.Code != http.StatusOK {
				t.Fatalf("the run that waits: %d %s", rec.Code, rec.Body)
			}
			fx.waits(t)
			if err := c.end(t, fx); err != nil {
				t.Fatal(err)
			}
			if _, _, ok := fx.keptRun(t); ok != c.kept {
				t.Fatalf("kept run right after = %v, want %v", ok, c.kept)
			}
			if c.after != nil {
				if err := c.after(t, fx); err != nil {
					t.Fatal(err)
				}
			}
			_, _, ok := fx.keptRun(t)
			if got := fx.job(t); ok != c.kept || got.CurrentStep != c.step {
				t.Fatalf("at the end: kept run %v, job %q %q; want kept %v under %q", ok, got.Status, got.CurrentStep, c.kept, c.step)
			}
		})
	}
}

// A server with no queue cannot go on by itself, so the run fails.
func TestIntegrationRequestRunWithNoQueueFails(t *testing.T) {
	fake := &fakePipeline{failWith: dayUsed}
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	fx := seedWaitFixture(t, pool, q, fake, nil)
	if rec := fx.post("mt-apply"); rec.Code == http.StatusOK {
		t.Fatalf("answer = %d %s, want a failure", rec.Code, rec.Body)
	}
	if got := fx.job(t); got.Status != "failed" {
		t.Fatalf("job = %q %q, want failed", got.Status, got.CurrentStep)
	}
	if _, _, ok := fx.keptRun(t); ok {
		t.Fatal("a run was kept on a server with no queue")
	}
}
