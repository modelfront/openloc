package workflow

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// handInQuerier answers a hand-in that changed no row, then the re-read of
// the job's active step; any other call panics on the nil embedded interface.
type handInQuerier struct {
	db.Querier
	active db.GetActiveStepForJobRow
	err    error
}

func (handInQuerier) HandInVendorTask(context.Context, db.HandInVendorTaskParams) (int64, error) {
	return 0, nil
}

func (q handInQuerier) GetActiveStepForJob(context.Context, int64) (db.GetActiveStepForJobRow, error) {
	return q.active, q.err
}

// A hand-in that changed nothing tells a step that moved on from one already
// handed in, and never reports a failed read as a moved step.
func TestHandInThatChangedNothing(t *testing.T) {
	vendor := int64(9)
	step := db.GetActiveStepForJobRow{ID: 5, VendorTenantID: &vendor}
	ready := step
	ready.VendorReadyAt.Valid = true
	other := ready
	other.ID = 6
	a := auth.ActingVendor{VendorTenantID: vendor}
	cases := []struct {
		name     string
		q        handInQuerier
		handedIn bool
		changed  bool
	}{
		{"already handed in", handInQuerier{active: ready}, true, false},
		{"another step is active now", handInQuerier{active: other}, false, true},
		{"no step is active now", handInQuerier{err: pgx.ErrNoRows}, false, true},
		{"the re-read failed", handInQuerier{err: errors.New("connection reset")}, false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			s := &Service{queries: tc.q}
			res, err := s.handIn(context.Background(), 1, step, a, Actor{UserID: 3}, nil)
			if res.HandedIn != tc.handedIn {
				t.Errorf("HandedIn = %v, want %v", res.HandedIn, tc.handedIn)
			}
			if errors.Is(err, ErrStepChanged) != tc.changed {
				t.Errorf("err = %v, want ErrStepChanged: %v", err, tc.changed)
			}
			if !tc.handedIn && err == nil {
				t.Error("no error for a hand-in that did not happen")
			}
		})
	}
}
