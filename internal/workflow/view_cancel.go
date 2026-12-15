package workflow

// view_cancel.go — cancelling a filtered view. The request (or the delete of
// a job or a file of the view) checks the view may be cancelled, marks it
// cancelling and queues the work; the worker puts every segment of the
// view's files back from the copy taken when the view was built, in batches,
// then removes the view. A cancelling view always ends removed: every
// refusal is the request's. A view whose files began to move on (done_at) is
// never cancelled.

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/projectevents"
)

const (
	taskViewCancel     = "filtered-view:cancel"
	taskViewDropCopies = "filtered-view:drop-copies"

	// viewCancelStale is how long a view may stay cancelling before the
	// sweep queues its cancel again (a queue that lost it, a worker that
	// gave up).
	viewCancelStale = 15 * time.Minute
)

// viewCopyBatch is how many translations one transaction of a cancel puts
// back, or how many copies of a done view one statement removes.
var viewCopyBatch int32 = 5000

var (
	errViewDone          = httputil.NewClientError("The view is done: its files have moved on to their next step, so it can no longer be cancelled.")
	errViewSegmentsSplit = httputil.NewClientError("A segment of these files was split or joined after the view began, so it can no longer be cancelled.")
	// errViewNotAdvancing stops a view's advance: the view left ready (a
	// cancel) or is gone.
	errViewNotAdvancing = errors.New("the view is no longer ready")
)

// CancelView cancels a view: it is marked cancelling at once and its tasks
// take no more work; in the background every segment of its files goes back
// to how it was when the view was built (the view's work is dropped, each
// change recorded in the segment's history), then the view, its created
// tasks and its rows go, and the initial tasks are normal tasks again with
// nobody on them. Refused once the view is done, even after a send back
// reopened its tasks, and when a segment of its files was split or joined
// since the view began. Returns the view as the request left it, cancelling.
// Manager-only, gated at the route.
func (s *Service) CancelView(ctx context.Context, tenantID, viewID int64, actor Actor) (View, error) {
	if _, err := s.viewOfTenant(ctx, tenantID, viewID); err != nil {
		return View{}, err
	}
	err := s.tx.InTx(ctx, func(q db.Querier) error {
		view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
		if err != nil {
			return err
		}
		if view.DoneAt.Valid {
			return errViewDone
		}
		return markCancelling(ctx, q, viewRef{view.ID, view.State, view.SegmentsChangedAt}, actor.UserID)
	})
	if err != nil {
		return View{}, err
	}
	v, err := s.GetView(ctx, tenantID, viewID, actor, ViewRead{})
	if err != nil {
		return View{}, err
	}
	_, err = s.QueueViewCancels(ctx, tenantID, []int64{viewID})
	return v, err
}

// markCancelling flips a locked view to cancelling, naming actorID (0:
// nobody) on its History line, once no segment of its files was split or
// joined while it was in progress (that segment has no copy to go back to).
// A view cancelling already is left as it is. Split and join mark the view
// under its lock, so none lands between this check and the flip.
func markCancelling(ctx context.Context, q db.Querier, v viewRef, actorID int64) error {
	if v.state == viewStateCancelling {
		return nil
	}
	if v.segmentsChanged.Valid {
		return errViewSegmentsSplit
	}
	var by *int64
	if actorID != 0 {
		by = &actorID
	}
	return q.SetTaskViewCancelling(ctx, db.SetTaskViewCancellingParams{ID: v.id, CancelledBy: by})
}

// MarkJobViewsCancelling marks, in the caller's transaction, every view not
// done that a task of the job is joined in as cancelling, and returns them,
// for the caller to queue their cancels once it commits (QueueDeleteCancels).
// A delete of the job runs it first, with the job locked, so no view keeps
// the other files joined. A view already done is left: its files have moved
// on and the delete takes the file out of it. A view that cannot be
// cancelled refuses the delete (errViewSegmentsSplit).
func MarkJobViewsCancelling(ctx context.Context, q db.Querier, tenantID, jobID int64) ([]int64, error) {
	views, err := q.LockJobTaskViewsInProgress(ctx, db.LockJobTaskViewsInProgressParams{TenantID: tenantID, JobID: jobID})
	if err != nil {
		return nil, fmt.Errorf("list the views to cancel: %w", err)
	}
	out := make([]viewRef, len(views))
	for i, v := range views {
		out[i] = viewRef{v.ID, v.State, v.SegmentsChangedAt}
	}
	return markEachCancelling(ctx, q, out, auth.UserIDFromContext(ctx))
}

// MarkFileViewsCancelling is MarkJobViewsCancelling for a delete of the
// file, with every job of the file locked.
func MarkFileViewsCancelling(ctx context.Context, q db.Querier, tenantID, fileID int64) ([]int64, error) {
	views, err := q.LockFileTaskViewsInProgress(ctx, db.LockFileTaskViewsInProgressParams{TenantID: tenantID, FileID: fileID})
	if err != nil {
		return nil, fmt.Errorf("list the views to cancel: %w", err)
	}
	out := make([]viewRef, len(views))
	for i, v := range views {
		out[i] = viewRef{v.ID, v.State, v.SegmentsChangedAt}
	}
	return markEachCancelling(ctx, q, out, auth.UserIDFromContext(ctx))
}

// viewRef is a locked view, as markCancelling reads it.
type viewRef struct {
	id              int64
	state           string
	segmentsChanged pgtype.Timestamptz
}

func markEachCancelling(ctx context.Context, q db.Querier, views []viewRef, actorID int64) ([]int64, error) {
	ids := make([]int64, 0, len(views))
	for _, v := range views {
		if err := markCancelling(ctx, q, v, actorID); err != nil {
			return nil, err
		}
		ids = append(ids, v.id)
	}
	return ids, nil
}

// queueOncePerView queues kind for each view, with no actor (the view
// stores who cancelled it), so one task per view is queued or running at a
// time: another is a duplicate, not an error. The lock ends by itself after
// viewCancelStale, so a task that used all its tries never blocks a later
// one; two runs at once are safe. Without a queue the work runs in place.
// Returns how many it queued.
func (s *Service) queueOncePerView(ctx context.Context, kind string, tenantID int64, viewIDs []int64) (int, error) {
	var errs []error
	queued := 0
	for _, id := range viewIDs {
		err := s.enqueueView(ctx, kind, tenantID, id, 0, asynq.Unique(viewCancelStale))
		switch {
		case err == nil:
			queued++
		case !errors.Is(err, asynq.ErrDuplicateTask):
			errs = append(errs, fmt.Errorf("queue %s of view %d: %w", kind, id, err))
		}
	}
	return queued, errors.Join(errs...)
}

// QueueViewCancels queues the cancel of each view, one per view. A view it
// could not queue stays cancelling for the sweep to queue again; the error
// is returned after the others are queued.
func (s *Service) QueueViewCancels(ctx context.Context, tenantID int64, viewIDs []int64) (int, error) {
	return s.queueOncePerView(ctx, taskViewCancel, tenantID, viewIDs)
}

// QueueDeleteCancels queues the cancels a delete marked once it committed.
// A cancel it could not queue is logged and stays cancelling for the sweep
// to queue again: the delete itself is done. A nil service (no worker wired)
// leaves them to the sweep.
func (s *Service) QueueDeleteCancels(ctx context.Context, tenantID int64, viewIDs []int64) {
	if s == nil || len(viewIDs) == 0 {
		return
	}
	if _, err := s.QueueViewCancels(ctx, tenantID, viewIDs); err != nil {
		logging.Warn(ctx, err, "view: queueing a cancel after a delete failed; the sweep queues it", "filtered-view-cancel-queue-failed", logging.TenantID(tenantID))
	}
}

// beforeCancelBatch runs before each batch of a cancel; tests start a second
// run there, or fail the batch.
var beforeCancelBatch = func(context.Context) error { return nil }

// errCopiesLeft fails a cancel whose last step still finds copies: the task
// is tried again and puts them back first.
var errCopiesLeft = errors.New("the view still has copies to put back")

// RunViewCancel is the cancel's background work, safe to run twice at once.
// Each batch locks the view, stops when it is no longer cancelling (gone),
// puts back and removes the copies after the last batch's key, and shows the
// run is alive. Once a batch finds no copy, the view goes under its lock, if
// no copy is left, and its History line is written, naming who cancelled it.
func (s *Service) RunViewCancel(ctx context.Context, tenantID, viewID int64) error {
	head, err := s.viewOfTenant(ctx, tenantID, viewID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	actor := head.CancelledBy
	var restored int32
	var after int64
	for {
		if err := beforeCancelBatch(ctx); err != nil {
			return err
		}
		var copies int32
		stop := false
		err := s.tx.InTx(ctx, func(q db.Querier) error {
			view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
			if errors.Is(err, pgx.ErrNoRows) || (err == nil && view.State != viewStateCancelling) {
				stop = true
				return nil
			}
			if err != nil {
				return err
			}
			r, err := q.RestoreTaskViewSnapshotBatch(ctx, db.RestoreTaskViewSnapshotBatchParams{ViewID: viewID, After: after, BatchSize: viewCopyBatch, ActorID: actor})
			if err != nil {
				return err
			}
			copies, restored, after = r.Copies, restored+r.Restored, max(after, r.LastID)
			return q.TouchTaskView(ctx, viewID)
		})
		if err != nil {
			return fmt.Errorf("put the segments back: %w", err)
		}
		if stop {
			return nil
		}
		if copies == 0 {
			break
		}
	}
	return s.tx.InTx(ctx, func(q db.Querier) error {
		view, err := q.LockTaskView(ctx, db.LockTaskViewParams{ID: viewID, TenantID: tenantID})
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil || view.State != viewStateCancelling {
			return err
		}
		left, err := q.CountTaskViewSnapshots(ctx, viewID)
		if err != nil {
			return fmt.Errorf("count copies: %w", err)
		}
		if left > 0 {
			return errCopiesLeft
		}
		members, err := q.ListTaskViewMembers(ctx, []int64{viewID})
		if err != nil {
			return fmt.Errorf("list view tasks: %w", err)
		}
		if err := q.DeleteTaskView(ctx, viewID); err != nil {
			return fmt.Errorf("delete view: %w", err)
		}
		// The event type is the API's name for a cancel.
		ev, err := viewEventBy(ctx, q, projectevents.Event{
			ProjectID: head.ProjectID, TenantID: tenantID, Type: projectevents.TypeFilteredViewCancelled,
			Details: map[string]any{"view_id": viewID, "files": len(members), "step": head.StepName, "segments_restored": restored},
		}, view.CancelledBy)
		if err != nil {
			return err
		}
		return projectevents.EmitInTx(ctx, q, ev)
	})
}

// DropViewCopies removes the copies of a done view in batches, after the
// last batch's key: no cancel reads them again. Each batch is its own
// statement, so a retry removes what is left. A view not done keeps them.
func (s *Service) DropViewCopies(ctx context.Context, tenantID, viewID int64) error {
	view, err := s.queries.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID})
	if errors.Is(err, pgx.ErrNoRows) || (err == nil && !view.DoneAt.Valid) {
		return nil
	}
	if err != nil {
		return err
	}
	var after int64
	for {
		r, err := s.queries.DeleteTaskViewSnapshotBatch(ctx, db.DeleteTaskViewSnapshotBatchParams{ViewID: viewID, After: after, BatchSize: viewCopyBatch})
		if err != nil {
			return fmt.Errorf("remove the view's copies: %w", err)
		}
		if r.Removed == 0 {
			return nil
		}
		after = r.LastID
	}
}

// requeueStaleWork queues again the cancel of every view cancelling with no
// batch for viewCancelStale, and the drop of the copies of every done view
// that still keeps some. One task per view: one still queued or running
// makes it a duplicate, which loses nothing.
func (s *Service) requeueStaleWork(ctx context.Context) error {
	stale, err := s.queries.ListStaleCancellingViews(ctx, pgtype.Timestamptz{Time: time.Now().Add(-viewCancelStale), Valid: true})
	if err != nil {
		return fmt.Errorf("list stale cancels: %w", err)
	}
	var errs []error
	for _, v := range stale {
		queued, err := s.QueueViewCancels(ctx, v.TenantID, []int64{v.ID})
		if err != nil {
			errs = append(errs, err)
		}
		if queued > 0 {
			logging.Warn(ctx, nil, "view: a cancel did not finish; queued again", "filtered-view-cancel-requeued", logging.TenantID(v.TenantID))
		}
	}
	done, err := s.queries.ListDoneViewsWithCopies(ctx)
	if err != nil {
		return errors.Join(append(errs, fmt.Errorf("list done views with copies: %w", err))...)
	}
	for _, v := range done {
		if _, err := s.queueOncePerView(ctx, taskViewDropCopies, v.TenantID, []int64{v.ID}); err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
