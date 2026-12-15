package worker_test

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/worker"
)

// The sweep queues nothing for a job whose kept run cannot start. A job that
// runs right now is left as it is and keeps its kept run. A waiting job
// whose project was archived or deleted loses its kept run and reads as
// stopped, so a person can start it again. A job in any other state is left
// as it is and loses its kept run.
func TestIntegrationWaitSweepLeavesAJobWhoseKeptRunCannotStart(t *testing.T) {
	f := newRetryFixture(t)
	const ofJob = `(SELECT project_id FROM files WHERE id = (SELECT file_id FROM jobs WHERE id = $1))`
	stopped := func(j db.Job) bool { return j.Status == "stopped" && strings.HasPrefix(j.CurrentStep, "Stopped") }
	for _, tc := range []struct {
		name, change string
		kept         int64
		check        func(db.Job) bool
	}{
		{"completed", `UPDATE jobs SET status = 'completed', current_step = 'Pipeline complete' WHERE id = $1`, 0,
			func(j db.Job) bool { return j.Status == "completed" && j.CurrentStep == "Pipeline complete" }},
		{"failed", `UPDATE jobs SET status = 'failed', current_step = 'MT: 3 / 9' WHERE id = $1`, 0,
			func(j db.Job) bool { return j.Status == "failed" && j.CurrentStep == "MT: 3 / 9" }},
		{"stopped by a person", `UPDATE jobs SET status = 'stopped', current_step = 'Stopped by a person' WHERE id = $1`, 0,
			func(j db.Job) bool { return j.Status == "stopped" && j.CurrentStep == "Stopped by a person" }},
		{"at rest", `UPDATE jobs SET status = 'in_progress', current_step = 'tm-apply complete' WHERE id = $1`, 0,
			func(j db.Job) bool { return j.Status == "in_progress" && j.CurrentStep == "tm-apply complete" }},
		{"running", `UPDATE jobs SET status = 'in_progress', current_step = 'Applying MT' WHERE id = $1`, 1,
			func(j db.Job) bool { return j.Status == "in_progress" && j.CurrentStep == "Applying MT" }},
		{"archived", `UPDATE projects SET archived_at = now() WHERE id = ` + ofJob, 0, stopped},
		{"deleted", `UPDATE projects SET deleted_at = now() WHERE id = ` + ofJob, 0, stopped},
	} {
		t.Run(tc.name, func(t *testing.T) {
			job := f.waitingJob(t, tc.name+".txt")
			t.Cleanup(func() {
				testutil.Exec(t, f.pool, `UPDATE projects SET archived_at = NULL, deleted_at = NULL WHERE id = `+ofJob, job.ID)
			})
			testutil.Exec(t, f.pool, tc.change, job.ID)
			queue := &fakeQueue{}
			sweep(t, f.sweeper(queue, planRoom{}))
			if len(queue.tasks) != 0 || f.waitRows(t, job.ID) != tc.kept {
				t.Fatalf("%d tasks queued and %d kept runs, want no task and %d kept", len(queue.tasks), f.waitRows(t, job.ID), tc.kept)
			}
			if got := f.getJob(t, job.ID); !tc.check(got) {
				t.Fatalf("job = %q %q", got.Status, got.CurrentStep)
			}
		})
	}
}

// When the queue refuses the run, the job goes on waiting with its run kept,
// and the next sweep tries again. A task the queue already holds for this
// wait counts as queued.
func TestIntegrationWaitSweepKeepsTheWaitWhenTheQueueRefuses(t *testing.T) {
	f := newRetryFixture(t)
	job := f.waitingJob(t, "refused.txt")
	queue := &fakeQueue{err: errors.New("redis down")}
	s := f.sweeper(queue, planRoom{})
	if err := s.HandleSweep(context.Background(), worker.NewWaitSweepTask()); err == nil {
		t.Fatal("a sweep whose queue refused returned no error")
	}
	if got := f.getJob(t, job.ID); !waits(got) || f.waitRows(t, job.ID) != 1 {
		t.Fatalf("job = %q %q with %d kept runs, want it still waiting with its run", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
	queue.err = asynq.ErrTaskIDConflict
	sweep(t, s)
	if got := f.getJob(t, job.ID); got.Status != "queued" || f.waitRows(t, job.ID) != 0 {
		t.Fatalf("job = %q %q with %d kept runs, want queued and none", got.Status, got.CurrentStep, f.waitRows(t, job.ID))
	}
}

// Each organization's plan decides for its own jobs: one with room has its
// waiting job queued, one without keeps waiting.
func TestIntegrationWaitSweepAsksEachOrganizationsPlan(t *testing.T) {
	f := newRetryFixture(t)
	other := f
	other.tenant = testutil.SeedTenant(t, f.q, "NoRoomCorp")
	other.project = testutil.SeedProject(t, f.q, other.tenant.ID, "No Room", "en", []string{"de"})
	has, hasNot := f.waitingJob(t, "room.txt"), other.waitingJob(t, "no-room.txt")

	queue := &fakeQueue{}
	sweep(t, f.sweeper(queue, planRoom{f.tenant.ID: true, other.tenant.ID: false}))
	if len(queue.tasks) != 1 || queue.payload(t, 0).JobID != has.ID || queue.payload(t, 0).TenantID != f.tenant.ID {
		t.Fatalf("tasks queued = %d, want only the job of the organization with room", len(queue.tasks))
	}
	if got := f.getJob(t, hasNot.ID); !waits(got) || f.waitRows(t, hasNot.ID) != 1 {
		t.Fatalf("the other organization's job = %q %q, want it still waiting", got.Status, got.CurrentStep)
	}
}

// One sweep starts at most a batch of an organization's waiting jobs, the
// longest wait first; the rest stay for the next sweep.
func TestIntegrationWaitSweepStartsABatch(t *testing.T) {
	f := newRetryFixture(t)
	e := worker.NewEnqueuerForTest((&fakeQueue{}).enqueue, f.q, "q")
	var last db.Job
	for i := range worker.WaitSweepBatch + 1 {
		last, _ = f.job(t, fmt.Sprintf("batch-%d.txt", i), worker.TaskPipeline)
		if err := e.PipelineNextDay(context.Background(), last.FileID, "en", "de", last.ID, f.tenant.ID, mtOnly, nil); err != nil {
			t.Fatal(err)
		}
	}
	queue := &fakeQueue{}
	sweep(t, f.sweeper(queue, planRoom{}))
	if len(queue.tasks) != worker.WaitSweepBatch {
		t.Fatalf("tasks queued = %d, want %d", len(queue.tasks), worker.WaitSweepBatch)
	}
	if got := f.getJob(t, last.ID); !waits(got) {
		t.Fatalf("the job that waited last = %q %q, want it still waiting", got.Status, got.CurrentStep)
	}
}
