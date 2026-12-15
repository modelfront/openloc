package workflow

// view_jobs.go — the background work of a filtered view, on the worker's
// long-task queue: building a view (matching every segment of its tasks to
// the created tasks, then setting it ready and telling the linguists),
// moving its joined files on once every created task is completed (each
// file advances its step, all of them together, and a file whose workflow
// that finishes is closed), and cancelling it (view_cancel.go). Each is
// idempotent: a retry picks up what is left. Without a queue (tests, the
// seed) the work runs before the request returns. The work runs on an
// archived project too: it finishes what a person started before the
// archive.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/internal/projectevents"
)

// The states of a filtered view.
const (
	viewStateCreating   = "creating"
	viewStateReady      = "ready"
	viewStateFailed     = "failed"
	viewStateCancelling = "cancelling"
)

// The view's background tasks, and the scheduler's sweep of views whose
// build was lost.
const (
	taskViewBuild   = "filtered-view:build"
	taskViewAdvance = "filtered-view:advance"
	taskViewRecount = "filtered-view:recount"
	TaskViewSweep   = "scheduler:filtered-view-sweep"
)

// viewJobTimeout bounds one run; a view of hundreds of large files takes
// minutes.
const viewJobTimeout = time.Hour

// viewJobRetries is how often a failed run is tried again.
const viewJobRetries = 5

// buildFailedReason is what a manager reads when the build kept failing.
const buildFailedReason = "The view could not be created. Cancel it and create it again."

// viewBuildWindow is how long a build may take with all its tries; a view
// still being created after it will not be built, and the sweep fails it.
const viewBuildWindow = viewJobTimeout*(viewJobRetries+1) + time.Hour

// viewRecountWindow is how long after a view became ready the sweep counts
// its confirmed segments again: a machine write that began while the view
// was being created (a step start's bulk approve, an AI step) and committed
// after the build's count is counted by then.
const viewRecountWindow = viewBuildWindow

// viewRecountUnique keeps one recount of a view queued at a time: one sweep
// period.
const viewRecountUnique = 15 * time.Minute

// failViewTimeout bounds marking a view failed, which runs on a context of
// its own: the caller's may be cancelled already.
const failViewTimeout = 10 * time.Second

// ViewQueue is the slice of the worker's enqueuer the views need.
type ViewQueue interface {
	EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error
}

// JobCloser completes a job whose workflow has finished (job.Service).
type JobCloser interface {
	CloseFinishedJob(ctx context.Context, tenantID, userID, jobID int64) error
}

// WithViews gives the service the queue the views' background work goes to
// (nil runs it in place) and what closes the files a view finishes.
func (s *Service) WithViews(q ViewQueue, closer JobCloser) *Service {
	s.viewQueue, s.jobCloser = q, closer
	return s
}

// viewPayload names the view, its tenant (checked against the view) and the
// person whose action queued the work.
type viewPayload struct {
	ViewID   int64 `json:"view_id"`
	TenantID int64 `json:"tenant_id"`
	ActorID  int64 `json:"actor_id"`
}

// enqueueView queues kind for the view, or runs it in place without a queue.
func (s *Service) enqueueView(ctx context.Context, kind string, tenantID, viewID, actorID int64, opts ...asynq.Option) error {
	p := viewPayload{ViewID: viewID, TenantID: tenantID, ActorID: actorID}
	if s.viewQueue == nil {
		return s.runViewJob(ctx, kind, p)
	}
	body, err := json.Marshal(p)
	if err != nil {
		return err
	}
	return s.viewQueue.EnqueueLongTask(asynq.NewTask(kind, body), append([]asynq.Option{asynq.MaxRetry(viewJobRetries), asynq.Timeout(viewJobTimeout)}, opts...)...)
}

// RegisterViewHandlers wires the views' background tasks and their sweep
// onto the worker's mux.
func (s *Service) RegisterViewHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(taskViewBuild, s.handleViewJob)
	mux.HandleFunc(taskViewAdvance, s.handleViewJob)
	mux.HandleFunc(taskViewRecount, s.handleViewJob)
	mux.HandleFunc(taskViewCancel, s.handleViewJob)
	mux.HandleFunc(taskViewDropCopies, s.handleViewJob)
	mux.HandleFunc(TaskViewSweep, s.handleViewSweep)
}

// NewViewSweepTask is the task the scheduler queues. No payload.
func NewViewSweepTask() *asynq.Task { return asynq.NewTask(TaskViewSweep, nil) }

// handleViewSweep fails every view still being created after the build's
// whole retry window (a worker that died on the last try never reports),
// so its manager reads why and cancels it; queues again the cancel of every
// view cancelling for too long; and queues a recount of the confirmed
// segments of every view that became ready within viewRecountWindow, one
// task per view. Running it twice changes nothing more. A view it could not
// queue fails the sweep, after the others. A failed view has no copy to
// remove: the copy is taken in the build's transaction.
func (s *Service) handleViewSweep(ctx context.Context, _ *asynq.Task) error {
	failed, err := s.queries.FailStaleCreatingViews(ctx, db.FailStaleCreatingViewsParams{
		Reason: buildFailedReason, Before: pgtype.Timestamptz{Time: time.Now().Add(-viewBuildWindow), Valid: true},
	})
	if err != nil {
		return fmt.Errorf("fail stale views: %w", err)
	}
	for _, v := range failed {
		logging.Warn(ctx, nil, "view: the build never finished", "filtered-view-build-lost", logging.TenantID(v.TenantID))
	}
	var errs []error
	if err := s.requeueStaleWork(ctx); err != nil {
		errs = append(errs, err)
	}
	recent, err := s.queries.ListRecentReadyViews(ctx, pgtype.Timestamptz{Time: time.Now().Add(-viewRecountWindow), Valid: true})
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("list recently ready views: %w", err))...)
	}
	for _, v := range recent {
		// A recount already queued or running for the view makes this one a
		// duplicate, which loses nothing: that one counts the same rows.
		if err := s.enqueueView(ctx, taskViewRecount, v.TenantID, v.ID, 0, asynq.Unique(viewRecountUnique)); err != nil && !errors.Is(err, asynq.ErrDuplicateTask) {
			errs = append(errs, fmt.Errorf("queue recount of view %d: %w", v.ID, err))
		}
	}
	return errors.Join(errs...)
}

// RecountView counts a ready view's confirmed segments again, one joined
// task at a time (recountViewProgress). A joined task that fails fails the
// task, so asynq retries it and a failure for good is reported. A view not
// ready is left alone.
func (s *Service) RecountView(ctx context.Context, tenantID, viewID int64) error {
	view, err := s.queries.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID})
	if err != nil {
		return err
	}
	if view.State != viewStateReady {
		return nil
	}
	if failed := s.recountViewProgress(ctx, tenantID, viewID); failed > 0 {
		return fmt.Errorf("recount view %d: %d of its tasks failed", viewID, failed)
	}
	return nil
}

// handleViewJob runs one task. A payload without a view or tenant, or whose
// view is not the tenant's, is dropped without a retry. A build that fails
// on its last try leaves the view failed, for a manager to cancel.
func (s *Service) handleViewJob(ctx context.Context, t *asynq.Task) error {
	var p viewPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	if p.ViewID <= 0 || p.TenantID <= 0 {
		return fmt.Errorf("%w: view payload without view or tenant", asynq.SkipRetry)
	}
	err := s.runViewJob(ctx, t.Type(), p)
	if errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("%w: view %d is not the tenant's", asynq.SkipRetry, p.ViewID)
	}
	if err != nil && t.Type() == taskViewBuild && lastViewTry(ctx) {
		s.failView(ctx, p.TenantID, p.ViewID, buildFailedReason)
	}
	return err
}

// lastViewTry reports whether asynq will not run this task again.
var lastViewTry = func(ctx context.Context) bool {
	n, ok1 := asynq.GetRetryCount(ctx)
	max, ok2 := asynq.GetMaxRetry(ctx)
	return ok1 && ok2 && n >= max
}

func (s *Service) runViewJob(ctx context.Context, kind string, p viewPayload) error {
	// The work is the person's who queued it: events and notices name them.
	ctx = auth.WithClaims(ctx, &auth.Claims{TenantID: p.TenantID, UserID: p.ActorID})
	switch kind {
	case taskViewBuild:
		return s.BuildView(ctx, p.TenantID, p.ViewID, p.ActorID)
	case taskViewRecount:
		return s.RecountView(ctx, p.TenantID, p.ViewID)
	case taskViewAdvance:
		return s.AdvanceView(ctx, p.TenantID, p.ViewID, p.ActorID)
	case taskViewCancel:
		return s.RunViewCancel(ctx, p.TenantID, p.ViewID)
	case taskViewDropCopies:
		return s.DropViewCopies(ctx, p.TenantID, p.ViewID)
	}
	return fmt.Errorf("%w: unknown view task %q", asynq.SkipRetry, kind)
}

// buildRefusal is a view the data refuses (a filter that takes no segment):
// the view fails with the message, and the build is not tried again.
type buildRefusal struct{ message string }

func (e *buildRefusal) Error() string { return e.message }

// BuildView matches every segment of a creating view's tasks to its created
// tasks in one transaction, then sets it ready and tells each linguist how
// many tasks they got. A refused build leaves the view failed. Once the view
// is ready, its confirmed counts are counted again (a retry recounts too, and
// changes nothing else).
func (s *Service) BuildView(ctx context.Context, tenantID, viewID, actorID int64) error {
	var ids []int64
	held := map[int64]int{}
	built, ready := false, false
	err := s.tx.InTx(ctx, func(q db.Querier) error {
		view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
		if err != nil {
			return err
		}
		if view.State != viewStateCreating {
			ready = view.State == viewStateReady
			return nil
		}
		members, err := q.ListTaskViewMembers(ctx, []int64{viewID})
		if err != nil {
			return fmt.Errorf("list view tasks: %w", err)
		}
		for _, m := range members {
			ids = append(ids, m.TaskID)
		}
		tasks, err := q.ListTaskViewTasks(ctx, []int64{viewID})
		if err != nil {
			return fmt.Errorf("list created tasks: %w", err)
		}
		var filters []ViewFilter
		for _, t := range tasks {
			if t.Kind != ViewKindRest {
				filters = append(filters, ViewFilter{Kind: t.Kind, MinMatch: t.MinMatch, MaxMatch: t.MaxMatch})
			}
		}
		if err := storeViewRows(ctx, q, viewID, ids, filters); err != nil {
			return err
		}
		// What a cancel puts back: every segment as it is when the work starts.
		if err := q.InsertTaskViewSnapshot(ctx, viewID); err != nil {
			return fmt.Errorf("copy the translations: %w", err)
		}
		if err := q.SetTaskViewState(ctx, db.SetTaskViewStateParams{ID: viewID, State: viewStateReady}); err != nil {
			return fmt.Errorf("set view ready: %w", err)
		}
		for _, m := range members {
			if err := q.CountTaskViewMemberProgress(ctx, m.TaskID); err != nil {
				return fmt.Errorf("count confirmed segments: %w", err)
			}
		}
		// Who holds what now: the rest task is gone when nothing was left.
		after, err := q.ListTaskViewTasks(ctx, []int64{viewID})
		if err != nil {
			return fmt.Errorf("list created tasks: %w", err)
		}
		for _, t := range after {
			if t.AssignedTo != nil {
				held[*t.AssignedTo]++
			}
		}
		// The History line is written when the build turns the view ready:
		// only then are its tasks known (Not captured only when segments were
		// left for it). It names the manager who created the view.
		created, err := viewCreatedEvent(ctx, q, tenantID, view.ProjectID, viewID, actorID, len(ids), len(after))
		if err != nil {
			return err
		}
		if err := projectevents.EmitInTx(ctx, q, created); err != nil {
			return err
		}
		built = true
		return nil
	})
	var refused *buildRefusal
	if errors.As(err, &refused) {
		s.failView(ctx, tenantID, viewID, refused.message)
		return nil
	}
	if err != nil || !(built || ready) {
		return err
	}
	// The notices go out once, with the build; a retry only recounts.
	for u, n := range held {
		if u != actorID {
			s.NotifyViewAssigned(ctx, tenantID, u, ids, n)
		}
	}
	return s.RecountView(ctx, tenantID, viewID)
}

// beforeViewJobAdvance runs before each joined file of a view moves on;
// tests change the view there.
var beforeViewJobAdvance = func(context.Context) {}

// beforeMemberRecount runs before each joined task is recounted; tests make
// it fail.
var beforeMemberRecount = func(context.Context) error { return nil }

// recountViewProgress counts a ready view's confirmed segments again, one
// joined task at a time, so a write whose trigger ran before the view was
// ready and that committed after the last count is counted. Each joined
// task's counts are locked first, then written in the next statement: a
// trigger adding to them after the lock waits and adds to the new count,
// and writes to the other files never wait. A joined task that fails is
// logged and left to the next recount; it returns how many failed.
func (s *Service) recountViewProgress(ctx context.Context, tenantID, viewID int64) int {
	members, err := s.queries.ListTaskViewMembers(ctx, []int64{viewID})
	if err != nil {
		logging.Warn(ctx, err, "view: could not list the tasks to recount", "filtered-view-recount-failed", logging.TenantID(tenantID))
		return 1
	}
	failed := 0
	for _, m := range members {
		err := beforeMemberRecount(ctx)
		if err == nil {
			err = s.tx.InTx(ctx, func(q db.Querier) error {
				if err := q.LockTaskViewMemberProgress(ctx, m.TaskID); err != nil {
					return fmt.Errorf("lock confirmed counts: %w", err)
				}
				return q.CountTaskViewMemberProgress(ctx, m.TaskID)
			})
		}
		if err != nil {
			failed++
			logging.Warn(ctx, err, "view: recounting a task failed", "filtered-view-recount-failed",
				logging.TenantID(tenantID), logging.JobID(m.JobID))
		}
	}
	return failed
}

// failView marks a creating view failed with reason, for a manager to read
// and cancel, on a context of its own: the caller's may be cancelled (a
// timed-out try, a refused request). Best effort: a view that moved on is
// left as it is.
func (s *Service) failView(ctx context.Context, tenantID, viewID int64, reason string) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), failViewTimeout)
	defer cancel()
	err := s.tx.InTx(ctx, func(q db.Querier) error {
		view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
		if err != nil || view.State != viewStateCreating {
			return err
		}
		return q.SetTaskViewState(ctx, db.SetTaskViewStateParams{ID: viewID, State: viewStateFailed, FailureReason: &reason})
	})
	if err != nil {
		logging.Warn(ctx, err, "view: could not mark the view failed", "filtered-view-fail-failed")
	}
}

// AdvanceView moves a ready view's joined files on, together, once every
// task it created is completed: it completes each joined task in progress
// through the step's advance, and closes each file whose workflow has
// finished. Each advance marks the view done under the view's lock, so a
// cancel and the advance take turns: a cancel first stops every file, an
// advance first refuses the cancel. Once done, the files are closed and the
// view's copies go on a task of their own. A failure does not stop the
// others; they are reported together, and a retry picks up the files left.
// Sweeps of one view may overlap: the step's advance refuses a step that
// moved meanwhile, and closing a file takes the job's own lock, so each file
// moves on and closes once.
func (s *Service) AdvanceView(ctx context.Context, tenantID, viewID, actorID int64) error {
	view, err := s.queries.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID})
	if err != nil {
		return err
	}
	if view.State != viewStateReady {
		return nil
	}
	done, err := s.queries.ListTaskViewMembersDone(ctx, viewID)
	if err != nil {
		return fmt.Errorf("list finished tasks: %w", err)
	}
	var failed []error
	for _, d := range done {
		beforeViewJobAdvance(ctx)
		active, err := s.queries.GetActiveStepForJob(ctx, d.JobID)
		if errors.Is(err, pgx.ErrNoRows) || (err == nil && active.ID != d.TaskID) {
			continue // someone moved the job meanwhile
		}
		if err == nil {
			_, err = s.advanceJob(ctx, tenantID, d.JobID, active, &actorID, nil, false, nil, nil, false, viewID)
		}
		if errors.Is(err, errViewNotAdvancing) {
			return nil // cancelled meanwhile: no file moves on
		}
		if err != nil && !errors.Is(err, ErrStepChanged) {
			logging.Warn(ctx, err, "view: step advance failed", "filtered-view-advance-failed", logging.JobID(d.JobID))
			failed = append(failed, fmt.Errorf("job %d: %w", d.JobID, err))
		}
	}
	if s.jobCloser != nil {
		toClose, err := s.queries.ListTaskViewJobsToClose(ctx, viewID)
		if err != nil {
			return fmt.Errorf("list finished files: %w", err)
		}
		for _, jobID := range toClose {
			if err := s.jobCloser.CloseFinishedJob(ctx, tenantID, actorID, jobID); err != nil {
				logging.Warn(ctx, err, "view: closing a finished file failed", "filtered-view-close-failed", logging.JobID(jobID))
				failed = append(failed, fmt.Errorf("close job %d: %w", jobID, err))
			}
		}
	}
	// The copies go on their own task, after the files are closed, so a
	// close that keeps failing never keeps them; the sweep queues it again.
	if v, err := s.queries.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID}); err == nil && v.DoneAt.Valid {
		if _, err := s.queueOncePerView(ctx, taskViewDropCopies, tenantID, []int64{viewID}); err != nil {
			failed = append(failed, err)
		}
	} else if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		failed = append(failed, fmt.Errorf("read view: %w", err))
	}
	return errors.Join(failed...)
}

// viewCreatedEvent is the History line of a view's creation: its files, its
// tasks once built, and the manager who created it, by the id the queued
// build carries.
func viewCreatedEvent(ctx context.Context, q db.Querier, tenantID, projectID, viewID, actorID int64, files, tasks int) (projectevents.Event, error) {
	var by *int64
	if actorID != 0 {
		by = &actorID
	}
	return viewEventBy(ctx, q, projectevents.Event{
		ProjectID: projectID, TenantID: tenantID, Type: projectevents.TypeFilteredViewCreated,
		Details: map[string]any{"view_id": viewID, "files": files, "tasks": tasks},
	}, by)
}

// viewEventBy names on a History line of a view's background work the person
// whose action it finishes (nil: nobody).
func viewEventBy(ctx context.Context, q db.Querier, ev projectevents.Event, actorID *int64) (projectevents.Event, error) {
	if actorID == nil {
		return ev, nil
	}
	ev.ActorID = actorID
	// Internal: the id comes from the server's own stored view or queued
	// task, never a client; the lookup only snapshots the name History
	// shows. A user deleted since leaves the line without a name.
	u, err := q.GetUser(ctx, *actorID)
	switch {
	case err == nil:
		ev.ActorName = u.Email
	case !errors.Is(err, pgx.ErrNoRows):
		return projectevents.Event{}, fmt.Errorf("read who acted on the view: %w", err)
	}
	return ev, nil
}
