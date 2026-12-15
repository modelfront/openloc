package auth_test

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"openloc/internal/auth"
	"openloc/internal/database"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// An admin starts to disable or enable a linguist while the owner makes that
// linguist an admin. The admin's change waits for the owner's row lock, then
// reads the new role, and the rank rule refuses it: an admin never turns
// another admin's access off or on.
func TestIntegrationCustomerMemberAccess_RankOnLockedRole(t *testing.T) {
	for _, c := range []struct {
		verb          string
		startDisabled bool
		run           func(context.Context, database.TxBeginner, auth.MemberActor, int64) error
	}{
		{"disable", false, func(ctx context.Context, b database.TxBeginner, a auth.MemberActor, id int64) error {
			_, err := auth.DisableMember(ctx, b, a, id)
			return err
		}},
		{"enable", true, auth.EnableMember},
	} {
		t.Run(c.verb, func(t *testing.T) {
			pool, q, cleanup := testutil.SetupTestDB(t)
			defer cleanup()
			ctx := context.Background()
			o := newCustomerOrg(t, q)
			if c.startDisabled {
				if _, err := pool.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
					WHERE tenant_id = $1 AND user_id = $2`, o.tenant.ID, o.linguist.ID); err != nil {
					t.Fatal(err)
				}
			}

			promote, err := pool.Begin(ctx)
			if err != nil {
				t.Fatal(err)
			}
			defer func() { _ = promote.Rollback(ctx) }()
			if _, err := promote.Exec(ctx, `UPDATE memberships SET role = 'admin' WHERE tenant_id = $1 AND user_id = $2`,
				o.tenant.ID, o.linguist.ID); err != nil {
				t.Fatal(err)
			}

			done := make(chan error, 1)
			actor := auth.MemberActor{TenantID: o.tenant.ID, UserID: o.admin.ID, Role: auth.RoleAdmin}
			go func() { done <- c.run(ctx, pool, actor, o.linguist.ID) }()
			testutil.WaitFor(t, func() bool { return testutil.LockWaiters(t, pool) > 0 }, c.verb+" waits for the owner's change")
			if err := promote.Commit(ctx); err != nil {
				t.Fatal(err)
			}

			err = <-done
			var rule auth.MemberRuleError
			if !errors.As(err, &rule) || rule.Status != http.StatusForbidden {
				t.Fatalf("%s after the promotion = %v, want a 403 rank refusal", c.verb, err)
			}
			if n := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships
				WHERE tenant_id = $1 AND user_id = $2 AND (disabled_at IS NOT NULL) = $3`,
				o.tenant.ID, o.linguist.ID, c.startDisabled); n != 1 {
				t.Errorf("the new admin's access changed")
			}
		})
	}
}

// The owner disables an admin while another admin demotes that admin to
// linguist. The demote waits for the owner's row lock, then sees a disabled
// admin, and the rank rule for a disabled member refuses it: otherwise the
// admin could demote, then enable, someone only the owner may enable.
func TestIntegrationCustomerRoleChange_WaitsForADisable(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	o := newCustomerOrg(t, q)

	disable, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = disable.Rollback(ctx) }()
	if _, err := disable.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
		WHERE tenant_id = $1 AND user_id = $2`, o.tenant.ID, o.admin2.ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan int, 1)
	go func() {
		done <- testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", o.admin2.ID),
			map[string]string{"role": auth.RoleLinguist}, o.admin.ID, o.tenant.ID, auth.RoleAdmin).Code
	}()
	testutil.WaitFor(t, func() bool { return testutil.LockWaiters(t, pool) > 0 }, "the demote waits for the disable")
	if err := disable.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if code := <-done; code != http.StatusForbidden {
		t.Errorf("demote after the disable = %d, want 403", code)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND role = 'admin'`,
		o.tenant.ID, o.admin2.ID); n != 1 {
		t.Error("the disabled admin was demoted")
	}
}

// The owner disables an admin while that admin's role change waits for the
// lock. Once the disable commits, the change is refused: the role it acts with
// is read from the actor's locked row, not from the request.
func TestIntegrationCustomerRoleChange_ActorDisabledMeanwhile(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	ctx := context.Background()
	router := apptest.NewTestRouter(pool)
	o := newCustomerOrg(t, q)

	disable, err := pool.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = disable.Rollback(ctx) }()
	if _, err := disable.Exec(ctx, `UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded'
		WHERE tenant_id = $1 AND user_id = $2`, o.tenant.ID, o.admin.ID); err != nil {
		t.Fatal(err)
	}

	done := make(chan int, 1)
	go func() {
		done <- testutil.DoRequestWithRole(t, router, http.MethodPut, fmt.Sprintf("/api/members/%d/role", o.linguist.ID),
			map[string]string{"role": auth.RoleAdmin}, o.admin.ID, o.tenant.ID, auth.RoleAdmin).Code
	}()
	testutil.WaitFor(t, func() bool { return testutil.LockWaiters(t, pool) > 0 }, "the role change waits for the disable")
	if err := disable.Commit(ctx); err != nil {
		t.Fatal(err)
	}

	if code := <-done; code != http.StatusConflict {
		t.Errorf("role change by an admin disabled meanwhile = %d, want 409", code)
	}
	if n := testutil.CountRows(t, pool, `SELECT count(*) FROM memberships WHERE tenant_id = $1 AND user_id = $2 AND role = 'linguist'`,
		o.tenant.ID, o.linguist.ID); n != 1 {
		t.Error("the disabled admin's role change went through")
	}
}
