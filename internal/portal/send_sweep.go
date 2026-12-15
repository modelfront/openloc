package portal

import (
	"context"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// TaskSendSweep is the asynq task type of the sweep of sends that never
// closed. Producer: asynq.Scheduler in cmd/server/main.go. Consumer:
// SendSweeper.HandleSweep.
const TaskSendSweep = "scheduler:portal-send-sweep"

// sendStaleAfter is how long a send may stay open before the sweep closes it.
// A send stores its files within one upload request, which takes minutes at
// most.
const sendStaleAfter = time.Hour

// NewSendSweepTask returns the task the scheduler enqueues. No payload.
func NewSendSweepTask() *asynq.Task { return asynq.NewTask(TaskSendSweep, nil) }

// SendSweeper closes the sends whose process died while they stored files. A
// send closes itself when it ends; one cut off by a restart or a crash would
// hold its request's notice for good.
type SendSweeper struct {
	q        db.Querier
	notifier *Notifier
}

// NewSendSweeper returns a SendSweeper that checks each request it frees with
// notifier.
func NewSendSweeper(q db.Querier, notifier *Notifier) *SendSweeper {
	return &SendSweeper{q: q, notifier: notifier}
}

// RegisterHandlers wires the sweep onto the shared asynq mux.
func (s *SendSweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSendSweep, s.HandleSweep)
}

// HandleSweep is the asynq handler. A failure is returned so asynq retries.
func (s *SendSweeper) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	freed, err := s.q.CloseStalePortalSends(ctx, pgtype.Timestamptz{Time: time.Now().Add(-sendStaleAfter), Valid: true})
	if err != nil {
		return fmt.Errorf("close stale portal sends: %w", err)
	}
	if len(freed) == 0 {
		return nil
	}
	logging.Warn(ctx, nil, "portal sends that never closed were closed", "portal-send-swept",
		logging.TaskType(TaskSendSweep), logging.Count(len(freed)))
	for _, p := range freed {
		s.notifier.ProjectSettled(ctx, p.TenantID, p.ID)
	}
	return nil
}
