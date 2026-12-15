package tracker_test

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	promtest "github.com/prometheus/client_golang/prometheus/testutil"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/notification"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
	"openloc/internal/tracker"
	"openloc/pkg/trackerapi"
)

func (f *fixture) outboxRows(t *testing.T) []db.ListTrackerOutboxRow {
	t.Helper()
	rows, err := f.q.ListTrackerOutbox(context.Background(), db.ListTrackerOutboxParams{ParkedAfter: 1000, MaxRows: 1000})
	if err != nil {
		t.Fatal(err)
	}
	return rows
}

func (f *fixture) setRole(t *testing.T, userID int64, role string) {
	t.Helper()
	if err := f.q.UpdateMembershipRole(context.Background(), db.UpdateMembershipRoleParams{UserID: userID, TenantID: f.tenant.ID, Role: role}); err != nil {
		t.Fatal(err)
	}
}

// failMember makes the fake answer status for every call about one member.
func failMember(f *fixture, userID int64, status int) {
	f.fake.FailPath(trackerapi.MemberPath(f.tenant.ID, userID), status)
}

// A change the tracker refuses holds the outbox in order, while the events
// are still read. The fifth refusal drops a role change, and the changes
// after it go.
func TestIntegrationTrackerSync_ARefusedRoleChangeIsDroppedAfterFiveTries(t *testing.T) {
	f := newFixture(t)
	other := testutil.SeedUserWithRole(t, f.q, f.tenant.ID, "other@test.com", "pw", "linguist")
	f.setRole(t, f.reporter.ID, "admin")
	f.setRole(t, other.ID, "admin")
	failMember(f, f.reporter.ID, http.StatusBadRequest)
	f.fake.AddEvent(event(t, 1, trackerapi.EventIssueUpdated, f.tenant.ID, 3,
		trackerapi.EventPayload{ReporterID: f.owner.ID, Title: "T", CreatedAt: time.Now(), Reason: "Hi"}))
	otherPath := trackerapi.MemberPath(f.tenant.ID, other.ID)
	for i := range 4 {
		if err := f.sync(t); err == nil {
			t.Fatalf("run %d: a refused change was not reported", i+1)
		}
		if n := len(f.fake.CallsTo(http.MethodPut, otherPath)); n != 0 {
			t.Fatalf("run %d: a later change overtook the refused one", i+1)
		}
	}
	if n := len(f.bells(t)); n != 1 {
		t.Errorf("%d bells: the events were not read while the outbox waited", n)
	}
	if rows := f.outboxRows(t); len(rows) != 2 || rows[0].Attempts != 4 {
		t.Fatalf("outbox = %+v, want the refused change at 4 tries and the later one", rows)
	}
	_ = f.sync(t) //nolint:errcheck // the fifth refusal is the point
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if n := len(f.fake.CallsTo(http.MethodPut, otherPath)); n != 1 {
		t.Errorf("the later change went %d times after the drop", n)
	}
	if rows := f.outboxRows(t); len(rows) != 0 {
		t.Errorf("outbox = %+v, want empty", rows)
	}
}

// A removal the tracker keeps refusing is parked, never dropped, and counted
// for the alert; the changes after it go.
func TestIntegrationTrackerSync_ARefusedRemovalIsParked(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	if err := f.q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: f.reporter.ID, TenantID: f.tenant.ID}); err != nil {
		t.Fatal(err)
	}
	f.setRole(t, f.owner.ID, "admin")
	failMember(f, f.reporter.ID, http.StatusBadRequest)
	for range 6 {
		_ = f.sync(t) //nolint:errcheck // the refusal is the point
	}
	rows := f.outboxRows(t)
	if len(rows) != 1 || rows[0].Kind != "member_removed" || rows[0].Attempts != 5 {
		t.Errorf("outbox = %+v, want the removal parked at 5 tries", rows)
	}
	if n := len(f.fake.CallsTo(http.MethodPut, trackerapi.MemberPath(f.tenant.ID, f.owner.ID))); n != 1 {
		t.Errorf("the change after the parked removal went %d times", n)
	}
	if v := promtest.ToFloat64(tracker.NewCollector(f.q)); v != 1 {
		t.Errorf("parked = %v, want 1", v)
	}
}

// A tracker that does not answer never costs a change a try: the outbox
// waits in order however long it is down.
func TestIntegrationTrackerSync_ADownTrackerCostsNoTry(t *testing.T) {
	f := newFixture(t)
	f.setRole(t, f.reporter.ID, "admin")
	failMember(f, f.reporter.ID, http.StatusInternalServerError)
	for range 7 {
		_ = f.sync(t) //nolint:errcheck // the failure is the point
	}
	if rows := f.outboxRows(t); len(rows) != 1 || rows[0].Attempts != 0 {
		t.Errorf("outbox = %+v, want the change kept at 0 tries", rows)
	}
}

// Without access, a removal waits however old it gets; an old role change goes.
func TestIntegrationTrackerSync_RemovalsAreNeverPruned(t *testing.T) {
	f := newFixture(t)
	ctx := context.Background()
	f.setRole(t, f.owner.ID, "admin")
	if err := f.q.DeleteMembership(ctx, db.DeleteMembershipParams{UserID: f.reporter.ID, TenantID: f.tenant.ID}); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE tracker_outbox SET created_at = now() - interval '60 days'`); err != nil {
		t.Fatal(err)
	}
	if err := f.q.DeleteAppStoreConnection(ctx); err != nil {
		t.Fatal(err)
	}
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	rows := f.outboxRows(t)
	if len(rows) != 1 || rows[0].Kind != "member_removed" {
		t.Errorf("outbox = %+v, want only the removal", rows)
	}
}

// A server that names no tracker drops its role changes but keeps a removal
// and an org delete: a tracker named later must still forget them.
func TestIntegrationTrackerSync_NoTrackerKeepsOnlyRemovals(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	t.Cleanup(cleanup)
	_, svc, _ := apptest.NewTestRouterWithTracker(t, pool, nil, "", nil)
	tenant := testutil.SeedTenant(t, q, "Acme")
	u := testutil.SeedUserWithRole(t, q, tenant.ID, "a@test.com", "pw", "linguist")
	if err := q.UpdateMembershipRole(context.Background(), db.UpdateMembershipRoleParams{UserID: u.ID, TenantID: tenant.ID, Role: "admin"}); err != nil {
		t.Fatal(err)
	}
	if err := tracker.NewSyncer(svc, nil, tracker.NewPoolLocker(pool)).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if err := q.DeleteMembership(context.Background(), db.DeleteMembershipParams{UserID: u.ID, TenantID: tenant.ID}); err != nil {
		t.Fatal(err)
	}
	other := testutil.SeedTenant(t, q, "Gone")
	if _, err := pool.Exec(context.Background(), `DELETE FROM tenants WHERE id = $1`, other.ID); err != nil {
		t.Fatal(err)
	}
	if err := tracker.NewSyncer(svc, nil, tracker.NewPoolLocker(pool)).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tracker_outbox WHERE kind = 'member_role'`); n != 0 {
		t.Errorf("%d role changes kept on a server with no tracker", n)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tracker_outbox WHERE kind <> 'member_role'`); n != 2 {
		t.Errorf("%d removals and org deletes kept, want 2", n)
	}
}

// Two runs never overlap: the second finds the first holding the lock and
// does nothing.
func TestIntegrationTrackerSync_RunsDoNotOverlap(t *testing.T) {
	f := newFixture(t)
	locker := tracker.NewPoolLocker(f.pool)
	unlock, ok, err := locker.TryLock(context.Background())
	if err != nil || !ok {
		t.Fatalf("lock = %v, %v", ok, err)
	}
	f.setRole(t, f.reporter.ID, "admin")
	if err := tracker.NewSyncer(f.svc, nil, locker).Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if n := len(f.fake.Calls()); n != 0 {
		t.Errorf("a second run made %d calls while the first held the lock", n)
	}
	unlock()
	if err := f.sync(t); err != nil {
		t.Fatal(err)
	}
	if n := len(f.fake.Calls()); n == 0 {
		t.Error("the run after the lock was released did nothing")
	}
}

// failingOnce fails its first Send, then works. It counts the event
// receipts present at each Send.
type failingOnce struct {
	tracker.Notifier
	f        *fixture
	failed   bool
	receipts []int
}

func (n *failingOnce) Send(ctx context.Context, e notification.Event) error {
	var c int
	if err := n.f.pool.QueryRow(ctx, "SELECT count(*) FROM tracker_event_receipts").Scan(&c); err != nil {
		return err
	}
	n.receipts = append(n.receipts, c)
	if !n.failed {
		n.failed = true
		return errors.New("mail store down")
	}
	return n.Notifier.Send(ctx, e)
}

// An event is recorded only once told, so one whose telling failed is told
// on the next run, never lost. Only a run that succeeds marks the sync
// healthy.
func TestIntegrationTrackerSync_FailedTellingIsRetold(t *testing.T) {
	f := newFixture(t)
	f.fake.AddEvent(event(t, 1, trackerapi.EventIssueUpdated, f.tenant.ID, 3,
		trackerapi.EventPayload{ReporterID: f.reporter.ID, Title: "T", CreatedAt: time.Now(), Reason: "Hi"}))
	n := &failingOnce{f: f, Notifier: notification.NewService(f.q, &notification.RecordingSender{
		Next: &notification.ConsoleSender{}, Outbox: f.outbox})}
	// The gauge is shared by the package's tests: zero it to see the start.
	tracker.SyncLastSuccess.Set(0)
	syncer := tracker.NewSyncer(f.svc, n, tracker.NewPoolLocker(f.pool))
	before := promtest.ToFloat64(tracker.SyncLastSuccess)
	if before == 0 {
		t.Error("a new syncer did not start the last-success clock")
	}
	if err := syncer.Sync(context.Background()); err == nil {
		t.Fatal("a failed telling was not reported")
	}
	if got := promtest.ToFloat64(tracker.SyncLastSuccess); got != before {
		t.Errorf("last success = %v after a failed run, want %v", got, before)
	}
	if err := syncer.Sync(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := f.bells(t); len(got) != 1 {
		t.Errorf("bells = %+v, want the event told once", got)
	}
	if len(n.receipts) != 2 || n.receipts[0] != 0 || n.receipts[1] != 0 {
		t.Errorf("receipts at each telling = %v, want none before the event is told", n.receipts)
	}
	if after := promtest.ToFloat64(tracker.SyncLastSuccess); after <= before {
		t.Errorf("last success = %v, want it moved past %v", after, before)
	}
}
