package appstore_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/hibiken/asynq"
	"github.com/jackc/pgx/v5/pgxpool"

	"openloc/internal/appstore"
	"openloc/internal/errtrack/errtracktest"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/pkg/storeapi"
)

// An owner who deletes their organization starts a sync at once. The sync
// tells the Store which of its records are of an organization that is gone,
// also one deleted long ago or whose data is still being deleted, and leaves
// the others alone; the report built a moment before is not sent again, since
// it lists the deleted one.
func TestIntegrationAppStore_DeletedOrganizations(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})
	queue := &fakeQueue{}
	svc.SetTaskQueue(queue, pool)
	ctx := testutil.Ctx()
	gone, stays := testutil.SeedTenant(t, q, "Acme"), testutil.SeedTenant(t, q, "Globex")
	disabled, deleting := testutil.SeedTenant(t, q, "Initech"), testutil.SeedTenant(t, q, "Hooli")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET status = 'suspended' WHERE id = $1`, disabled.ID); err != nil {
		t.Fatal(err)
	}
	owner := testutil.SeedUserWithRole(t, q, gone.ID, "owner@acme.example", "pw", "owner")
	acceptPapers(t, pool, gone.ID, owner.ID)
	id := func(n int64) string { return strconv.FormatInt(n, 10) }
	const longGone = "987654321"
	store.records = []string{id(gone.ID), id(stays.ID), id(disabled.ID), id(deleting.ID), "not-a-number"}

	sync := func() {
		t.Helper()
		if err := svc.HandleSyncTask(ctx, asynq.NewTask(appstore.TaskSync, nil)); err != nil {
			t.Fatal(err)
		}
	}
	reported := func() []string {
		ids := []string{}
		for _, o := range store.reports[len(store.reports)-1].Report.Organizations {
			ids = append(ids, o.ID)
		}
		slices.Sort(ids)
		return ids
	}
	sync()
	if len(store.deletedOrgs) != 0 {
		t.Fatalf("told the Store that %v are deleted; every organization exists", store.deletedOrgs)
	}
	if want := sorted([]string{id(gone.ID), id(stays.ID), id(deleting.ID)}); !slices.Equal(reported(), want) {
		t.Fatalf("reported %v, want %v", reported(), want)
	}

	store.records = append(store.records, longGone)
	if _, err := pool.Exec(ctx, `UPDATE tenants SET status = 'deleting' WHERE id = $1`, deleting.ID); err != nil {
		t.Fatal(err)
	}
	if rec := request(t, router, "DELETE", "/api/tenants/current", owner.ID, gone.ID, "owner"); rec.Code != 202 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if queue.count() != 1 {
		t.Fatalf("the delete queued %d syncs, want 1", queue.count())
	}
	// The Store does not answer: the sync still ends well, the team hears of
	// it, and the next one tells the Store.
	notices := errtracktest.Install(t)
	store.deletedFails = true
	if err := svc.Sync(ctx); err != nil {
		t.Fatalf("a sync whose deleted organizations the Store refused: %v", err)
	}
	if len(store.deletedCalls) != 1 || len(store.deletedOrgs) != 0 || notices.Len() != 1 {
		t.Fatalf("%d calls, %v told, %d notices; want one refused call and one notice", len(store.deletedCalls), store.deletedOrgs, notices.Len())
	}
	store.deletedFails = false
	sync()
	if want := []string{id(gone.ID), id(deleting.ID), longGone}; !slices.Equal(sorted(store.deletedOrgs), sorted(want)) {
		t.Fatalf("told the Store that %v are deleted, want %v", store.deletedOrgs, want)
	}
	if want := []string{id(stays.ID)}; !slices.Equal(reported(), want) {
		t.Fatalf("after the delete reported %v, want %v", reported(), want)
	}
}

// The delete of an organization's data runs beside the sync it started. The
// Store's answer still names the organization: the sync saves nothing for it,
// waits for nothing and tells the Store.
func TestIntegrationAppStore_DeletedOrganizationGoneDuringTheSync(t *testing.T) {
	for name, answer := range map[string]func(*fakeStore, string){
		"its access": func(f *fakeStore, id string) {
			f.orgs = []storeapi.OrganizationAccess{{ID: id, Plan: storeapi.PlanTrial, Access: storeapi.Access{State: storeapi.StateTrial}}}
		},
		"its waiting trial": func(f *fakeStore, id string) { f.trialsWaiting = []string{id} },
	} {
		t.Run(name, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			store := newFakeStore(t)
			_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
			ctx := testutil.Ctx()
			gone := testutil.SeedTenant(t, q, "Acme")
			id := strconv.FormatInt(gone.ID, 10)
			answer(store, id)
			store.records = []string{id}
			testutil.Exec(t, pool, `UPDATE tenants SET status = 'deleting' WHERE id = $1`, gone.ID)
			tx, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer tx.Rollback(ctx) //nolint:errcheck // a no-op after the commit
			if _, err := tx.Exec(ctx, `DELETE FROM tenants WHERE id = $1`, gone.ID); err != nil {
				t.Fatal(err)
			}
			synced := make(chan error, 1)
			go func() { synced <- svc.Sync(ctx) }()
			select {
			case err = <-synced:
			case <-time.After(5 * time.Second):
				if cerr := tx.Commit(ctx); cerr != nil {
					t.Fatal(cerr)
				}
				t.Fatalf("the sync waited for the delete, then: %v", <-synced)
			}
			if err != nil {
				t.Fatalf("sync: %v", err)
			}
			if !slices.Equal(store.deletedOrgs, []string{id}) {
				t.Fatalf("told the Store that %v are deleted, want %s", store.deletedOrgs, id)
			}
		})
	}
}

// A long list goes to the Store in parts, each saved on its own.
func TestIntegrationAppStore_DeletedOrganizationsInParts(t *testing.T) {
	pool, _, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	_, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, nil)
	for i := range 201 {
		store.records = append(store.records, strconv.Itoa(900_000_000+i))
	}
	want := slices.Clone(store.records)
	if err := svc.Sync(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(store.deletedCalls, []int{100, 100, 1}) || !slices.Equal(sorted(store.deletedOrgs), want) {
		t.Fatalf("calls of %v naming %d organizations, want 100, 100 and 1 naming all 201", store.deletedCalls, len(store.deletedOrgs))
	}
}

// acceptPapers is the tick on testPapers, without which an organization on a
// shared server is held.
func acceptPapers(t *testing.T, pool *pgxpool.Pool, tenantID, userID int64) {
	t.Helper()
	papers, err := json.Marshal(testPapers)
	if err != nil {
		t.Fatal(err)
	}
	testutil.Exec(t, pool, `INSERT INTO store_terms_acceptances (tenant_id, user_id, terms_version) VALUES ($1, $2, '2026-11-27')`, tenantID, userID)
	testutil.Exec(t, pool, `INSERT INTO hosted_papers_acceptances (tenant_id, user_id, papers) VALUES ($1, $2, $3)`, tenantID, userID, papers)
}

func sorted(s []string) []string { return slices.Sorted(slices.Values(s)) }

// A sync that cannot be queued does not stop the delete: the daily report
// tells the Store.
func TestIntegrationAppStore_DeleteWithoutASync(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	store := newFakeStore(t)
	router, svc := apptest.NewTestRouterWithAppStore(t, pool, appstore.Config{StoreURL: store.srv.URL, BaseURL: baseURL, Hosted: hosted}, []string{"ops@example.com"})
	svc.SetTaskQueue(&fakeQueue{err: fmt.Errorf("redis is away")}, pool)
	tenant := testutil.SeedTenant(t, q, "Acme")
	owner := testutil.SeedUserWithRole(t, q, tenant.ID, "owner@acme.example", "pw", "owner")
	acceptPapers(t, pool, tenant.ID, owner.ID)
	if rec := request(t, router, "DELETE", "/api/tenants/current", owner.ID, tenant.ID, "owner"); rec.Code != 202 {
		t.Fatalf("delete: %d %s", rec.Code, rec.Body)
	}
	if n := testutil.CountRows(t, pool, fmt.Sprintf(`SELECT count(*) FROM tenants WHERE id = %d AND status <> 'deleting'`, tenant.ID)); n != 0 {
		t.Fatal("the organization is still there")
	}
}
