package appstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"

	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/storeterms"
)

// TaskRetrySignups asks the Store again for the trials that sign-ups could
// not ask for. Producer: the asynq scheduler in cmd/server/main.go. Consumer:
// HandleRetrySignups.
const TaskRetrySignups = "scheduler:app-store-retry-signups"

// NewRetrySignupsTask returns the task the scheduler enqueues.
func NewRetrySignupsTask() *asynq.Task {
	return asynq.NewTask(TaskRetrySignups, nil)
}

// retrySignupsBatch bounds one retry; the next one takes the rest.
const retrySignupsBatch = 100

// retrySignupTimeout bounds each Store call of a retry.
const retrySignupTimeout = 10 * time.Second

// HandleRetrySignups runs RetrySignups. A failure is logged, not returned:
// the next scheduled run tries again.
func (s *Service) HandleRetrySignups(ctx context.Context, _ *asynq.Task) error {
	if err := s.RetrySignups(ctx); err != nil {
		logging.Warn(ctx, err, "trial sign-up retry failed", "app-store-signup-retry-failed", logging.TaskType(TaskRetrySignups))
	}
	return nil
}

// RetrySignups finishes the sign-ups that asked for their trial and got no
// answer from the Store, or got one but were not approved (ListSignupsToRetry
// says which, and for how long). It never asks for a trial that waits for its
// owner's click. It asks the Store
// again with the creator's tick, as the sign-up did; a started trial
// approves the organization and emails its owners and admins, a refusal is
// saved and keeps it waiting with the Store's message. An organization whose
// trial already started is approved without asking again. It goes on after
// a failed organization and returns every failure.
func (s *Service) RetrySignups(ctx context.Context) error {
	return s.retrySignups(ctx, retrySignupsBatch)
}

// retrySignups is RetrySignups for at most max organizations.
func (s *Service) retrySignups(ctx context.Context, max int32) error {
	rows, err := s.q.ListSignupsToRetry(ctx, max)
	if err != nil {
		return fmt.Errorf("list sign-ups to retry: %w", err)
	}
	var errs []error
	for _, r := range rows {
		started := r.Started
		if !started {
			papers, err := storeterms.AcceptedPapers(r.Papers, r.AcceptedAt.Time)
			if err != nil {
				errs = append(errs, fmt.Errorf("organization %d: %w", r.ID, err))
				continue
			}
			callCtx, cancel := context.WithTimeout(ctx, retrySignupTimeout)
			out, err := s.SignUpOrganization(callCtx, r.ID, ptr.Deref(r.Domain), r.Name, papers)
			cancel()
			if err != nil {
				errs = append(errs, fmt.Errorf("organization %d: %w", r.ID, err))
				continue
			}
			started = out.Started
		}
		if !started {
			continue
		}
		n, err := s.q.ApproveWaitingSharedTenant(ctx, r.ID)
		if err != nil {
			errs = append(errs, fmt.Errorf("approve organization %d: %w", r.ID, err))
			continue
		}
		logging.Info(ctx, "trial started on retry; organization approved", "app-store-signup-retried", logging.TenantID(r.ID))
		if n == 1 && s.mail != nil {
			if err := s.mailAdmins(ctx, r.ID, approvedEmail(s.cfg.BaseURL, r.Name)); err != nil {
				logging.Warn(ctx, err, "approved email not sent", "app-store-signup-retry-email-failed", logging.TenantID(r.ID))
				errtrack.Capture(ctx, err, errtrack.CaptureOptions{Class: errtrack.ClassEmailSendFailed,
					Message: "approved email of a retried sign-up not sent", Subsystem: "worker", Event: "signup-retry"})
			}
		}
	}
	return errors.Join(errs...)
}
