package settings

import (
	"context"
	"fmt"

	"openloc/internal/assignlimit"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/ptr"
)

// refusedOpenTasks is the step's open tasks (pending ones, and in-progress
// ones with inProgress) that its new default may not take: a default change
// skips them. Never nil, so the update's skip list is never NULL.
func refusedOpenTasks(ctx context.Context, q db.Querier, tenantID, stepID int64, inProgress bool, r resolvedStep) ([]int64, error) {
	skip := []int64{}
	to, ok := assignlimit.Default(r.assignee, r.vendor)
	if !ok {
		return skip, nil
	}
	ids, err := q.ListOpenStepTaskIDs(ctx, db.ListOpenStepTaskIDsParams{WorkflowStepID: stepID, InProgress: inProgress, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list step tasks: %w", err)
	}
	refused, err := assignlimit.Refused(ctx, q, tenantID, to, ids)
	if err != nil {
		return nil, err
	}
	for _, id := range ids {
		if refused[id] {
			skip = append(skip, id)
		}
	}
	return skip, nil
}

// defaultKey is a step's default: its definition and the person or vendor org.
type defaultKey struct{ definition, assignee, vendor int64 }

func keyOf(definition, assignee, vendor *int64) defaultKey {
	v := func(p *int64) int64 {
		if p == nil {
			return 0
		}
		return *p
	}
	return defaultKey{v(definition), v(assignee), v(vendor)}
}

// keptDefaults is the defaults a workflow's steps already have, each usable
// once, so one kept default excuses one row however the steps moved, never a
// second copy of the step. Library steps are counted by definition and
// default; a step with no definition by its own row.
type keptDefaults struct {
	counts map[defaultKey]int
	used   map[int64]bool
}

func newKeptDefaults(existing []db.WorkflowStep) keptDefaults {
	k := keptDefaults{counts: map[defaultKey]int{}, used: map[int64]bool{}}
	for _, e := range existing {
		if e.StepDefinitionID != nil && (e.DefaultAssignee != nil || e.DefaultVendorTenantID != nil) {
			k.counts[keyOf(e.StepDefinitionID, e.DefaultAssignee, e.DefaultVendorTenantID)]++
		}
	}
	return k
}

// keeps reports whether the input row keeps a default the workflow already
// had, and uses that default up. A step with no library definition keeps
// only the default of the row it names.
func (k keptDefaults) keeps(s StepInput, r resolvedStep, byID map[int64]db.WorkflowStep) bool {
	if r.assignee == nil && r.vendor == nil {
		return false
	}
	if r.definitionID == nil {
		if s.ExistingStepID == nil || k.used[*s.ExistingStepID] {
			return false
		}
		e, ok := byID[*s.ExistingStepID]
		if !ok || !ptr.Equal(e.DefaultAssignee, r.assignee) || !ptr.Equal(e.DefaultVendorTenantID, r.vendor) {
			return false
		}
		k.used[*s.ExistingStepID] = true
		return true
	}
	key := keyOf(r.definitionID, r.assignee, r.vendor)
	if k.counts[key] == 0 {
		return false
	}
	k.counts[key]--
	return true
}

// checkDefaultStepLimit refuses a new default person or vendor org whose
// step limits refuse the step. A kept default stays: limits apply to new
// assignments, and a task its limits refuse is still skipped when the
// default reaches it.
func checkDefaultStepLimit(ctx context.Context, q db.Querier, tenantID int64, pos int, r resolvedStep, kept bool) error {
	if kept || (r.assignee == nil && r.vendor == nil) {
		return nil
	}
	to := assignlimit.Target{}
	if r.assignee != nil {
		to.UserID = *r.assignee
	} else {
		to.VendorID = *r.vendor
	}
	if err := assignlimit.CheckStep(ctx, q, tenantID, to, r.definitionID, r.name); err != nil {
		if msg, ok := httputil.AsClientError(err); ok {
			return httputil.NewClientError(fmt.Sprintf("step %d: %s", pos, msg))
		}
		return err
	}
	return nil
}

// keepsVendorDefault reports whether the row at position i keeps both its
// step (sameIdentity, as the save compares them) and its default vendor: the
// save then moves none of its tasks.
func keepsVendorDefault(i int, existing []db.WorkflowStep, r resolvedStep, vendor *int64) bool {
	if i >= len(existing) || vendor == nil {
		return false
	}
	e := existing[i]
	return ptr.Equal(e.DefaultVendorTenantID, vendor) && sameIdentity(e, r)
}
