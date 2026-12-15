package vendoraccess

import (
	"context"
	"errors"
	"fmt"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/logging"
)

// TaskHoldSweep disables the vendor orgs and members whose hold has ended.
const TaskHoldSweep = "scheduler:vendor-hold-sweep"

// holdSweepBatch bounds one list of the sweep; it loops until done.
const holdSweepBatch = 100

// NewHoldSweepTask is the periodic hold sweep task.
func NewHoldSweepTask() *asynq.Task { return asynq.NewTask(TaskHoldSweep, nil) }

// HoldSweeper ends the holds whose end has come: each vendor org or vendor
// member on hold with on_hold_until now or earlier is disabled, as turning it
// off by hand does (its open tasks come back, a vendor org's step defaults
// are cleared), with no note, one transaction each.
type HoldSweeper struct {
	tx database.TxBeginner
	q  db.Querier
}

// NewHoldSweeper returns a HoldSweeper.
func NewHoldSweeper(tx database.TxBeginner, q db.Querier) *HoldSweeper {
	return &HoldSweeper{tx: tx, q: q}
}

// RegisterHandlers mounts the sweep on mux.
func (s *HoldSweeper) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskHoldSweep, func(ctx context.Context, _ *asynq.Task) error { return s.Sweep(ctx) })
}

// Sweep disables every vendor org and member whose hold has ended. Running it
// twice disables nothing the second time; a status set at the same moment as
// the sweep wins over it. A row that fails is logged and passed over, so it
// never keeps the others on hold; the sweep then returns the failures.
func (s *HoldSweeper) Sweep(ctx context.Context) error {
	orgs, orgErr := sweepDue(ctx, firstPage, func(c holdCursor) ([]db.ListDueVendorHoldsRow, error) {
		return s.q.ListDueVendorHolds(ctx, db.ListDueVendorHoldsParams{AfterUntil: c.until, AfterID: c.id, Lim: holdSweepBatch})
	}, func(v db.ListDueVendorHoldsRow) (bool, holdCursor, error) {
		ok, err := s.endVendorHold(ctx, v.ClientTenantID, v.ID)
		if err != nil {
			logging.Error(ctx, err, "ending a vendor org's hold failed", "vendor-hold-end-failed", logging.TenantID(v.ID))
		}
		return ok, holdCursor{v.OnHoldUntil, v.ID}, err
	})
	members, memberErr := sweepDue(ctx, firstPage, func(c holdCursor) ([]db.ListDueMemberHoldsRow, error) {
		return s.q.ListDueMemberHolds(ctx, db.ListDueMemberHoldsParams{AfterUntil: c.until, AfterID: c.id, Lim: holdSweepBatch})
	}, func(m db.ListDueMemberHoldsRow) (bool, holdCursor, error) {
		ok, err := s.endMemberHold(ctx, m.TenantID, m.ClientTenantID, m.UserID)
		if err != nil {
			logging.Error(ctx, err, "ending a vendor member's hold failed", "vendor-member-hold-end-failed",
				logging.TenantID(m.TenantID), logging.UserID(m.UserID))
		}
		return ok, holdCursor{m.OnHoldUntil, m.ID}, err
	})
	if orgs+members > 0 {
		logging.Info(ctx, "disabled vendors whose hold ended", "vendor-holds-ended", logging.Count(orgs+members))
	}
	return errors.Join(orgErr, memberErr)
}

// holdCursor is where a page of due holds starts: after this end time and id.
type holdCursor struct {
	until pgtype.Timestamptz
	id    int64
}

// firstPage starts before every hold.
var firstPage = holdCursor{until: pgtype.Timestamptz{InfinityModifier: pgtype.NegativeInfinity, Valid: true}}

// sweepDue ends every row list pages through, a page at a time, each page
// after the last row of the one before, so rows that fail never fill a page
// again. It returns how many it ended and the failures.
func sweepDue[T, C any](ctx context.Context, start C, list func(C) ([]T, error), end func(T) (bool, C, error)) (int, error) {
	n, errs, cursor := 0, []error(nil), start
	for {
		due, err := list(cursor)
		if err != nil {
			return n, errors.Join(append(errs, fmt.Errorf("list ended holds: %w", err))...)
		}
		for _, row := range due {
			ok, next, err := end(row)
			cursor = next
			if err != nil {
				errs = append(errs, err)
			} else if ok {
				n++
			}
		}
		if len(due) < holdSweepBatch || ctx.Err() != nil {
			return n, errors.Join(errs...)
		}
	}
}

// endVendorHold disables one vendor org whose hold ended; false when it was
// not due any more by the time the sweep held its row.
func (s *HoldSweeper) endVendorHold(ctx context.Context, clientID, vendorID int64) (bool, error) {
	ended := false
	err := database.RetryConflicts(ctx, "vendor-hold-end-conflict-retried", func() error {
		ended = false
		return database.InTx(ctx, s.tx, func(_ pgx.Tx, q db.Querier) error {
			vendor, err := q.DisableVendorOrgHoldEnded(ctx, db.DisableVendorOrgHoldEndedParams{VendorTenantID: vendorID, ClientTenantID: &clientID})
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			if err != nil {
				return fmt.Errorf("disable vendor org at the end of its hold: %w", err)
			}
			ended = true
			return afterDisable(ctx, q, clientID, vendorID, vendor.Name, &Changed{})
		})
	})
	return ended, err
}

// endMemberHold disables one vendor member whose hold ended and gives their
// open tasks back to the vendor's queue; false when not due any more, or when
// they are the vendor org's last enabled admin (they stay on hold until
// another admin is enabled).
func (s *HoldSweeper) endMemberHold(ctx context.Context, vendorID, clientID, userID int64) (bool, error) {
	ended := false
	err := database.InTx(ctx, s.tx, func(_ pgx.Tx, q db.Querier) error {
		ended = false
		keeps, err := auth.KeepsAnAdminWithout(ctx, q, vendorID, userID)
		if err != nil || !keeps {
			return err
		}
		if _, err := q.DisableMembershipHoldEnded(ctx, db.DisableMembershipHoldEndedParams{TenantID: vendorID, UserID: userID}); err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return nil
			}
			return fmt.Errorf("disable member at the end of their hold: %w", err)
		}
		ended = true
		_, err = auth.ReleaseVendorMemberWork(ctx, q, vendorID, clientID, userID)
		return err
	})
	return ended, err
}
