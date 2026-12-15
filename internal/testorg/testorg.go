// Package testorg deletes what a test organization holds once it is old: its
// projects, with their files, 60 days after their last change. Its
// workflows, settings and integrations stay. The organization itself and
// who may enter it are in internal/auth (testorg.go).
package testorg

import (
	"context"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

const (
	// RetainFor is how long a project of a test organization stays after its
	// last change.
	RetainFor = 60 * 24 * time.Hour

	// TaskSweep marks the old projects of test organizations deleted.
	TaskSweep = "scheduler:test-org-sweep"

	// sweepBatch bounds one statement of the sweep; it loops until done.
	sweepBatch = 500
)

// NewSweepTask is the daily sweep task.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// Sweeper runs the sweep.
type Sweeper struct {
	q     db.Querier
	batch int32
}

// New returns a Sweeper.
func New(q db.Querier) *Sweeper { return &Sweeper{q: q, batch: sweepBatch} }

// RegisterHandlers mounts the sweep on mux.
func (s *Sweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSweep, func(ctx context.Context, _ *asynq.Task) error { return s.Sweep(ctx, time.Now()) })
}

// Sweep marks deleted the projects of test organizations with no change for
// RetainFor before now. They are deleted as a person's delete is: the
// projectdelete sweep purges each, with its files.
func (s *Sweeper) Sweep(ctx context.Context, now time.Time) error {
	before := pgtype.Timestamptz{Time: now.Add(-RetainFor), Valid: true}
	var deleted int64
	for {
		n, err := s.q.MarkStaleTestProjectsDeleted(ctx, db.MarkStaleTestProjectsDeletedParams{Before: before, RowLimit: s.batch})
		if err != nil {
			return fmt.Errorf("delete old test projects: %w", err)
		}
		deleted += n
		if n < int64(s.batch) {
			break
		}
	}
	if deleted > 0 {
		logging.Info(ctx, "deleted old projects of test organizations", "test-org-projects-deleted", logging.Count(int(deleted)))
	}
	return nil
}
