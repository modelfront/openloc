// Package tenantdelete removes a closed organization and everything it owns
// in the background, in bounded statements: one file at a time, translation
// memory entries and term concepts in chunks, then the tenant row, whose
// cascade removes what is left, then the people listed to go with it
// (usererase), one short transaction each. No step holds a long transaction
// or outlives a request timeout, and a retried task continues where the last
// one stopped.
//
// Only a tenant marked 'deleting' is deleted. Closer marks it and lists its
// people to erase, for the owner's request, a platform admin's delete of a
// disabled org and a shared server's trial that ended with nothing bought;
// the delete lists them again before it starts, for a tenant marked without
// its people.
// The mark already shuts every member out (the tenant is no longer approved).
// A client org's vendor orgs and its test organization go first, each on the
// same path, so the client row's cascade never takes a whole org in one
// statement.
package tenantdelete

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/extkey"
	"openloc/internal/logging"
	"openloc/internal/projectdelete"
	"openloc/internal/usererase"
)

// TaskDelete deletes one tenant marked 'deleting'. Producers: the owner's
// DELETE /api/tenants/current, a platform admin's
// DELETE /api/platform/orgs/{tenantID} and the sweep (which also finds the
// shared server's closed trials). Consumer: Deleter.Handle.
const TaskDelete = "tenant:delete"

// TaskSweep re-enqueues the delete of every tenant still marked 'deleting', and
// of every deleted tenant whose listed people are not erased yet, so a lost or
// failed task does not leave a half-deleted organization behind.
const TaskSweep = "scheduler:tenant-delete-sweep"

// StatusDeleting marks a tenant whose delete is under way.
const StatusDeleting = "deleting"

// TaskEnqueuer is the slice of the worker's enqueuer a producer needs. A
// delete runs for up to deleteTimeout, so it goes to the long-task queue.
type TaskEnqueuer interface {
	EnqueueLongTask(task *asynq.Task, opts ...asynq.Option) error
}

// deleteTimeout bounds one delete attempt. It is also how long a queued or
// failed delete keeps a second enqueue for the same tenant out.
const deleteTimeout = 6 * time.Hour

type payload struct {
	TenantID int64 `json:"tenant_id"`
}

// Enqueue queues the delete of tenantID. A second enqueue for the tenant
// within deleteTimeout of the first is dropped, so a running delete never
// gets a twin; after that window the sweep can queue a delete whose task
// failed for good again.
func Enqueue(q TaskEnqueuer, tenantID int64) error {
	body, err := json.Marshal(payload{TenantID: tenantID})
	if err != nil {
		return err
	}
	err = q.EnqueueLongTask(asynq.NewTask(TaskDelete, body),
		asynq.Unique(deleteTimeout),
		asynq.MaxRetry(10),
		asynq.Timeout(deleteTimeout),
	)
	if errors.Is(err, asynq.ErrDuplicateTask) {
		return nil
	}
	return err
}

// NewSweepTask returns the task the scheduler enqueues. No payload.
func NewSweepTask() *asynq.Task { return asynq.NewTask(TaskSweep, nil) }

// Deleter runs tenant deletes.
type Deleter struct {
	pool  *pgxpool.Pool
	q     db.Querier
	queue TaskEnqueuer              // nil: the sweep has nowhere to enqueue
	store projectdelete.ObjectStore // nil: no object store, nothing to remove from it
	keep  usererase.Keep
}

// New returns a Deleter on pool. queue is where the sweep enqueues deletes.
// The delete never lists the accounts of platformAdminEmails for erasing, as
// Closer does: pass the same list.
func New(pool *pgxpool.Pool, queue TaskEnqueuer, platformAdminEmails []string) *Deleter {
	return &Deleter{pool: pool, q: db.New(pool), queue: queue, keep: usererase.KeepEmails(platformAdminEmails)}
}

// WithStore makes the delete remove the stored files of the tenant's projects
// and the zips of the integrations it uploaded.
func (d *Deleter) WithStore(store projectdelete.ObjectStore) *Deleter {
	d.store = store
	return d
}

// RegisterHandlers wires the delete and the sweep onto the shared asynq mux.
func (d *Deleter) RegisterHandlers(mux *asynq.ServeMux) {
	mux.HandleFunc(TaskDelete, d.Handle)
	mux.HandleFunc(TaskSweep, d.HandleSweep)
}

// Handle is the asynq handler for TaskDelete. A failure is returned so asynq
// retries; the next attempt continues from what is left.
func (d *Deleter) Handle(ctx context.Context, t *asynq.Task) error {
	var p payload
	if err := json.Unmarshal(t.Payload(), &p); err != nil {
		return fmt.Errorf("%w: %v", asynq.SkipRetry, err)
	}
	return d.Delete(ctx, p.TenantID)
}

// HandleSweep enqueues the delete of every tenant still marked 'deleting' or
// gone with people left to erase.
func (d *Deleter) HandleSweep(ctx context.Context, _ *asynq.Task) error {
	ids, err := d.q.ListDeletingTenants(ctx)
	if err != nil {
		return fmt.Errorf("list deleting tenants: %w", err)
	}
	left, err := d.q.ListLeftOrgPeopleToErase(ctx)
	if err != nil {
		return fmt.Errorf("list deleted tenants with people to erase: %w", err)
	}
	ids = append(ids, left...)
	if d.queue == nil {
		return nil
	}
	for _, id := range ids {
		if err := Enqueue(d.queue, id); err != nil {
			return fmt.Errorf("enqueue tenant delete: %w", err)
		}
	}
	return nil
}

// Delete removes the tenant and everything it owns. A tenant not marked
// 'deleting' is left alone; for one that is gone, Delete only erases the people
// still listed with it. Before anything is deleted it lists the tenant's
// people to erase, as Closer does (a vendor or test organization's under its
// parent, listOwner), so a tenant marked without them loses them too.
// Listing twice adds nobody. One delete per tenant runs at a time: while
// another holds the tenant's delete lock, Delete returns at once.
func (d *Deleter) Delete(ctx context.Context, tenantID int64) error {
	conn, err := d.pool.Acquire(ctx)
	if err != nil {
		return fmt.Errorf("acquire connection for the delete lock: %w", err)
	}
	defer conn.Release()
	lq := db.New(conn)
	locked, err := lq.TryLockTenantDelete(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("take the tenant delete lock: %w", err)
	}
	if !locked {
		logging.Info(ctx, "tenant delete already running elsewhere; this one stops", "tenant-delete-already-running",
			logging.TenantID(tenantID))
		return nil
	}
	// The lock belongs to the connection, which goes back to the pool: release
	// it even when ctx is done.
	defer func() {
		if _, err := lq.UnlockTenantDelete(context.WithoutCancel(ctx), tenantID); err != nil {
			logging.Error(ctx, err, "tenant delete lock not released", "tenant-delete-unlock-failed", logging.TenantID(tenantID))
		}
	}()
	// An organization an older version marked has nobody listed yet; one
	// Closer marked gets nobody new.
	owner, err := listOwner(ctx, lq, tenantID)
	if err != nil {
		return err
	}
	if _, err := usererase.MarkOrgPeople(ctx, lq, owner, d.keep); err != nil {
		return fmt.Errorf("list the people to erase: %w", err)
	}
	return deleteLocked(ctx, conn, lq, d.store, tenantID)
}

// listOwner is the organization whose list has tenantID's people: for a
// vendor or test organization, the organization it goes with, so its people
// are erased only once that one's work no longer points at them, never as
// stubs; else tenantID itself, also when its row is gone.
func listOwner(ctx context.Context, q *db.Queries, tenantID int64) (int64, error) {
	t, err := q.GetTenant(ctx, tenantID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return tenantID, nil
	case err != nil:
		return 0, fmt.Errorf("get tenant: %w", err)
	case t.ClientTenantID != nil:
		return *t.ClientTenantID, nil
	case t.TestOf != nil:
		return *t.TestOf, nil
	}
	return tenantID, nil
}

// deleteLocked runs every statement on conn (q is on it), the connection
// holding the lock, so a delete never waits for a second connection.
func deleteLocked(ctx context.Context, conn database.TxBeginner, q *db.Queries, store projectdelete.ObjectStore, tenantID int64) error {
	t, err := q.GetTenantStatus(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return usererase.EraseOrgPeople(ctx, conn, q, tenantID)
	}
	if err != nil {
		return fmt.Errorf("get tenant: %w", err)
	}
	if t.Status != StatusDeleting {
		logging.Warn(ctx, nil, "tenant delete skipped: the tenant is not marked deleting", "tenant-delete-not-marked",
			logging.TenantID(tenantID), logging.Label("status", t.Status))
		return nil
	}

	if err := deleteVendorOrgs(ctx, conn, q, store, tenantID); err != nil {
		return err
	}
	if err := deleteFiles(ctx, q, store, tenantID); err != nil {
		return err
	}
	if err := deleteIntegrationZips(ctx, store, tenantID); err != nil {
		return err
	}
	steps := []struct {
		name string
		run  func(context.Context, int64) (int64, error)
	}{
		{"translation memory entries", q.DeleteTenantTMEntryBatch},
		{"term concepts", q.DeleteTenantTermConceptBatch},
	}
	for _, step := range steps {
		for {
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := step.run(ctx, tenantID)
			if err != nil {
				return fmt.Errorf("delete %s: %w", step.name, err)
			}
			if n == 0 {
				break
			}
		}
	}
	if err := q.ReleaseVendorOrgTasks(ctx, &tenantID); err != nil {
		return fmt.Errorf("release vendor tasks: %w", err)
	}
	if err := q.DeleteTenant(ctx, tenantID); err != nil {
		return fmt.Errorf("delete tenant: %w", err)
	}
	logging.Info(ctx, "tenant deleted", "tenant-deleted", logging.TenantID(tenantID))
	// The people list outlives the row: a retry, or the sweep, finishes it.
	return usererase.EraseOrgPeople(ctx, conn, q, tenantID)
}

// errVendorDeleteRunning fails a client's delete while one of its vendor
// orgs is being deleted elsewhere; asynq retries it later.
var errVendorDeleteRunning = errors.New("a vendor org's delete is running elsewhere")

// deleteVendorOrgs marks each vendor org of clientID, and its test
// organization, 'deleting' and deletes it under its own delete lock, on q's
// connection. The mark lets the sweep finish one on its own should this run
// stop half way. It lists no people: the client's list has the people of
// its vendor and test organizations already.
func deleteVendorOrgs(ctx context.Context, conn database.TxBeginner, q *db.Queries, store projectdelete.ObjectStore, clientID int64) error {
	ids, err := q.ListVendorTenantIDs(ctx, &clientID)
	if err != nil {
		return fmt.Errorf("list vendor orgs: %w", err)
	}
	switch testID, err := q.GetTestTenantID(ctx, clientID); {
	case err == nil:
		ids = append(ids, testID)
	case !errors.Is(err, pgx.ErrNoRows):
		return fmt.Errorf("find test organization: %w", err)
	}
	for _, id := range ids {
		if _, err := q.MarkTenantDeleting(ctx, id); err != nil {
			return fmt.Errorf("mark vendor org deleting: %w", err)
		}
		locked, err := q.TryLockTenantDelete(ctx, id)
		if err != nil {
			return fmt.Errorf("take the vendor org delete lock: %w", err)
		}
		if !locked {
			return fmt.Errorf("vendor org %d: %w", id, errVendorDeleteRunning)
		}
		err = deleteLocked(ctx, conn, q, store, id)
		if _, uerr := q.UnlockTenantDelete(context.WithoutCancel(ctx), id); uerr != nil {
			logging.Error(ctx, uerr, "tenant delete lock not released", "tenant-delete-unlock-failed", logging.TenantID(id))
		}
		if err != nil {
			return fmt.Errorf("vendor org %d: %w", id, err)
		}
	}
	return nil
}

// deleteIntegrationZips removes the zips of the integrations the tenant
// uploaded. It runs while the tenant row is still there, so a failure leaves
// the tenant 'deleting' and a retry or the sweep removes what is left.
// Pre-installed integrations live under server-extensions/, which the prefix
// never matches.
func deleteIntegrationZips(ctx context.Context, store projectdelete.ObjectStore, tenantID int64) error {
	if store == nil {
		return nil
	}
	keys, err := store.ListKeys(ctx, extkey.TenantPrefix(tenantID))
	if err != nil {
		return fmt.Errorf("list integration zips: %w", err)
	}
	if len(keys) == 0 {
		return nil
	}
	if err := store.DeleteKeys(ctx, keys); err != nil {
		return fmt.Errorf("delete integration zips: %w", err)
	}
	logging.Info(ctx, "integration zips of a deleted organization removed", "tenant-integration-zips-deleted",
		logging.TenantID(tenantID), logging.Count(len(keys)))
	return nil
}

// projectPage is how many project ids deleteFiles reads per statement.
const projectPage = 1000

// deleteFiles deletes the tenant's files one per statement, project by
// project, so each project is looked at once more after it is empty rather
// than again for every file that follows. Each project's stored files go
// first; the project rows stay until the tenant row goes, so a retry lists
// them again.
func deleteFiles(ctx context.Context, q *db.Queries, store projectdelete.ObjectStore, tenantID int64) error {
	var after int64
	for {
		ids, err := q.ListTenantProjectIDsPage(ctx, db.ListTenantProjectIDsPageParams{
			TenantID: tenantID, AfterID: after, Lim: projectPage,
		})
		if err != nil {
			return fmt.Errorf("list projects: %w", err)
		}
		if len(ids) == 0 {
			return nil
		}
		for _, projectID := range ids {
			if err := projectdelete.DeleteStoredFiles(ctx, store, tenantID, projectID); err != nil {
				return err
			}
			for {
				if err := ctx.Err(); err != nil {
					return err
				}
				n, err := q.DeleteProjectFileBatch(ctx, projectID)
				if err != nil {
					return fmt.Errorf("delete file: %w", err)
				}
				if n == 0 {
					break
				}
			}
		}
		after = ids[len(ids)-1]
	}
}
