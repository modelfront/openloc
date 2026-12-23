package worker

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/limiter"
	"openloc/internal/logging"
)

// ErrTenantLimit is a run held back because its tenant already runs as many
// long tasks in this process as WithTenantLimit allows. The task waits in the
// queue's retry set (RetryDelay) and its worker is free for other tenants.
var ErrTenantLimit = fmt.Errorf("the organization runs its share of long tasks: %w", ErrWaiting)

// WithTenantLimit lets one tenant run at most limit of the process's
// longConcurrency pipeline, translate and QE+APE tasks at once, also when no
// other tenant has any. 0 is no limit.
func (h *Handler) WithTenantLimit(longConcurrency, limit int) *Handler {
	if limit > 0 {
		h.tenantSlots = limiter.New(int64(max(longConcurrency, 1)), int64(limit), 0, ErrTenantLimit)
	}
	return h
}

// takeTenantSlot takes one of the tenant's places for a run and returns its
// release, or ErrTenantLimit at once when the tenant has none free. The job of
// a run held back stays as it is. Two runs go ahead over the limit: a task on
// its last attempt, since asynq archives such a task on any error, waiting
// included, and its job would stay queued for good; and a run that ends
// without work (holdBack).
func (h *Handler) takeTenantSlot(ctx context.Context, p PipelinePayload) (release func(), err error) {
	if h.tenantSlots == nil {
		return func() {}, nil
	}
	release, err = h.tenantSlots.Acquire(ctx, p.TenantID, 1)
	if !errors.Is(err, ErrTenantLimit) {
		return release, err
	}
	if isLastAttempt(ctx) || !h.holdBack(p) {
		return func() {}, nil
	}
	longRunsHeldBack.Inc()
	return nil, err
}

// holdBack keeps the row of a job whose run is over the limit fresh, and
// reports whether the run has to wait. It does not when a stop was requested
// or the tenant has no such job: startRun or verifyPayloadJob ends it at once.
func (h *Handler) holdBack(p PipelinePayload) bool {
	if p.JobID == 0 || h.queries == nil {
		return true
	}
	dbCtx, cancel := freshDBContext()
	defer cancel()
	stopRequested, err := h.queries.HoldBackJobRun(dbCtx, db.HoldBackJobRunParams{ID: p.JobID, TenantID: p.TenantID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false
	}
	if err != nil {
		logging.Warn(dbCtx, err, "failed to refresh a held back job", "job-hold-back-failed", logging.JobID(p.JobID))
		return true
	}
	return !stopRequested
}
