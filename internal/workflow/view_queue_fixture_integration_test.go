package workflow_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/hibiken/asynq"

	"openloc/internal/job"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/portal"
	"openloc/internal/testutil/apptest"
	"openloc/internal/workflow"
)

// viewQueueStub keeps the views' background tasks instead of running them,
// so a test sees the creating state and runs each task when it chooses.
// With refuse set, it refuses every task, as a queue that is down. A task
// queued with asynq.Unique holds a lock on its type and payload, as asynq
// does: another is refused while the first is queued or running; a run that
// succeeds ends the lock, a failed one keeps it until expireLocks.
type viewQueueStub struct {
	tasks  []*asynq.Task
	locks  map[string]bool
	refuse bool
}

func (q *viewQueueStub) EnqueuePipeline(int64, string, string, int64, int64, pipeline.TranslatePhases, *int64) error {
	return nil
}
func (q *viewQueueStub) EnqueueAnalysis(int64, int64) error { return nil }
func (q *viewQueueStub) EnqueueLongTask(t *asynq.Task, opts ...asynq.Option) error {
	if q.refuse {
		return errors.New("queue down")
	}
	for _, o := range opts {
		if o.Type() == asynq.UniqueOpt {
			key := uniqueKey(t)
			if q.locks[key] {
				return asynq.ErrDuplicateTask
			}
			if q.locks == nil {
				q.locks = map[string]bool{}
			}
			q.locks[key] = true
		}
	}
	q.tasks = append(q.tasks, t)
	return nil
}

func uniqueKey(t *asynq.Task) string { return t.Type() + "|" + string(t.Payload()) }

// expireLocks ends every Unique lock, as their time running out does.
func (q *viewQueueStub) expireLocks() { q.locks = nil }

// count is how many queued tasks are of kind.
func (q *viewQueueStub) count(kind string) int {
	n := 0
	for _, t := range q.tasks {
		if t.Type() == kind {
			n++
		}
	}
	return n
}

// queuedFixture is a viewFixture whose router queues the views' work, and
// the worker side that runs it: the same handlers the worker registers, with
// a job service to close finished files.
type queuedFixture struct {
	viewFixture
	queue *viewQueueStub
	mux   *asynq.ServeMux
	// sweeper is the worker side whose own work goes to queue, so a test
	// sees what a sweep queues.
	sweeper *asynq.ServeMux
	// notices holds what the worker's portal notifier sent.
	notices *[]notification.Event
	// events holds the worker's workflow notifications.
	events *eventLog
}

// eventLog records notifications; sweeps may run at the same time.
type eventLog struct {
	mu   sync.Mutex
	list []notification.Event
}

func (l *eventLog) add(_ context.Context, e notification.Event) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.list = append(l.list, e)
}

// to counts the notifications a user got.
func (l *eventLog) to(userID int64) int {
	l.mu.Lock()
	defer l.mu.Unlock()
	n := 0
	for _, e := range l.list {
		if e.RecipientID == userID {
			n++
		}
	}
	return n
}

func newQueuedFixture(t *testing.T, prefix string) queuedFixture {
	t.Helper()
	f := newViewFixture(t, prefix)
	queue := &viewQueueStub{}
	f.router = apptest.NewTestRouterWithEnqueuer(f.pool, queue)
	pipelineSvc := pipeline.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), nil)
	var notices []notification.Event
	settled := portal.NewNotifier(f.q, func(_ context.Context, e notification.Event) error {
		notices = append(notices, e)
		return nil
	})
	events := &eventLog{}
	closer := job.NewViewCloser(f.q, f.pool, pipelineSvc, settled)
	svc := workflow.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), events.add).WithViews(nil, closer)
	mux := asynq.NewServeMux()
	svc.RegisterViewHandlers(mux)
	queuing := workflow.NewService(f.q, pipeline.NewPgxTxRunner(f.pool), events.add).WithViews(queue, closer)
	sweeper := asynq.NewServeMux()
	queuing.RegisterViewHandlers(sweeper)
	return queuedFixture{viewFixture: f, queue: queue, mux: mux, sweeper: sweeper, notices: &notices, events: events}
}

// run runs the queued tasks, oldest first, and returns the first error.
func (f queuedFixture) run(t *testing.T) error {
	t.Helper()
	var first error
	tasks := f.queue.tasks
	f.queue.tasks = nil
	for _, task := range tasks {
		err := f.mux.ProcessTask(context.Background(), task)
		if err == nil {
			delete(f.queue.locks, uniqueKey(task))
		} else if first == nil {
			first = err
		}
	}
	return first
}

func (f queuedFixture) state(t *testing.T, viewID int64) string {
	t.Helper()
	var s string
	if err := f.pool.QueryRow(context.Background(), `SELECT state FROM task_views WHERE id = $1`, viewID).Scan(&s); err != nil {
		t.Fatal(err)
	}
	return s
}
