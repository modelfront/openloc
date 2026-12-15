// Package vendoraccess lets a client org set the status of one of its
// vendor orgs: Testing and Active take new work, On hold keeps access and
// the tasks it has but takes no new ones, Disabled and Archived (the
// relationship ended) turn it off. Nothing is deleted: the vendor org, its
// people and the record of its work stay. When access ends, the work the
// vendor had open comes back to the client to hand to someone else. A sweep
// disables the vendor orgs and members whose hold has ended (sweep.go).
package vendoraccess

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/projectevents"
)

// ErrNotVendor is a vendor id that names no vendor org of the caller's org.
var ErrNotVendor = errors.New("not a vendor organization of this organization")

// Changed is what setting a status did.
type Changed struct {
	// ReturnedTasks counts the open tasks that came back to the client.
	ReturnedTasks int `json:"returned_tasks"`
	// ClearedDefaults counts the workflow steps that lost the vendor as
	// their default (Disabled and Archived only).
	ClearedDefaults int64 `json:"cleared_defaults"`
}

// Service sets the status of vendor orgs for their client.
type Service struct {
	pool database.TxBeginner
	q    db.Querier
}

// New returns a Service.
func New(pool database.TxBeginner, q db.Querier) *Service { return &Service{pool: pool, q: q} }

// SetStatus sets the status of vendorID, a vendor org of clientID, in one
// transaction. Disabled and Archived turn it off: its people lose access at
// once (the tenant gate reads vendor_disabled_at on every request), every
// open task it had comes back to the client with nobody on it, no workflow
// step names it as default vendor, and its people let go of the segments
// they held in those jobs; each project whose tasks came back records it in
// its History. Testing, Active and On hold turn it back on when it was off
// (the tasks and defaults it lost stay where they are); On hold keeps its
// tasks and step defaults, which only skip it while the hold lasts. Leaving
// a hold restarts the 90 days without use for its people. A deadlock with a
// step moving on at the same moment runs it again.
func (s *Service) SetStatus(ctx context.Context, clientID, vendorID int64, c auth.ValidStatusChange) (Changed, error) {
	var out Changed
	err := database.RetryConflicts(ctx, "vendor-org-status-conflict-retried", func() error {
		out = Changed{}
		return database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
			if c.EndsAccess() {
				return disable(ctx, q, clientID, vendorID, c, &out)
			}
			return setWorkStatus(ctx, q, clientID, vendorID, c, &out)
		})
	})
	return out, err
}

func disable(ctx context.Context, q db.Querier, clientID, vendorID int64, c auth.ValidStatusChange, out *Changed) error {
	vendor, err := q.DisableVendorOrg(ctx, db.DisableVendorOrgParams{
		VendorTenantID: vendorID, ClientTenantID: &clientID, Kind: &c.Status, Note: c.Note,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotVendor
	}
	if err != nil {
		return fmt.Errorf("disable vendor org: %w", err)
	}
	return afterDisable(ctx, q, clientID, vendorID, vendor.Name, out)
}

// afterDisable is what turning a vendor org off does besides the switch:
// its open tasks come back (returnTasks) and no step keeps it as default.
func afterDisable(ctx context.Context, q db.Querier, clientID, vendorID int64, vendorName string, out *Changed) error {
	if err := returnTasks(ctx, q, clientID, vendorID, vendorName, out); err != nil {
		return err
	}
	var err error
	if out.ClearedDefaults, err = q.ClearVendorStepDefaults(ctx, db.ClearVendorStepDefaultsParams{ClientTenantID: clientID, VendorTenantID: &vendorID}); err != nil {
		return fmt.Errorf("clear vendor step defaults: %w", err)
	}
	return nil
}

func setWorkStatus(ctx context.Context, q db.Querier, clientID, vendorID int64, c auth.ValidStatusChange, out *Changed) error {
	row, err := q.SetVendorWorkStatus(ctx, db.SetVendorWorkStatusParams{
		VendorTenantID: vendorID, ClientTenantID: &clientID, WorkStatus: c.Status,
		OnHoldUntil: c.OnHoldUntil, Note: c.Note,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotVendor
	}
	if err != nil {
		return fmt.Errorf("set vendor org status: %w", err)
	}
	if row.PreviousWorkStatus == auth.VendorStatusOnHold && c.Status != auth.VendorStatusOnHold {
		if err := q.RestartVendorIdleClocks(ctx, vendorID); err != nil {
			return fmt.Errorf("restart vendor idle clocks: %w", err)
		}
	}
	return nil
}

// returnTasks brings every open task the vendor had in the client's projects
// back to the client with nobody on it, releases its people's holds on those
// jobs, and records the return in each project's History.
func returnTasks(ctx context.Context, q db.Querier, clientID, vendorID int64, vendorName string, out *Changed) error {
	tasks, err := q.ReturnVendorOrgTasks(ctx, db.ReturnVendorOrgTasksParams{VendorTenantID: &vendorID, ClientTenantID: clientID})
	if err != nil {
		return fmt.Errorf("return vendor tasks: %w", err)
	}
	out.ReturnedTasks = len(tasks)
	if len(tasks) == 0 {
		return nil
	}
	jobs := make([]int64, 0, len(tasks))
	perProject := map[int64]int{}
	var order []int64
	for _, t := range tasks {
		jobs = append(jobs, t.JobID)
		if perProject[t.ProjectID] == 0 {
			order = append(order, t.ProjectID)
		}
		perProject[t.ProjectID]++
	}
	if err := q.ReleaseVendorOrgHolds(ctx, db.ReleaseVendorOrgHoldsParams{ClientTenantID: clientID, JobIds: jobs, VendorTenantID: vendorID}); err != nil {
		return fmt.Errorf("release vendor holds: %w", err)
	}
	actorID, actorName := projectevents.ActorFromContext(ctx)
	for _, projectID := range order {
		if err := projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: projectID, TenantID: clientID, Type: projectevents.TypeVendorTasksReturned,
			ActorID: actorID, ActorName: actorName,
			Details: map[string]any{"vendor_org_name": vendorName, "count": perProject[projectID]},
		}); err != nil {
			return err
		}
	}
	return nil
}

// HandleSetStatus — PUT /api/vendor-orgs/{vendorID}/status: SetStatus.
// Owner/admin of the client; a vendor org never reaches it (the barrier
// refuses the route).
func (s *Service) HandleSetStatus(w http.ResponseWriter, r *http.Request) {
	vendorID, ok := vendorIDParam(w, r)
	if !ok {
		return
	}
	var in auth.StatusChange
	if err := httputil.Decode(r, &in); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	c, err := in.Validate(time.Now())
	if writeError(w, err, "update") {
		return
	}
	ctx := r.Context()
	out, err := s.SetStatus(ctx, auth.TenantIDFromContext(ctx), vendorID, c)
	if writeError(w, err, "update") {
		return
	}
	logging.Info(ctx, "set a vendor org's status", "vendor-org-status-set",
		logging.TenantID(vendorID), logging.Status(c.Status), logging.Count(out.ReturnedTasks))
	httputil.Data(w, out)
}

func vendorIDParam(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := httputil.ParseID(r, "vendorID")
	if err != nil {
		httputil.BadRequest(w, "invalid vendor ID")
		return 0, false
	}
	return id, true
}

func writeError(w http.ResponseWriter, err error, verb string) bool {
	switch {
	case err == nil:
		return false
	case errors.Is(err, ErrNotVendor):
		httputil.NotFound(w, "vendor organization")
	default:
		httputil.ServiceError(w, err, verb, "vendor organization")
	}
	return true
}
