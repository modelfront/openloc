package aisetup

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"github.com/hibiken/asynq"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// TaskSweep moves engines that wait for a key to the organization's own key,
// and makes the setups still owed.
const TaskSweep = "scheduler:ai-setup-sweep"

// NewSweepTask is the periodic sweep task.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// RegisterHandlers mounts the sweep on mux.
func (s *Service) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskSweep, func(ctx context.Context, _ *asynq.Task) error { return s.Sweep(ctx) })
}

// Sweep runs SourceAdded for every organization whose engines run on the credit
// while a key of its own could, and for every one still owed its setup. Engines
// whose own key was deleted stay stopped: which vendor runs them next is a
// person's choice. Saving a key or its deployments does the same at once; the
// sweep covers a vendor that did not answer then, and the keys that come
// another way. One organization's failure does not stop the others.
func (s *Service) Sweep(ctx context.Context) error {
	tenants, err := pendingTenants(ctx, s.q)
	if err != nil {
		return err
	}
	var errs []error
	for _, id := range tenants {
		err := s.SourceAdded(ctx, id)
		if errors.Is(err, ErrNoModel) {
			// Logged by pick; the next sweep asks the vendor again, and the
			// waiting gauge shows one that lasts.
			continue
		}
		if err != nil {
			logging.Error(ctx, err, "AI setup sweep failed for an organization", "ai-setup-sweep-failed", logging.TenantID(id))
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

// pendingTenants lists what Sweep has left to do: the organizations whose
// engines wait for their own key, and those still owed their setup.
func pendingTenants(ctx context.Context, q db.Querier) ([]int64, error) {
	waiting, err := waitingTenants(ctx, q, nil)
	if err != nil {
		return nil, fmt.Errorf("find engines that wait for a key: %w", err)
	}
	owed, err := q.ListTenantsOwedAISetup(ctx)
	if err != nil {
		return nil, fmt.Errorf("find organizations owed the AI setup: %w", err)
	}
	pending := append(waiting, owed...)
	slices.Sort(pending)
	return slices.Compact(pending), nil
}
