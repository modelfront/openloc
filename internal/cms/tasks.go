package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// Task types.
const (
	TaskSync    = "cms:sync"
	TaskDeliver = "cms:deliver"
	TaskSweep   = "scheduler:cms-sweep"
)

const (
	syncTimeout          = time.Hour
	deliverTimeout       = 30 * time.Minute
	maxConnectionsPerRun = 200
	// staleAfter outlasts syncTimeout and deliverTimeout: a sync claim or a
	// run older than this was cut off (a timeout, a restart).
	staleAfter = syncTimeout + 15*time.Minute
)

type syncPayload struct {
	TenantID     int64  `json:"tenant_id"`
	ConnectionID int64  `json:"connection_id"`
	TriggeredBy  *int64 `json:"triggered_by,omitempty"`
}

type deliverPayload struct {
	TenantID       int64  `json:"tenant_id"`
	ProjectID      int64  `json:"project_id"`
	TargetLanguage string `json:"target_language"`
}

// ErrSyncQueued means a sync of the connection is already running.
var ErrSyncQueued = errors.New("a sync of this connection is already running")

// enqueueSync queues one sync of a connection. Two queued syncs of one
// connection never run at once: Sync claims the connection first. A failed
// sync is recorded as a run, not retried: the next scheduled one tries again.
func enqueueSync(q TaskEnqueuer, tenantID, connID int64, triggeredBy *int64) error {
	body, err := json.Marshal(syncPayload{TenantID: tenantID, ConnectionID: connID, TriggeredBy: triggeredBy})
	if err != nil {
		return err
	}
	err = q.EnqueueLongTask(asynq.NewTask(TaskSync, body),
		asynq.Unique(time.Minute), asynq.MaxRetry(0), asynq.Timeout(syncTimeout))
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// enqueueDeliver queues the push of one project and language on the
// connector queue. Retries are kept in cms_deliveries, and the delivery
// leases its rows, so the task itself is not retried and a duplicate finds
// nothing to push. Unique for as long as the group stays marked queued.
func enqueueDeliver(q TaskEnqueuer, tenantID, projectID int64, lang string) error {
	body, err := json.Marshal(deliverPayload{TenantID: tenantID, ProjectID: projectID, TargetLanguage: lang})
	if err != nil {
		return err
	}
	err = q.EnqueueConnectorTask(asynq.NewTask(TaskDeliver, body),
		asynq.Unique(queuedFor), asynq.MaxRetry(0), asynq.Timeout(deliverTimeout))
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// RequestSync starts a sync a user asked for: queued when there is a queue,
// otherwise run now. A connection already syncing answers ErrSyncQueued.
// all is Sync all files again: every item of the connection is marked to be
// taken in again, so this sync and the ones after it take in every item, also
// past one sync's cap and when the queued sync is dropped.
func (s *Service) RequestSync(ctx context.Context, tenantID, connID, userID int64, all bool) error {
	c, err := s.Get(ctx, tenantID, connID)
	if err != nil {
		return err
	}
	if syncing(c) {
		return ErrSyncQueued
	}
	if all {
		if err := s.q.MarkCMSItemsForResync(ctx, db.MarkCMSItemsForResyncParams{TenantID: tenantID, ConnectionID: connID}); err != nil {
			return fmt.Errorf("mark items for resync: %w", err)
		}
	}
	if s.queue != nil {
		return enqueueSync(s.queue, tenantID, connID, &userID)
	}
	_, err = s.Sync(ctx, tenantID, connID, &userID)
	return err
}

// syncing reports whether a sync holds the connection's claim.
func syncing(c db.CmsConnection) bool {
	return c.SyncStartedAt.Valid && time.Since(c.SyncStartedAt.Time) < staleAfter
}

// NewSweepTask returns the task the scheduler enqueues. No payload.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// RegisterHandlers wires sync, delivery and the sweep onto the asynq mux.
func (s *Service) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSync, s.handleSync)
	mux.HandleFunc(TaskDeliver, s.handleDeliver)
	mux.HandleFunc(TaskSweep, s.handleSweep)
	mux.HandleFunc(TaskSignInKeepAlive, func(ctx context.Context, _ *asynq.Task) error { return s.KeepSignInsAlive(ctx) })
}

func (s *Service) handleSync(ctx context.Context, t *asynq.Task) error {
	var p syncPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	_, err := s.Sync(ctx, p.TenantID, p.ConnectionID, p.TriggeredBy)
	if errors.Is(err, ErrNotFound) || errors.Is(err, ErrSyncQueued) {
		return nil // removed while queued, or another sync is running
	}
	return err
}

func (s *Service) handleDeliver(ctx context.Context, t *asynq.Task) error {
	var p deliverPayload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return s.Deliver(ctx, p.TenantID, p.ProjectID, p.TargetLanguage)
}

// handleSweep starts the due scheduled syncs and the due deliveries.
func (s *Service) handleSweep(ctx context.Context, _ *asynq.Task) error {
	return s.Sweep(ctx)
}

// Sweep fails the runs a timeout or a restart cut off, claims the
// connections due for a scheduled sync and starts them, then sweeps
// deliveries.
func (s *Service) Sweep(ctx context.Context) error {
	if _, err := s.q.FailStaleCMSRuns(ctx, db.FailStaleCMSRunsParams{
		StaleMinutes: int32(staleAfter / time.Minute), Error: "The run was cut off before it finished. It is tried again later.",
	}); err != nil {
		return fmt.Errorf("fail stale runs: %w", err)
	}
	due, err := s.q.ClaimDueCMSConnections(ctx, maxConnectionsPerRun)
	if err != nil {
		return fmt.Errorf("claim due connections: %w", err)
	}
	for _, c := range due {
		if s.queue != nil {
			err = enqueueSync(s.queue, c.TenantID, c.ID, nil)
		} else if _, err = s.Sync(ctx, c.TenantID, c.ID, nil); errors.Is(err, ErrSyncQueued) {
			err = nil
		}
		if err != nil {
			logging.Error(ctx, err, "scheduled content connector sync failed to start", "cms-sync-start-failed",
				logging.TenantID(c.TenantID))
		}
	}
	return s.SweepDeliveries(ctx)
}
