package aisetup

import (
	"context"
	"errors"
	"fmt"

	"github.com/hibiken/asynq"

	"openloc/internal/logging"
)

// TaskSweep moves engines that wait for a key to the organization's own key.
const TaskSweep = "scheduler:ai-setup-sweep"

// NewSweepTask is the periodic sweep task.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// RegisterHandlers mounts the sweep on mux.
func (s *Service) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSweep, func(ctx context.Context, _ *asynq.Task) error { return s.Sweep(ctx) })
}

// Sweep runs KeyAdded for every organization whose engines run on the credit
// while a key of its own could. Engines whose own key was deleted stay stopped:
// which vendor runs them next is a person's choice. Saving a key or its deployments does the same at once; the sweep covers
// a vendor that did not answer then, and the keys that come another way. One
// organization's failure does not stop the others.
func (s *Service) Sweep(ctx context.Context) error {
	tenants, err := waitingTenants(ctx, s.q, nil)
	if err != nil {
		return fmt.Errorf("find engines that wait for a key: %w", err)
	}
	var errs []error
	for _, id := range tenants {
		err := s.KeyAdded(ctx, id)
		if errors.Is(err, ErrNoModel) {
			// Logged by pick; the next sweep asks the vendor again, and the
			// waiting gauge shows one that lasts.
			continue
		}
		if err != nil {
			logging.Error(ctx, err, "moving engines to the organization's key failed", "ai-setup-sweep-failed", logging.TenantID(id))
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}
