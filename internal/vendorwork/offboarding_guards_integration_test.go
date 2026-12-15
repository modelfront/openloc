package vendorwork_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/testutil"
	"openloc/internal/workflow"
)

// translationDoneByVendor makes the fixture's Translation step done by the
// vendor's linguist and Review the job's current step, held by the client's
// own linguist, so a reject reopens the vendor's step.
func (f vendorFixture) translationDoneByVendor(t *testing.T) {
	t.Helper()
	ctx := context.Background()
	for _, stmt := range []struct {
		sql  string
		args []any
	}{
		{`UPDATE job_step_assignments SET status = 'completed', completed_at = now(), vendor_tenant_id = $1, assigned_to = $2 WHERE id = $3`,
			[]any{f.vendor.ID, f.vLing.ID, f.translation}},
		{`UPDATE job_step_assignments SET status = 'in_progress', started_at = now(), assigned_to = $1 WHERE id = $2`,
			[]any{f.inLinguist.ID, f.review}},
		{`UPDATE jobs SET current_step_id = $1 WHERE id = $2`, []any{f.review, f.job.ID}},
	} {
		if _, err := f.pool.Exec(ctx, stmt.sql, stmt.args...); err != nil {
			t.Fatal(err)
		}
	}
}

func (f vendorFixture) reject(t *testing.T) {
	t.Helper()
	want(t, "reject", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID),
		map[string]any{"reason": "again", "to_step_id": f.translation}), http.StatusOK)
}

// Sending a job back to a step a now-disabled vendor linguist did puts the
// reopened task in the vendor's queue, not on the person who cannot open it.
func TestIntegrationRejectSkipsADisabledVendorMember(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	want(t, "disable", f.as(t, f.vAdmin, f.vendor, "admin", "POST", fmt.Sprintf("/api/members/%d/disable", f.vLing.ID), nil), http.StatusOK)

	f.reject(t)
	if a := f.task(t, f.translation); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("reopened task: status %s person %v vendor %v, want in progress in the vendor's queue", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// Sending a job back to a step a disabled vendor org did reopens it with
// the client, nobody on it: a disabled vendor gets no work.
func TestIntegrationRejectSkipsADisabledVendorOrg(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	want(t, "disable vendor", f.as(t, f.owner, f.client, "owner", "PUT", fmt.Sprintf("/api/vendor-orgs/%d/status", f.vendor.ID), map[string]any{"status": "disabled", "note": "contract ended"}), http.StatusOK)

	f.reject(t)
	if a := f.task(t, f.translation); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("reopened task: status %s person %v vendor %v, want in progress with the client, nobody on it", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// A disable by an admin whose own access went off while the request ran is
// refused, and the target stays enabled: the tenant gate passed the request,
// so the rule lives in the transaction, on the locked row. Disabled: two
// admins who disable each other at the same moment leave one enabled.
// Removed: the lock finds no row of theirs. Demoted: the locked row's live
// role decides, not the role the request started with.
func TestIntegrationStaleAdminCannotDisable(t *testing.T) {
	f := newVendorFixture(t)
	for _, c := range []struct{ name, sql string }{
		{"disabled", `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE tenant_id = $1 AND user_id = $2`},
		{"removed", `DELETE FROM memberships WHERE tenant_id = $1 AND user_id = $2`},
		{"demoted", `UPDATE memberships SET role = 'linguist' WHERE tenant_id = $1 AND user_id = $2`},
	} {
		t.Run(c.name, func(t *testing.T) {
			admin := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, c.name+"-admin@vendor.test", "pw", "admin")
			if _, err := f.pool.Exec(context.Background(), c.sql, f.vendor.ID, admin.ID); err != nil {
				t.Fatal(err)
			}
			_, err := auth.DisableMember(context.Background(), f.pool,
				auth.MemberActor{TenantID: f.vendor.ID, UserID: admin.ID, Role: "admin"}, f.vPM.ID)
			var rule auth.MemberRuleError
			if !errors.As(err, &rule) || rule.Status != http.StatusConflict {
				t.Fatalf("disable by a %s admin: %v, want a 409 rule error", c.name, err)
			}
			if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND disabled_at IS NULL`, f.vendor.ID, f.vPM.ID); n != 1 {
				t.Error("the target was disabled anyway")
			}
		})
	}
}

// A task cannot go to a vendor its client turned off, even when the check
// before the write passed: the write itself refuses.
func TestIntegrationAssignToDisabledVendorRefused(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	err := workflow.AssignToVendor(context.Background(), f.q, f.review, "pending", f.vendor.ID)
	if _, ok := httputil.AsClientError(err); !ok {
		t.Fatalf("assign to a disabled vendor: %v, want a client error", err)
	}
	if a := f.task(t, f.review); a.VendorTenantID != nil {
		t.Errorf("task went to the disabled vendor %v", *a.VendorTenantID)
	}
}

// lockedTx opens a transaction that holds a lock the test chooses, for the
// race tests: the code under test runs in a goroutine and must wait on it.
func (f vendorFixture) lockedTx(t *testing.T, sql string, args ...any) pgx.Tx {
	t.Helper()
	tx, err := f.pool.Begin(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = tx.Rollback(context.Background()) })
	if _, err := tx.Exec(context.Background(), sql, args...); err != nil {
		t.Fatal(err)
	}
	return tx
}

func commit(t *testing.T, tx pgx.Tx) {
	t.Helper()
	if err := tx.Commit(context.Background()); err != nil {
		t.Fatal(err)
	}
}

// Two admins disabling each other at the same moment: the second waits on
// the first's lock, then sees its own access gone and disables nobody.
func TestIntegrationCrossingDisablesLeaveAnAdmin(t *testing.T) {
	f := newVendorFixture(t)
	second := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "second-admin@vendor.test", "pw", "admin")
	tx := f.lockedTx(t, `SELECT 1 FROM memberships WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`, f.vendor.ID, f.vAdmin.ID)

	done := make(chan error, 1)
	go func() {
		_, err := auth.DisableMember(context.Background(), f.pool,
			auth.MemberActor{TenantID: f.vendor.ID, UserID: f.vAdmin.ID, Role: "admin"}, second.ID)
		done <- err
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	// The other admin's disable of this one commits first.
	if _, err := tx.Exec(context.Background(),
		`UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, f.vAdmin.ID); err != nil {
		t.Fatal(err)
	}
	commit(t, tx)

	var rule auth.MemberRuleError
	if err := <-done; !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("the crossing disable: %v, want a 409 rule error", err)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND disabled_at IS NULL`, f.vendor.ID, second.ID); n != 1 {
		t.Error("both admins ended disabled")
	}
}

// An assignment racing the client turning the vendor off: it waits for the
// disable, then is refused, and the task does not go to the disabled vendor.
func TestIntegrationAssignRacingVendorDisable(t *testing.T) {
	f := newVendorFixture(t)
	tx := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST",
			fmt.Sprintf("/api/jobs/%d/workflow/steps/%d/assign", f.job.ID, f.review), map[string]any{"vendor_org_id": f.vendor.ID})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	want(t, "the racing assignment", <-done, http.StatusBadRequest)
	if a := f.task(t, f.review); a.VendorTenantID != nil {
		t.Errorf("the task went to the disabled vendor %d", *a.VendorTenantID)
	}
}

// The write itself waits for a disable running now, without the check in
// front of it: a caller that checked earlier cannot slip a task in.
func TestIntegrationAssignToVendorWaitsForDisable(t *testing.T) {
	f := newVendorFixture(t)
	tx := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)

	done := make(chan error, 1)
	go func() { done <- workflow.AssignToVendor(context.Background(), f.q, f.review, "pending", f.vendor.ID) }()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	if _, ok := httputil.AsClientError(<-done); !ok {
		t.Fatal("the write gave the task to the vendor turned off meanwhile")
	}
	if a := f.task(t, f.review); a.VendorTenantID != nil {
		t.Errorf("the task went to the disabled vendor %d", *a.VendorTenantID)
	}
}

// A bulk assignment from the Tasks tab racing the client turning the vendor
// off: it waits for the disable, then is refused as a vendor that is not
// usable, and no task, History entry or notice follows.
func TestIntegrationBulkAssignRacingVendorDisable(t *testing.T) {
	f := newVendorFixture(t)
	tx := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", f.project.ID),
			map[string]any{"task_ids": []int64{f.translation, f.review}, "vendor_org_id": f.vendor.ID})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	r := <-done
	want(t, "the racing bulk assignment", r, http.StatusBadRequest)
	if !strings.Contains(r.body, auth.ErrNotClientVendor) {
		t.Errorf("the refusal says %s, want %q", r.body, auth.ErrNotClientVendor)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM job_step_assignments WHERE vendor_tenant_id = $1`, f.vendor.ID); n != 0 {
		t.Errorf("%d tasks went to the disabled vendor", n)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM project_events WHERE project_id = $1 AND event_type = 'workflow.step_assigned'`, f.project.ID); n != 0 {
		t.Errorf("%d assignment History entries for a refused request", n)
	}
	testutil.Settle()
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM notifications WHERE tenant_id = $1`, f.vendor.ID); n != 0 {
		t.Errorf("the disabled vendor got %d notices", n)
	}
}

// A bulk assignment to a vendor holds the vendor before it waits for its
// tasks, the order a disable takes them in: a disable started while the
// assignment waits cannot take the vendor, so the two never deadlock.
func TestIntegrationBulkAssignLocksVendorBeforeTasks(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	tasks := f.lockedTx(t, `SELECT 1 FROM job_step_assignments WHERE id = $1 FOR UPDATE`, f.translation)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/projects/%d/tasks/assign", f.project.ID),
			map[string]any{"task_ids": []int64{f.translation, f.review}, "vendor_org_id": f.vendor.ID})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tasks))

	disable := f.lockedTx(t, `SET LOCAL lock_timeout = '300ms'`)
	_, err := disable.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)
	var pgErr *pgconn.PgError
	if !errors.As(err, &pgErr) || pgErr.Code != "55P03" {
		t.Errorf("a disable while an assignment to the vendor waited for its tasks: %v, want a lock timeout (55P03)", err)
	}
	if err := disable.Rollback(ctx); err != nil {
		t.Fatal(err)
	}
	commit(t, tasks)
	want(t, "the waiting bulk assignment", <-done, http.StatusOK)
}

// A reject racing a disable of the vendor waits for it, then reopens the
// step with the client, nobody on it.
func TestIntegrationRejectRacingVendorDisable(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	tx := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID),
			map[string]any{"reason": "again", "to_step_id": f.translation})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	want(t, "the racing reject", <-done, http.StatusOK)
	if a := f.task(t, f.translation); a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("reopened task: person %v vendor %v, want the client's with nobody on it", a.AssignedTo, a.VendorTenantID)
	}
}

// Moving a job on never starts a step in the queue of a vendor its client
// turned off (a step a reject reset, still naming the vendor): it starts
// with the client, nobody on it.
func TestIntegrationAdvanceSkipsADisabledVendor(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	if _, err := f.pool.Exec(ctx, `UPDATE job_step_assignments SET vendor_tenant_id = $1, assigned_to = $2 WHERE id = $3`,
		f.vendor.ID, f.vLing.ID, f.review); err != nil {
		t.Fatal(err)
	}
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	want(t, "advance", f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{}), http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("next step: status %s person %v vendor %v, want in progress with the client, nobody on it", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// Nobody holds a task of a vendor its client turned off, and a disabled
// member holds none of their vendor's: the rule every assignee path asks.
func TestIntegrationMayHoldTaskRefusesDisabledVendorsAndMembers(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	may := func() bool {
		ok, err := auth.MayHoldTask(ctx, f.q, f.client.ID, &f.vendor.ID, f.vLing.ID)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !may() {
		t.Fatal("an enabled member of an enabled vendor may not hold its task")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	if may() {
		t.Error("a member of a disabled vendor may hold its task")
	}
	if _, err := f.pool.Exec(ctx, `UPDATE tenants SET vendor_disabled_at = NULL WHERE id = $1`, f.vendor.ID); err != nil {
		t.Fatal(err)
	}
	if ok, err := auth.MayHoldTask(ctx, f.q, f.client.ID, &f.vendor.ID, f.vDisabled.ID); err != nil || ok {
		t.Errorf("a disabled member may hold the vendor's task: %v %v", ok, err)
	}
}

// An admin who removes the admin disabling them at the same moment removes
// nobody once that disable commits: the org keeps an enabled admin.
func TestIntegrationRemoveCrossingADisableLeavesAnAdmin(t *testing.T) {
	f := newVendorFixture(t)
	second := testutil.SeedUserWithRole(t, f.q, f.vendor.ID, "second-admin@vendor.test", "pw", "admin")
	tx := f.lockedTx(t, `SELECT 1 FROM memberships WHERE tenant_id = $1 AND user_id = $2 FOR UPDATE`, f.vendor.ID, second.ID)

	done := make(chan error, 1)
	go func() {
		done <- auth.RemoveMember(context.Background(), f.pool,
			auth.MemberActor{TenantID: f.vendor.ID, UserID: second.ID, Role: "admin"}, f.vAdmin.ID)
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	// The first admin's disable of the second commits first.
	if _, err := tx.Exec(context.Background(),
		`UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, second.ID); err != nil {
		t.Fatal(err)
	}
	commit(t, tx)

	var rule auth.MemberRuleError
	if err := <-done; !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("the crossing remove: %v, want a 409 rule error", err)
	}
	if n := testutil.CountRows(t, f.pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND disabled_at IS NULL`, f.vendor.ID, f.vAdmin.ID); n != 1 {
		t.Error("the org lost its last enabled admin")
	}
}

// A reject racing a vendor admin disabling the reopened step's person waits
// for it, then puts the step in the vendor's queue, not on that person.
func TestIntegrationRejectRacingMemberDisable(t *testing.T) {
	f := newVendorFixture(t)
	f.translationDoneByVendor(t)
	tx := f.lockedTx(t, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE tenant_id = $1 AND user_id = $2`, f.vendor.ID, f.vLing.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/reject", f.job.ID),
			map[string]any{"reason": "again", "to_step_id": f.translation})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	want(t, "the racing reject", <-done, http.StatusOK)
	if a := f.task(t, f.translation); a.AssignedTo != nil || a.VendorTenantID == nil || *a.VendorTenantID != f.vendor.ID {
		t.Errorf("reopened task: person %v vendor %v, want the vendor's queue", a.AssignedTo, a.VendorTenantID)
	}
}

// Moving a job on while the client turns off the next step's default vendor
// waits for that, then starts the step with the client, nobody on it.
func TestIntegrationAdvanceRacingVendorDisable(t *testing.T) {
	f := newVendorFixture(t)
	if _, err := f.pool.Exec(context.Background(), `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	tx := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, f.vendor.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, tx))
	commit(t, tx)

	want(t, "the racing advance", <-done, http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("next step: status %s person %v vendor %v, want in progress with the client, nobody on it", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}

// The next step's default vendor changes while Advance waits for the job
// lock, and the client is turning the new vendor off: Advance waits for that
// disable too, then starts the step with the client, nobody on it.
func TestIntegrationAdvanceRacingDefaultChangeAndDisable(t *testing.T) {
	f := newVendorFixture(t)
	ctx := context.Background()
	other := testutil.SeedVendorTenant(t, f.q, f.client.ID, "Vendor Z")
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, f.vendor.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	jobLock := f.lockedTx(t, `SELECT 1 FROM jobs WHERE id = $1 FOR UPDATE`, f.job.ID)

	done := make(chan *testRec, 1)
	go func() {
		done <- f.as(t, f.owner, f.client, "owner", "POST", fmt.Sprintf("/api/jobs/%d/workflow/advance", f.job.ID), map[string]any{})
	}()
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, jobLock))
	if _, err := f.pool.Exec(ctx, `UPDATE workflow_steps SET default_vendor_tenant_id = $1 WHERE id = $2`, other.ID, f.reviewStep); err != nil {
		t.Fatal(err)
	}
	disable := f.lockedTx(t, `UPDATE tenants SET vendor_disabled_at = now() WHERE id = $1`, other.ID)
	commit(t, jobLock)
	testutil.WaitBlockedBy(t, f.pool, testutil.BackendPID(t, disable))
	commit(t, disable)

	want(t, "the racing advance", <-done, http.StatusOK)
	if a := f.task(t, f.review); a.Status != "in_progress" || a.AssignedTo != nil || a.VendorTenantID != nil {
		t.Errorf("next step: status %s person %v vendor %v, want in progress with the client, nobody on it", a.Status, a.AssignedTo, a.VendorTenantID)
	}
}
