package worker_test

import (
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/pipeline"
	"openloc/internal/planlimit"
	"openloc/internal/testutil"
	"openloc/internal/worker"
)

// fakeQueue records the tasks the sweep puts back in the queue.
type fakeQueue struct {
	tasks []*asynq.Task
	opts  [][]asynq.Option
	err   error
}

func (f *fakeQueue) enqueue(task *asynq.Task, opts ...asynq.Option) (*asynq.TaskInfo, error) {
	if f.err != nil {
		return nil, f.err
	}
	f.tasks, f.opts = append(f.tasks, task), append(f.opts, opts)
	return &asynq.TaskInfo{ID: "queued-again"}, nil
}

func (f *fakeQueue) payload(t *testing.T, i int) worker.PipelinePayload {
	t.Helper()
	var p worker.PipelinePayload
	if err := json.Unmarshal(f.tasks[i].Payload(), &p); err != nil {
		t.Fatal(err)
	}
	return p
}

// planRoom says, per organization, whether its plan has room today. An
// organization it does not list has a plan within its words.
type planRoom map[int64]bool

func (r planRoom) BulkWords(_ context.Context, tenantID int64) (planlimit.DayWords, error) {
	room, ok := r[tenantID]
	if !ok {
		return nil, nil
	}
	return dayRoom(room), nil
}

type dayRoom bool

func (d dayRoom) Take(context.Context, int64) (bool, error) { return bool(d), nil }
func (d dayRoom) HasRoom(context.Context) (bool, error)     { return bool(d), nil }
func (dayRoom) GiveBack(context.Context, int64)             {}

// settledJobs records the jobs reported as no longer running.
type settledJobs struct{ jobs []int64 }

func (s *settledJobs) JobSettled(_ context.Context, _, jobID int64) { s.jobs = append(s.jobs, jobID) }

var allowanceUsed = &pipeline.MTFailureError{Err: fmt.Errorf("mt translate waits (translated 60/100): %w", planlimit.ErrWaits)}

func (f retryFixture) getJob(t *testing.T, jobID int64) db.Job {
	t.Helper()
	job, err := f.q.GetJob(context.Background(), jobID)
	if err != nil {
		t.Fatalf("GetJob: %v", err)
	}
	return job
}

func (f retryFixture) waitRows(t *testing.T, jobID int64) int64 {
	t.Helper()
	return testutil.CountRows(t, f.pool, `SELECT count(*) FROM job_waits WHERE job_id = $1`, jobID)
}

// sweeper is a sweep over the fixture's database, a fake queue and room.
func (f retryFixture) sweeper(queue *fakeQueue, room planRoom) *worker.WaitSweeper {
	return worker.NewWaitSweeper(f.pool, f.q, room, worker.NewEnqueuerForTest(queue.enqueue, f.q, "q"))
}

func sweep(t *testing.T, s *worker.WaitSweeper) {
	t.Helper()
	if err := s.HandleSweep(context.Background(), worker.NewWaitSweepTask()); err != nil {
		t.Fatalf("sweep: %v", err)
	}
}

func waits(job db.Job) bool {
	return job.Status == "stopped" && strings.HasPrefix(job.CurrentStep, pipeline.WaitingStepPrefix)
}

// waitingJob is a job whose pre-translation used up the day: it waits, with
// its run kept.
func (f retryFixture) waitingJob(t *testing.T, name string) db.Job {
	t.Helper()
	job, task := f.job(t, name, worker.TaskPipeline)
	h := worker.NewHandler(&scriptedPipeline{results: []scriptedResult{{err: allowanceUsed}}}, f.q)
	if err := deliver(t, h.HandlePipeline, task, false, false); err != nil {
		t.Fatalf("the run that uses up the day: %v", err)
	}
	if got := f.getJob(t, job.ID); !waits(got) || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("job = %q %q with %d kept runs, want a waiting job with one", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
	return job
}

// A pre-translation that uses up the day's allowance of the plan ends without
// an error (asynq must not retry it). Its job reads as waiting and not as
// running, so people can work in it, and nobody is told the job is settled.
// The sweep leaves it while the plan has no room and puts the same run back
// in the queue once it has. That run does only what is left, and the History
// entry of the finished run reports both days.
func TestIntegrationWorkerRunWaitsAndGoesOnWhenThePlanHasRoom(t *testing.T) {
	f := newRetryFixture(t)
	job, task := f.job(t, "waits.txt", worker.TaskPipeline)
	fake := &scriptedPipeline{results: []scriptedResult{
		{outcome: pipeline.TranslateOutcome{TMExact: 2, TMNames: []string{"Default TM"}, MTTranslated: 60, MTEngine: "DeepL Pro"}, err: allowanceUsed},
		{outcome: pipeline.TranslateOutcome{MTTranslated: 40, MTEngine: "DeepL Pro"}},
	}}
	settled := &settledJobs{}
	h := worker.NewHandler(fake, f.q).WithSettledNotifier(settled)

	if err := deliver(t, h.HandlePipeline, task, false, false); err != nil {
		t.Fatalf("the run that uses up the day: %v, want no error", err)
	}
	got := f.getJob(t, job.ID)
	if !waits(got) || got.ErrorMessage != nil || pipeline.IsPipelineRunning(got.Status, got.CurrentStep) {
		t.Fatalf("job = %q %q (error %v), want stopped under a waiting label and no error", got.Status, got.CurrentStep, got.ErrorMessage)
	}
	if len(settled.jobs) != 0 {
		t.Fatalf("a waiting job was reported as settled: %v", settled.jobs)
	}

	queue := &fakeQueue{}
	sweep(t, f.sweeper(queue, planRoom{f.tenant.ID: false}))
	if len(queue.tasks) != 0 || !waits(f.getJob(t, job.ID)) || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("with no room: %d tasks queued, job %q; want the job left waiting", len(queue.tasks), f.getJob(t, job.ID).CurrentStep)
	}

	sweep(t, f.sweeper(queue, planRoom{f.tenant.ID: true}))
	if len(queue.tasks) != 1 || queue.tasks[0].Type() != worker.TaskPipeline {
		t.Fatalf("with room: tasks = %v, want this job's pipeline task", queue.tasks)
	}
	var first worker.PipelinePayload
	if err := json.Unmarshal(task.Payload(), &first); err != nil {
		t.Fatal(err)
	}
	again := queue.payload(t, 0)
	if !again.Waited || again.JobID != job.ID || !again.EnqueuedAt.Equal(first.EnqueuedAt) {
		t.Fatalf("queued again = %+v, want the same run marked as one that waited", again)
	}
	if opts := fmt.Sprint(queue.opts[0]); !strings.Contains(opts, `Queue("q-long")`) || !strings.Contains(opts, "TaskID(") {
		t.Fatalf("options %s, want the long queue and a task id", opts)
	}
	got = f.getJob(t, job.ID)
	if got.Status != "queued" || got.CurrentStep != "Queued for pre-translation" || f.waitRows(t, job.ID) != 0 {
		t.Fatalf("job = %q %q with %d kept runs, want queued and none", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
	// The job names its task in the queue, which is how a cancel finds it.
	if got.AsynqTaskID == nil || !strings.Contains(fmt.Sprint(queue.opts[0]), fmt.Sprintf("TaskID(%q)", *got.AsynqTaskID)) {
		t.Fatalf("the job's task id = %v, want the id of the queued task (%v)", got.AsynqTaskID, queue.opts[0])
	}

	if err := deliver(t, h.HandlePipeline, queue.tasks[0], false, false); err != nil {
		t.Fatalf("the run that goes on: %v", err)
	}
	if want := []pipeline.TranslatePhases{asked, mtOnly}; !reflect.DeepEqual(fake.calls, want) {
		t.Errorf("phases per day = %+v, want %+v (the TM phase is finished)", fake.calls, want)
	}
	if got := f.getJob(t, job.ID); got.Status != "in_progress" || got.CurrentStep != pipeline.IdleStep {
		t.Errorf("job at the end = %q %q, want in_progress %q", got.Status, got.CurrentStep, pipeline.IdleStep)
	}
	d := f.completed(t, "waits.txt")
	if d["tm_exact"] != float64(2) || d["mt_translated"] != float64(100) {
		t.Errorf("completed details = %v, want 2 exact and 100 MT segments over both days", d)
	}
}

// A run that goes on after a wait is a run like any other: when its first
// attempt fails, the retry runs.
func TestIntegrationWorkerRunThatWaitedIsRetried(t *testing.T) {
	f := newRetryFixture(t)
	job := f.waitingJob(t, "retried.txt")
	queue := &fakeQueue{}
	sweep(t, f.sweeper(queue, planRoom{}))
	if len(queue.tasks) != 1 {
		t.Fatalf("tasks queued = %d, want 1", len(queue.tasks))
	}
	fake := &scriptedPipeline{results: []scriptedResult{{err: providerDown}, {outcome: pipeline.TranslateOutcome{MTTranslated: 40}}}}
	h := worker.NewHandler(fake, f.q)
	if err := deliver(t, h.HandlePipeline, queue.tasks[0], false, false); err == nil {
		t.Fatal("the failed attempt returned no error")
	}
	if got := f.getJob(t, job.ID); got.Status != "queued" {
		t.Fatalf("job after the failed attempt = %q %q, want queued for the retry", got.Status, got.CurrentStep)
	}
	if err := deliver(t, h.HandlePipeline, queue.tasks[0], true, false); err != nil {
		t.Fatalf("the retry: %v", err)
	}
	if len(fake.calls) != 2 {
		t.Fatalf("the pipeline ran %d times, want the failed attempt and its retry", len(fake.calls))
	}
	if got := f.getJob(t, job.ID); got.Status != "in_progress" || got.CurrentStep != pipeline.IdleStep {
		t.Fatalf("job after the retry = %q %q, want in_progress %q", got.Status, got.CurrentStep, pipeline.IdleStep)
	}
}

// A run with no job has nowhere to wait: it fails for good.
func TestIntegrationWorkerRunWithNoJobCannotWait(t *testing.T) {
	f := newRetryFixture(t)
	file := testutil.SeedFile(t, f.q, f.project.ID, "no-job.txt", db.FileFormatTxt)
	task := pipelineTask(t, worker.TaskPipeline, worker.PipelinePayload{
		FileID: file.ID, SourceLanguage: "en", TargetLanguage: "de", TenantID: f.tenant.ID, Phases: asked,
	})
	h := worker.NewHandler(&scriptedPipeline{results: []scriptedResult{{err: allowanceUsed}}}, f.q)
	if err := deliver(t, h.HandlePipeline, task, false, false); err == nil || !pipeline.IsPermanent(err) {
		t.Fatalf("err = %v, want a failure asynq does not retry", err)
	}
}

// aiStepPipeline answers RunAIStep with the next result and records where
// each run was told to go on from.
type aiStepPipeline struct {
	scriptedPipeline
	results []pipeline.AIStepResult
	errs    []error
	from    []pipeline.Reviewed
}

func (a *aiStepPipeline) RunAIStep(ctx context.Context, _, _ int64, _ pipeline.ProgressFunc) (pipeline.AIStepResult, error) {
	i := len(a.from)
	a.from = append(a.from, pipeline.ReviewedFrom(ctx))
	return a.results[i], a.errs[i]
}

// An AI step that uses up the day waits the same way, and the run that goes
// on is told how far a comment-only step got. A later run that waits takes
// the place of the one the job waited with.
func TestIntegrationWorkerAIStepWaitsAndGoesOn(t *testing.T) {
	f := newRetryFixture(t)
	job := f.waitingJob(t, "ai-waits.txt")
	third := pipeline.Reviewed{TranslationID: 7, Position: 2}
	fake := &aiStepPipeline{
		results: []pipeline.AIStepResult{{Mode: "comment", Total: 90, Reviewed: third}, {Mode: "comment", Total: 60}},
		errs:    []error{fmt.Errorf("qe/ape: %w", planlimit.ErrWaits), nil},
	}
	h := worker.NewHandler(fake, f.q)
	task := pipelineTask(t, worker.TaskAIStep, worker.PipelinePayload{TenantID: f.tenant.ID, JobID: job.ID})

	if err := deliver(t, h.HandleAIStep, task, false, false); err != nil {
		t.Fatalf("the AI step that uses up the day: %v, want no error", err)
	}
	if got := f.getJob(t, job.ID); !waits(got) || pipeline.IsPipelineRunning(got.Status, got.CurrentStep) || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("job = %q %q with %d kept runs, want stopped under a waiting label with one", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
	e := worker.NewEnqueuerForTest((&fakeQueue{}).enqueue, f.q, "q")
	ctx := context.Background()
	if got, err := e.AIStepReviewed(ctx, job.ID, f.tenant.ID); err != nil || got != third {
		t.Fatalf("how far the waiting AI step got = %+v, %v; want %+v", got, err, third)
	}
	otherTenant := testutil.SeedTenant(t, f.q, "ElseCorp")
	if got, err := e.AIStepReviewed(ctx, job.ID, otherTenant.ID); err != nil || got != (pipeline.Reviewed{}) {
		t.Fatalf("another organization read the waiting run: %+v, %v", got, err)
	}

	queue := &fakeQueue{}
	sweep(t, f.sweeper(queue, planRoom{}))
	if len(queue.tasks) != 1 || queue.tasks[0].Type() != worker.TaskAIStep || queue.payload(t, 0).Reviewed != third {
		t.Fatalf("tasks = %v, want the one AI step task that goes on after %+v", queue.tasks, third)
	}
	if got, want := f.getJob(t, job.ID), "Queued for "+pipeline.AIStepMarker; got.Status != "queued" || got.CurrentStep != want || got.AsynqTaskID != nil {
		t.Fatalf("job = %q %q (task id %v), want queued %q and no task id: an AI step has none", got.Status, got.CurrentStep, got.AsynqTaskID, want)
	}
	if got, err := e.AIStepReviewed(ctx, job.ID, f.tenant.ID); err != nil || got != (pipeline.Reviewed{}) {
		t.Fatalf("a job with no kept run has a place to go on from: %+v, %v", got, err)
	}
	if err := deliver(t, h.HandleAIStep, queue.tasks[0], false, false); err != nil {
		t.Fatalf("the AI step that goes on: %v", err)
	}
	if want := []pipeline.Reviewed{{}, third}; !reflect.DeepEqual(fake.from, want) {
		t.Fatalf("where each run went on from = %+v, want %+v", fake.from, want)
	}
	if got, want := f.getJob(t, job.ID), pipeline.AIStepMarker+" complete"; got.Status != "in_progress" || got.CurrentStep != want {
		t.Fatalf("job at the end = %q %q, want in_progress %q", got.Status, got.CurrentStep, want)
	}
}

// A run is kept only for a job of the organization that asks: another
// organization's id keeps nothing and leaves the job as it is.
func TestIntegrationKeepingARunIsScopedToTheOrganization(t *testing.T) {
	f := newRetryFixture(t)
	job, _ := f.job(t, "theirs.txt", worker.TaskPipeline)
	other := testutil.SeedTenant(t, f.q, "ElseCorp")
	e := worker.NewEnqueuerForTest((&fakeQueue{}).enqueue, f.q, "q")
	if err := e.PipelineNextDay(context.Background(), job.FileID, "en", "de", job.ID, other.ID, mtOnly, nil); err == nil {
		t.Fatal("another organization kept a run for this job")
	}
	if got := f.getJob(t, job.ID); waits(got) || f.waitRows(t, job.ID) != 0 {
		t.Fatalf("job = %q %q with %d kept runs, want it untouched", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
}

// keptPayload is the run kept for a job.
func (f retryFixture) keptPayload(t *testing.T, jobID int64) (taskType string, p worker.PipelinePayload) {
	t.Helper()
	var raw []byte
	if err := f.pool.QueryRow(context.Background(), `SELECT task_type, payload FROM job_waits WHERE job_id = $1`, jobID).Scan(&taskType, &raw); err != nil {
		t.Fatalf("the kept run: %v", err)
	}
	if err := json.Unmarshal(raw, &p); err != nil {
		t.Fatal(err)
	}
	return taskType, p
}

// A job keeps one run. A selection sent in several requests waits once per
// request, so a run of some rows joins the rows kept before, and never takes
// the place of a kept run of the whole file. A run of the whole file, or an
// AI step, takes the kept run's place.
func TestIntegrationKeepingARunJoinsTheRowsKeptBefore(t *testing.T) {
	f := newRetryFixture(t)
	job, _ := f.job(t, "chunks.txt", worker.TaskPipeline)
	e := worker.NewEnqueuerForTest((&fakeQueue{}).enqueue, f.q, "q")
	ctx := context.Background()
	keep := func(ids ...int64) {
		t.Helper()
		phases := pipeline.TranslatePhases{UseMT: true, Manual: true, TranslationIDs: ids}
		if err := e.PipelineNextDay(ctx, job.FileID, "en", "de", job.ID, f.tenant.ID, phases, nil); err != nil {
			t.Fatal(err)
		}
	}
	kept := func() []int64 {
		t.Helper()
		_, p := f.keptPayload(t, job.ID)
		return p.Phases.TranslationIDs
	}

	keep(3, 1)
	keep(2, 3)
	if got := kept(); !reflect.DeepEqual(got, []int64{1, 2, 3}) || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("kept rows after two selections = %v, want 1, 2 and 3 in one kept run", got)
	}
	keep() // the whole file
	if got := kept(); len(got) != 0 {
		t.Fatalf("kept rows after a run of the whole file = %v, want none (the whole file)", got)
	}
	keep(9)
	if got := kept(); len(got) != 0 {
		t.Fatalf("kept rows after a selection on a kept run of the whole file = %v, want the whole file still", got)
	}
	if err := e.AIStepNextDay(ctx, job.ID, f.tenant.ID, nil, pipeline.Reviewed{}); err != nil {
		t.Fatal(err)
	}
	if taskType, _ := f.keptPayload(t, job.ID); taskType != worker.TaskAIStep || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("kept run after an AI step waited = %q, want the AI step alone", taskType)
	}
}

// A kept AI step is where the next run of the step goes on from, whatever
// the job reads as in between. It lasts until a run of the step finishes: in
// the queue, or from the job's button (Rest). A kept pre-translation is not
// an AI step's to drop: the job reads as waiting for it.
func TestIntegrationKeptAIStepLastsUntilTheStepIsDone(t *testing.T) {
	f := newRetryFixture(t)
	job, _ := f.job(t, "kept-ai.txt", worker.TaskPipeline)
	e := worker.NewEnqueuerForTest((&fakeQueue{}).enqueue, f.q, "q")
	ctx := context.Background()
	third := pipeline.Reviewed{TranslationID: 7, Position: 2}
	keep := func() {
		t.Helper()
		if err := e.AIStepNextDay(ctx, job.ID, f.tenant.ID, nil, third); err != nil {
			t.Fatal(err)
		}
	}
	done := func(tenantID int64) {
		t.Helper()
		if err := e.Rest(ctx, tenantID, job.ID, "ai-step complete", true); err != nil {
			t.Fatal(err)
		}
	}

	keep()
	testutil.Exec(t, f.pool, `UPDATE jobs SET status = 'in_progress', current_step = 'tm-apply complete' WHERE id = $1`, job.ID)
	if got, err := e.AIStepReviewed(ctx, job.ID, f.tenant.ID); err != nil || got != third {
		t.Fatalf("after another run of the job ended, the kept AI step goes on from %+v, %v; want %+v", got, err, third)
	}
	done(testutil.SeedTenant(t, f.q, "ElseCorp").ID)
	if got := f.getJob(t, job.ID); f.waitRows(t, job.ID) != 1 || got.CurrentStep != "tm-apply complete" {
		t.Fatalf("another organization ended the run: %d kept runs, job under %q", f.waitRows(t, job.ID), got.CurrentStep)
	}
	done(f.tenant.ID)
	if got, err := e.AIStepReviewed(ctx, job.ID, f.tenant.ID); err != nil || got != (pipeline.Reviewed{}) || f.waitRows(t, job.ID) != 0 {
		t.Fatalf("after the step was done: goes on from %+v, %v, with %d kept runs; want nothing kept", got, err, f.waitRows(t, job.ID))
	}
	if got := f.getJob(t, job.ID); got.Status != "in_progress" || got.CurrentStep != "ai-step complete" {
		t.Fatalf("job after the step was done = %q %q, want at rest", got.Status, got.CurrentStep)
	}

	// A run of the step in the queue that finishes drops it too.
	keep()
	h := worker.NewHandler(&aiStepPipeline{results: []pipeline.AIStepResult{{Mode: "comment", Total: 3}}, errs: []error{nil}}, f.q)
	task := pipelineTask(t, worker.TaskAIStep, worker.PipelinePayload{TenantID: f.tenant.ID, JobID: job.ID})
	if err := deliver(t, h.HandleAIStep, task, false, false); err != nil {
		t.Fatalf("the AI step run: %v", err)
	}
	if got := f.getJob(t, job.ID); f.waitRows(t, job.ID) != 0 || got.Status != "in_progress" {
		t.Fatalf("a finished AI step run left %d kept runs and the job %q %q", f.waitRows(t, job.ID), got.Status, got.CurrentStep)
	}

	if err := e.PipelineNextDay(ctx, job.FileID, "en", "de", job.ID, f.tenant.ID, pipeline.TranslatePhases{UseMT: true}, nil); err != nil {
		t.Fatal(err)
	}
	done(f.tenant.ID)
	if taskType, _ := f.keptPayload(t, job.ID); taskType != worker.TaskPipeline {
		t.Fatalf("kept run = %q, want the pre-translation still kept", taskType)
	}
	f.reads(t, job.ID, true)
}

// A run in the queue that finishes on a job with a kept run leaves the job
// reading as waiting: the kept run has not run. Without a kept run the job
// rests.
func TestIntegrationWorkerRunThatEndsLeavesAJobWithAKeptRunWaiting(t *testing.T) {
	f := newRetryFixture(t)
	filled := scriptedResult{outcome: pipeline.TranslateOutcome{TMExact: 4}}
	scored := pipeline.AIStepResult{Mode: "comment", Total: 3}
	for name, run := range map[string]struct {
		taskType string
		pipeline worker.PipelineService
	}{
		"Apply TM": {worker.TaskPipeline, &scriptedPipeline{results: []scriptedResult{filled, filled}}},
		"AI step":  {worker.TaskAIStep, &aiStepPipeline{results: []pipeline.AIStepResult{scored, scored}, errs: []error{nil, nil}}},
	} {
		t.Run(name, func(t *testing.T) {
			job := f.waitingJob(t, name+".txt")
			h := worker.NewHandler(run.pipeline, f.q)
			handle := h.HandlePipeline
			if run.taskType == worker.TaskAIStep {
				handle = h.HandleAIStep
			}
			task := pipelineTask(t, run.taskType, worker.PipelinePayload{
				FileID: job.FileID, SourceLanguage: "en", TargetLanguage: "de", TenantID: f.tenant.ID, JobID: job.ID,
				Phases: pipeline.TranslatePhases{UseTM: true},
			})
			for _, kept := range []bool{true, false} {
				if !kept {
					testutil.Exec(t, f.pool, `DELETE FROM job_waits WHERE job_id = $1`, job.ID)
				}
				testutil.Exec(t, f.pool, `UPDATE jobs SET status = 'queued', current_step = 'Queued for pre-translation' WHERE id = $1`, job.ID)
				if err := deliver(t, handle, task, true, false); err != nil {
					t.Fatalf("the run: %v", err)
				}
				f.reads(t, job.ID, kept)
			}
		})
	}
}

// reads checks what a job reads as after a run ended: waiting, or at rest.
func (f retryFixture) reads(t *testing.T, jobID int64, waiting bool) {
	t.Helper()
	got := f.getJob(t, jobID)
	isWaiting := waits(got)
	atRest := got.Status == "in_progress" && strings.HasSuffix(got.CurrentStep, "complete")
	if isWaiting != waiting || atRest == waiting || got.ErrorMessage != nil {
		t.Fatalf("job = %q %q (error %v), want waiting %v and no error", got.Status, got.CurrentStep, got.ErrorMessage, waiting)
	}
}
