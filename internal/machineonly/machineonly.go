// Package machineonly deletes machine-only projects once they are old. A
// project is machine-only when every step of its workflow is automated
// (pre-translation or AI), every job is completed, and no person worked in
// it: nobody edited, confirmed, locked, commented on or reopened anything,
// and its history holds only what starting it, the machine run, the
// analysis an upload asked for, a download of the original, a download of the
// translated MadCap Flare project and an export of the finished file write,
// and no content connector delivery of it waits or failed. A re-run, a person's job completion and an export of a bilingual
// or review file are a person's work. Such a project is deleted whole, with
// its files, 30 days after its last change, as a person's delete is. A
// project with a human step, or with any human work, is never deleted here.
// The server runs the sweep only when DELETE_MACHINE_ONLY_PROJECTS is on.
package machineonly

import (
	"context"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/projectevents"
)

const (
	// RetainFor is how long a machine-only project stays after its last
	// change.
	RetainFor = 30 * 24 * time.Hour

	// TaskSweep marks the old machine-only projects deleted.
	TaskSweep = "scheduler:machine-only-project-sweep"
)

// machineEvents are the history entries a machine-only project gets without a
// person working in it. Any other entry keeps the project, also one of a type
// added later: this is an allow-list. job.completed, job.exported and
// analysis.created pass only as the machine writes them (the query's
// parameters).
var machineEvents = []string{
	projectevents.TypeProjectCreated,
	projectevents.TypeProjectPublished,
	projectevents.TypeFileUploaded,
	projectevents.TypeJobPipelineCompleted,
	projectevents.TypeJobPipelineFailed,
	projectevents.TypeStepAutoCompleted,
	projectevents.TypeAutoCompleted,
	projectevents.TypeFileDownloaded,
	projectevents.TypeFlareDownloaded,
}

// NewSweepTask is the daily sweep task.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// Sweeper runs the sweep.
type Sweeper struct{ q db.Querier }

// New returns a Sweeper.
func New(q db.Querier) *Sweeper { return &Sweeper{q: q} }

// RegisterHandlers mounts the sweep on mux.
func (s *Sweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSweep, func(ctx context.Context, _ *asynq.Task) error { return s.Sweep(ctx, time.Now()) })
}

// Sweep marks deleted the machine-only projects with no change for RetainFor
// before now, one per statement, in id order. The projectdelete sweep then
// purges each, with its files. A run that stops leaves the marked ones
// marked; the next day's run goes on.
func (s *Sweeper) Sweep(ctx context.Context, now time.Time) error {
	before := pgtype.Timestamptz{Time: now.Add(-RetainFor), Valid: true}
	var after int64
	var deleted int
	for {
		res, err := s.q.MarkMachineOnlyProjectsDeleted(ctx, sweepParams(after, before))
		if err != nil {
			return fmt.Errorf("delete old machine-only projects: %w", err)
		}
		if res.LastID == 0 {
			break
		}
		deleted += int(res.Deleted)
		after = res.LastID
	}
	if deleted > 0 {
		logging.Info(ctx, "deleted old machine-only projects", "machine-only-projects-deleted", logging.Count(deleted))
	}
	return nil
}

// sweepParams are the parameters of the statement that looks at the first
// project with an id above after.
func sweepParams(after int64, before pgtype.Timestamptz) db.MarkMachineOnlyProjectsDeletedParams {
	return db.MarkMachineOnlyProjectsDeletedParams{
		AfterID: after, Before: before, MachineEvents: machineEvents,
		JobCompleted: projectevents.TypeJobCompleted, JobExported: projectevents.TypeJobExported,
		AnalysisCreated: projectevents.TypeAnalysisCreated,
	}
}
