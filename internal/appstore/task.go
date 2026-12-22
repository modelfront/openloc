package appstore

import (
	"context"
	"errors"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
)

// TaskHeartbeat is the daily report. Producer: the asynq scheduler in
// cmd/server/main.go. Consumer: HandleHeartbeat.
const TaskHeartbeat = "scheduler:app-store-heartbeat"

// NewHeartbeatTask returns the task the scheduler enqueues daily.
func NewHeartbeatTask() *asynq.Task {
	return asynq.NewTask(TaskHeartbeat, nil)
}

// TaskSync is a sync the Store asks for, or that an organization delete
// starts. Producer: RequestSync. Consumer: HandleSyncTask.
const TaskSync = "app-store:sync"

// RegisterHandlers wires the heartbeat, the asked-for sync and the sign-up
// retry onto the shared asynq mux.
func (s *Service) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskHeartbeat, s.HandleHeartbeat)
	mux.HandleFunc(TaskSync, s.HandleSyncTask)
	mux.HandleFunc(TaskRetrySignups, s.HandleRetrySignups)
}

// HandleHeartbeat sends the report, reads the version of the Store Terms
// once it went through, then runs the daily pass over the organizations of a
// server we host and share. A failure is returned so
// asynq retries for some hours; the key lasts 7 days, so a missed day changes
// nothing, and the pass sends each email and closes each organization once.
func (s *Service) HandleHeartbeat(ctx context.Context, _ *asynq.Task) error {
	err := s.Heartbeat(ctx)
	if err != nil {
		logging.Warn(ctx, err, "Store report failed", "app-store-report-failed", logging.TaskType(TaskHeartbeat))
	} else if terr := s.RefreshStoreTerms(ctx); terr != nil {
		// The version stays as it was and the next day's report reads again;
		// a version that stays old hides the banner, so someone looks.
		const message, event = "Store Terms version not read", "app-store-terms-version-failed"
		logging.Error(ctx, terr, message, event, logging.TaskType(TaskHeartbeat))
		errtrack.Capture(ctx, terr, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "appstore", Event: event,
		})
	}
	if perr := s.SharedPass(ctx, time.Now()); perr != nil {
		logging.Warn(ctx, perr, "shared-hosting organization pass failed", "shared-org-pass-failed", logging.TaskType(TaskHeartbeat))
		err = errors.Join(err, perr)
	}
	return err
}
