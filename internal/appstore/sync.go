package appstore

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// syncTimeout bounds a sync: the Store call has its own 2 minutes, then the
// answer is saved.
const syncTimeout = 3 * time.Minute

// syncReportAge: a sync sends again a report built less than this ago, so
// syncs the Store asks for every minute count the organizations once an
// hour.
const syncReportAge = time.Hour

// Sync is Sync now, and the sync the Store asks for: the report at once,
// with the Store's answer saved in full also when the admin leaves the page.
// The daily emails stay with the daily task.
func (s *Service) Sync(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), syncTimeout)
	defer cancel()
	return s.heartbeat(ctx, syncReportAge)
}

// HandleSyncTask runs a sync the Store asked for, once, after any other
// such sync on any pod has ended: a failed one waits for the next knock or
// the daily report.
func (s *Service) HandleSyncTask(ctx context.Context, _ *asynq.Task) error {
	if err := s.syncAlone(ctx); err != nil {
		logging.Warn(ctx, err, "Store sync failed", "app-store-sync-failed", logging.TaskType(TaskSync))
	}
	return nil
}

// syncAlone is Sync under a Postgres lock on a connection of its own, which
// it closes at the end: closing ends the lock, also when the sync fails.
func (s *Service) syncAlone(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 2*syncTimeout)
	defer cancel()
	conn, err := s.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("sync lock connection: %w", err)
	}
	defer conn.Release()
	defer conn.Conn().Close(context.WithoutCancel(ctx)) //nolint:errcheck // closing ends the lock; a failed close drops the connection all the same
	if err := db.New(conn).LockAppStoreSync(ctx); err != nil {
		return fmt.Errorf("sync lock: %w", err)
	}
	return s.Sync(ctx)
}

// TaskQueue queues a background task; the worker's Enqueuer is one.
type TaskQueue interface {
	EnqueueTask(task *asynq.Task, opts ...asynq.Option) error
}

// SetTaskQueue lets the Store ask for a sync (RequestSync); pool holds the
// lock that runs one such sync at a time. Without it a request does nothing.
func (s *Service) SetTaskQueue(q TaskQueue, pool *pgxpool.Pool) { s.queue, s.pool = q, pool }

// syncSlots are the two syncs the Store's knocks may have queued at once:
// one that runs and one that waits for it (syncAlone). A knock takes the
// first free slot; with both taken it adds nothing, since the waiting sync
// has not started and sees the change.
var syncSlots = []string{"1", "2"}

// syncSlotLock is how long asynq keeps a slot taken at most, for a task
// lost with its pod: longer than a wait and a run (syncAlone).
const syncSlotLock = 10 * time.Minute

// RequestSync queues a sync, when the Store asks for it, in a free slot of
// syncSlots; a slot is free again once its sync ends. A server that is not
// connected queues nothing.
func (s *Service) RequestSync(ctx context.Context) error {
	if ok, err := s.maySync(ctx); !ok {
		return err
	}
	for _, slot := range syncSlots {
		err := s.queue.EnqueueTask(asynq.NewTask(TaskSync, []byte(slot)), asynq.Unique(syncSlotLock), asynq.MaxRetry(0))
		if !errors.Is(err, asynq.ErrDuplicateTask) {
			return err
		}
	}
	return nil
}

// requestPapersSync queues a sync for a sign-up that finds no papers: at
// most one per clock minute for the whole server, since anyone may open
// the sign-up page. The task's id names the minute, and a finished task
// keeps it for a minute.
func (s *Service) requestPapersSync(ctx context.Context, now time.Time) error {
	if ok, err := s.maySync(ctx); !ok {
		return err
	}
	err := s.queue.EnqueueTask(asynq.NewTask(TaskSync, nil), asynq.TaskID(fmt.Sprintf("app-store-papers-sync:%d", now.Unix()/60)),
		asynq.MaxRetry(0), asynq.Retention(time.Minute))
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	return err
}

// maySync reports whether a sync may be queued: the server has a queue and
// is connected.
func (s *Service) maySync(ctx context.Context) (bool, error) {
	if s.queue == nil {
		return false, nil
	}
	_, err := s.credentials(ctx)
	if errors.Is(err, errNotConnected) {
		return false, nil
	}
	return err == nil, err
}

// reportCache is the last report built, for one company and admin email.
// One report is built at a time.
type reportCache struct {
	mu                  sync.Mutex
	at                  time.Time
	company, adminEmail string
	report              storeapi.Report
}

// get returns the kept report when it was built less than reuse before now,
// on now's report day, for the same company and email; else it builds one
// and keeps it.
func (c *reportCache) get(company, adminEmail string, now time.Time, reuse time.Duration,
	build func() (storeapi.Report, error)) (storeapi.Report, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if reuse > 0 && company == c.company && adminEmail == c.adminEmail && now.Sub(c.at) < reuse &&
		reportDay(c.at).Equal(reportDay(now)) {
		return c.report, nil
	}
	r, err := build()
	if err != nil {
		return storeapi.Report{}, err
	}
	c.at, c.company, c.adminEmail, c.report = now, company, adminEmail, r
	return r, nil
}
