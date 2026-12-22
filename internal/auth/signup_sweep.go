package auth

import (
	"context"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgtype"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// TaskSignupSweep is the asynq task type of the sweep of sign-up codes.
// Producer: asynq.Scheduler in cmd/server/main.go. Consumer:
// SignupSweeper.HandleSweep. A waiting sign-up holds the address, name and
// password hash of someone who is not a user, so it goes once its code
// expires, whatever the sign-up traffic.
const TaskSignupSweep = "scheduler:signup-code-sweep"

func NewSignupSweepTask() *asynq.Task { return asynq.NewTask(TaskSignupSweep, nil) }

type signupSweepQuerier interface {
	DeleteExpiredSignupCodes(ctx context.Context) (int64, error)
	DeleteOldSignupCodeFailures(ctx context.Context, before pgtype.Timestamptz) (int64, error)
}

var _ signupSweepQuerier = (db.Querier)(nil)

// SignupSweeper deletes expired sign-ups and wrong codes older than the day
// the per-domain cap counts.
type SignupSweeper struct{ q signupSweepQuerier }

func NewSignupSweeper(q signupSweepQuerier) *SignupSweeper { return &SignupSweeper{q: q} }

func (s *SignupSweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSignupSweep, s.HandleSweep)
}

// HandleSweep is the asynq handler. A failure is returned so asynq retries.
func (s *SignupSweeper) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	codes, err := s.q.DeleteExpiredSignupCodes(ctx)
	if err != nil {
		logging.Warn(ctx, err, "sign-up code sweep failed", "signup-code-sweep-failed", logging.TaskType(TaskSignupSweep))
		return fmt.Errorf("delete expired sign-up codes: %w", err)
	}
	failures, err := s.q.DeleteOldSignupCodeFailures(ctx, pgtype.Timestamptz{Time: time.Now().Add(-24 * time.Hour), Valid: true})
	if err != nil {
		logging.Warn(ctx, err, "sign-up code sweep failed", "signup-code-sweep-failed", logging.TaskType(TaskSignupSweep))
		return fmt.Errorf("delete old sign-up code failures: %w", err)
	}
	logging.Info(ctx, "expired sign-up codes deleted", "signup-code-swept",
		logging.TaskType(TaskSignupSweep), logging.Count(int(codes+failures)))
	return nil
}
