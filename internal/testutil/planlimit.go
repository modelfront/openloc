package testutil

import (
	"context"

	"openloc/internal/planlimit"
)

// PlanLimitMessage is the refusal a reached PlanLimit gives.
const PlanLimitMessage = "This organization has no room left in the storage of its plan."

// PlanLimit is a planlimit.Checker for tests: while Reached it refuses
// every new file, as a plan whose storage is full; with Room set it refuses
// a file of more bytes than that.
type PlanLimit struct {
	Reached bool
	Room    int64
}

func (p *PlanLimit) NewFile(_ context.Context, _, size int64) error {
	if p.Reached || p.Room > 0 && size > p.Room {
		return &planlimit.Error{Message: PlanLimitMessage}
	}
	return nil
}
