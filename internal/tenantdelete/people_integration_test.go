package tenantdelete_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tenantdelete"
	"openloc/internal/testutil"
)

// markWithPeople closes tenantID as every organization delete does, and
// returns how many people were listed.
func markWithPeople(t *testing.T, pool *pgxpool.Pool, tenantID int64) int64 {
	t.Helper()
	n, err := tenantdelete.NewCloser(pool, nil).Close(context.Background(), tenantID)
	if err != nil {
		t.Fatalf("Close: %v", err)
	}
	return n
}

func userGone(t *testing.T, q db.Querier, id int64) bool {
	t.Helper()
	_, err := q.GetUser(context.Background(), id)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		t.Fatalf("get user %d: %v", id, err)
	}
	return errors.Is(err, pgx.ErrNoRows)
}

func listedPeople(t *testing.T, pool *pgxpool.Pool) int64 {
	t.Helper()
	return testutil.CountRows(t, pool, `SELECT count(*) FROM tenant_delete_people`)
}

// A listed person who joins another organization before the erase keeps
// their account and that membership; the others listed are erased.
func TestIntegrationDeleteTenant_PersonWhoJoinedElsewhereIsKept(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	orgID, ownerID := seedOrg(t, pool, q, "going", 0, 0, 0)
	otherID, _ := seedOrg(t, pool, q, "staying", 0, 0, 0)
	leaving := testutil.SeedIdentity(t, q, "leaving@example.com")
	joiner := testutil.SeedIdentity(t, q, "joiner@example.com")
	testutil.SeedMembership(t, q, leaving.ID, orgID, "linguist")
	testutil.SeedMembership(t, q, joiner.ID, orgID, "linguist")

	if n := markWithPeople(t, pool, orgID); n != 3 {
		t.Fatalf("listed %d people, want 3", n)
	}
	testutil.SeedMembership(t, q, joiner.ID, otherID, "linguist")

	if err := tenantdelete.New(pool, nil, nil).Delete(ctx, orgID); err != nil {
		t.Fatalf("Delete: %v", err)
	}
	if !userGone(t, q, leaving.ID) || !userGone(t, q, ownerID) {
		t.Error("a listed person who belongs nowhere else was not erased")
	}
	kept, err := q.GetUser(ctx, joiner.ID)
	if err != nil {
		t.Fatalf("the person who joined another organization was erased: %v", err)
	}
	if kept.Email != joiner.Email || !kept.IsActive {
		t.Errorf("kept person = %q active %v, want %q active", kept.Email, kept.IsActive, joiner.Email)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships WHERE user_id = $1 AND tenant_id = $2`, joiner.ID, otherID); n != 1 {
		t.Errorf("the new membership is gone (%d rows)", n)
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
}

// People still listed for an organization whose row is already gone (a
// delete that stopped after the row, or one run by an older version) are
// queued by the sweep and erased by the delete it queues.
func TestIntegrationDeleteTenant_SweepFinishesPeopleLeftBehind(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	orgID, ownerID := seedOrg(t, pool, q, "half-gone", 0, 0, 0)
	if n := markWithPeople(t, pool, orgID); n != 1 {
		t.Fatalf("listed %d people, want 1", n)
	}
	if err := q.DeleteTenant(ctx, orgID); err != nil {
		t.Fatal(err)
	}

	rec := &taskRecorder{}
	if err := tenantdelete.New(pool, rec, nil).HandleSweep(ctx, tenantdelete.NewSweepTask()); err != nil {
		t.Fatalf("HandleSweep: %v", err)
	}
	if len(rec.tasks) != 1 || string(rec.tasks[0].Payload()) != fmt.Sprintf(`{"tenant_id":%d}`, orgID) {
		t.Fatalf("sweep queued %d tasks, want the delete of %d", len(rec.tasks), orgID)
	}
	if err := tenantdelete.New(pool, nil, nil).Handle(ctx, rec.tasks[0]); err != nil {
		t.Fatalf("Handle: %v", err)
	}
	if !userGone(t, q, ownerID) {
		t.Error("the person left on the list was not erased")
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
}

// A person in two organizations deleted with their people one after the
// other, and in the first one's test and vendor organizations, is listed with
// the second and fully deleted once the first is gone: an organization being
// deleted, with its test and vendor organizations, is no other organization,
// and its work must not leave the person behind as a stub.
func TestIntegrationDeleteTenant_PersonOfTwoDeletedOrgsIsErased(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	firstID, _ := seedOrg(t, pool, q, "first", 1, 0, 0)
	secondID, _ := seedOrg(t, pool, q, "second", 0, 0, 0)
	firstTest := testutil.SeedTenant(t, q, "first test")
	if _, err := pool.Exec(ctx, `UPDATE tenants SET test_of = $2 WHERE id = $1`, firstTest.ID, firstID); err != nil {
		t.Fatal(err)
	}
	firstVendor := testutil.SeedVendorTenant(t, q, firstID, "first vendor")
	shared := testutil.SeedIdentity(t, q, "shared@example.com")
	for _, id := range []int64{firstID, firstTest.ID, firstVendor.ID, secondID} {
		testutil.SeedMembership(t, q, shared.ID, id, "linguist")
	}
	// Their work in the first org refuses the delete of their row while it
	// is there.
	tag, err := pool.Exec(ctx, `
		UPDATE translations tr SET edited_by = $1 FROM segments s, files f, projects p
		WHERE s.id = tr.segment_id AND f.id = s.file_id AND p.id = f.project_id AND p.tenant_id = $2`, shared.ID, firstID)
	if err != nil || tag.RowsAffected() == 0 {
		t.Fatalf("seed the person's translations: %v (%d rows)", err, tag.RowsAffected())
	}

	markWithPeople(t, pool, firstID) // the second org still counts here
	markWithPeople(t, pool, secondID)
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM tenant_delete_people WHERE tenant_id = $1 AND user_id = $2`, secondID, shared.ID); n != 1 {
		t.Fatalf("the person is not listed with the second org (%d rows)", n)
	}

	d := tenantdelete.New(pool, nil, nil)
	// The second delete runs first, while the first org, its test org and the
	// person's work there are still in place: the person waits.
	if err := d.Delete(ctx, secondID); err != nil {
		t.Fatalf("Delete second: %v", err)
	}
	waiting, err := q.GetUser(ctx, shared.ID)
	if err != nil || waiting.Email != shared.Email {
		t.Fatalf("the person did not wait for the first org (%+v, %v)", waiting, err)
	}
	if err := d.Delete(ctx, firstID); err != nil {
		t.Fatalf("Delete first: %v", err)
	}
	// What the sweep queues next: the second org is gone, the person is listed.
	if err := d.Delete(ctx, secondID); err != nil {
		t.Fatalf("Delete second again: %v", err)
	}
	if !userGone(t, q, shared.ID) {
		t.Error("the person of both deleted organizations was kept or left as a stub")
	}
	if n := listedPeople(t, pool); n != 0 {
		t.Errorf("%d people still listed, want 0", n)
	}
}

// A listed person whose join to another organization is in flight when the
// erase reaches them keeps their account and the new membership: the erase
// waits for the join, then sees it.
func TestIntegrationDeleteTenant_JoinDuringTheEraseKeepsThePerson(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	orgID, _ := seedOrg(t, pool, q, "going", 0, 0, 0)
	otherID, _ := seedOrg(t, pool, q, "staying", 0, 0, 0)
	joiner := testutil.SeedIdentity(t, q, "joiner@example.com")
	testutil.SeedMembership(t, q, joiner.ID, orgID, "linguist")
	markWithPeople(t, pool, orgID)

	join, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = join.Rollback(ctx) }()
	if _, err := join.Exec(ctx, `INSERT INTO memberships (user_id, tenant_id, role) VALUES ($1, $2, 'linguist')`, joiner.ID, otherID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() { done <- tenantdelete.New(pool, nil, nil).Delete(ctx, orgID) }()
	deadline := time.Now().Add(10 * time.Second)
	for {
		var waiting int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity
			WHERE datname = current_database() AND wait_event_type = 'Lock'`).Scan(&waiting); err != nil {
			t.Fatal(err)
		}
		if waiting > 0 {
			break
		}
		if time.Now().After(deadline) {
			t.Fatal("the erase never waited for the join")
		}
		time.Sleep(20 * time.Millisecond)
	}
	if err := join.Commit(ctx); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatalf("Delete: %v", err)
	}
	kept, err := q.GetUser(ctx, joiner.ID)
	if err != nil || kept.Email != joiner.Email || !kept.IsActive {
		t.Fatalf("the person who joined during the erase was erased (%+v, %v)", kept, err)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships WHERE user_id = $1 AND tenant_id = $2`, joiner.ID, otherID); n != 1 {
		t.Errorf("the new membership is gone (%d rows)", n)
	}
}
