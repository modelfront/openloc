package assignlimit

import (
	"context"

	db "openloc/internal/database/sqlcgen"
)

// Gate judges a step's default on tasks not written yet (an upload, an
// appended step), reading the tasks once and each default's limits once. A
// default its limits refuse is skipped: the task waits with nobody.
type Gate struct {
	q        db.Querier
	tenantID int64
	drafts   map[DraftKey]Task
	subjects map[Target]Subject
}

// NewGate reads the tasks each of jobIDs would get for each of stepIDs.
func NewGate(ctx context.Context, q db.Querier, tenantID int64, jobIDs, stepIDs []int64) (*Gate, error) {
	drafts, err := LoadDrafts(ctx, q, tenantID, jobIDs, stepIDs)
	if err != nil {
		return nil, err
	}
	return &Gate{q: q, tenantID: tenantID, drafts: drafts, subjects: map[Target]Subject{}}, nil
}

// Allows reports whether the target may take the task job jobID gets for
// workflow step stepID.
func (g *Gate) Allows(ctx context.Context, to Target, jobID, stepID int64) (bool, error) {
	t, ok := g.drafts[DraftKey{jobID, stepID}]
	if !ok {
		return true, nil
	}
	s, ok := g.subjects[to]
	if !ok {
		var err error
		if s, err = LoadSubject(ctx, g.q, g.tenantID, to); err != nil {
			return false, err
		}
		g.subjects[to] = s
	}
	return len(s.Reasons(t)) == 0, nil
}

// Default is a step's default as a target, or false when it has none.
func Default(assignee, vendor *int64) (Target, bool) {
	switch {
	case assignee != nil:
		return Target{UserID: *assignee}, true
	case vendor != nil:
		return Target{VendorID: *vendor}, true
	}
	return Target{}, false
}
