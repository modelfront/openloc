package auth_test

import (
	"errors"
	"fmt"
	"net/http"
	"testing"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/testutil"
	"openloc/internal/testutil/apptest"
)

// A platform operator in an org as itself ("log in as org") holds no
// membership there, so no live row of theirs can be checked: they remove a
// member as the org's owner would.
func TestIntegrationOperatorInOrgRemovesAMember(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	router := apptest.NewTestRouter(pool)

	org := testutil.SeedTenant(t, q, "OperatedOrg")
	testutil.SeedUserWithRole(t, q, org.ID, "owner@operated.test", "pw", "owner")
	member := testutil.SeedUserWithRole(t, q, org.ID, "ling@operated.test", "pw", "linguist")
	home := testutil.SeedTenant(t, q, "OperatorHome")
	operator := testutil.SeedUserWithRole(t, q, home.ID, "ops@operator.test", "pw", "owner")

	token, err := auth.GenerateImpersonationToken(auth.Session{}, operator.ID, org.ID, auth.RoleOwner, testutil.TestJWTSecret, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	rec := testutil.DoRequestWithRawToken(t, router, http.MethodDelete, fmt.Sprintf("/api/members/%d", member.ID), nil, token)
	testutil.AssertStatus(t, rec, http.StatusNoContent)
	if _, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: member.ID, TenantID: org.ID}); err == nil {
		t.Error("the operator's remove left the membership in place")
	}
}

// An operator in a vendor org as itself has no live admin row of its own to
// keep the org running, so it may not take away the last enabled admin: the
// org must keep one. With a second enabled admin the disable goes through.
func TestIntegrationOperatorKeepsAVendorAdmin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	client := testutil.SeedTenant(t, q, "OperatedClient")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Operated Vendor")
	admin := testutil.SeedUserWithRole(t, q, vendor.ID, "admin@opvendor.test", "pw", "admin")
	home := testutil.SeedTenant(t, q, "OperatorHome")
	operator := testutil.SeedUserWithRole(t, q, home.ID, "ops@operator.test", "pw", "owner")
	actor := auth.MemberActor{TenantID: vendor.ID, UserID: operator.ID, Role: auth.RoleOwner, NoOwnMembership: true}
	enabled := func(userID int64) bool {
		m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: userID, TenantID: vendor.ID})
		if err != nil {
			t.Fatal(err)
		}
		return !m.DisabledAt.Valid
	}

	_, err := auth.DisableMember(testutil.Ctx(), pool, actor, admin.ID)
	var rule auth.MemberRuleError
	if !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("operator disables the last enabled admin: %v, want a 409 rule error", err)
	}
	if !enabled(admin.ID) {
		t.Fatal("the vendor's last enabled admin was disabled")
	}

	// A disabled admin keeps nobody's org running: still the last enabled one,
	// for a disable and for a remove alike.
	second := testutil.SeedUserWithRole(t, q, vendor.ID, "second@opvendor.test", "pw", "admin")
	setDisabled := func(userID int64, on bool) {
		t.Helper()
		sql := `UPDATE memberships SET disabled_at = NULL, disabled_reason = NULL WHERE tenant_id = $1 AND user_id = $2`
		if on {
			sql = `UPDATE memberships SET disabled_at = now(), disabled_reason = 'inactive' WHERE tenant_id = $1 AND user_id = $2`
		}
		if _, err := pool.Exec(testutil.Ctx(), sql, vendor.ID, userID); err != nil {
			t.Fatal(err)
		}
	}
	setDisabled(second.ID, true)
	if _, err := auth.DisableMember(testutil.Ctx(), pool, actor, admin.ID); !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("operator disables the last enabled admin beside a disabled one: %v, want a 409 rule error", err)
	}
	if err := auth.RemoveMember(testutil.Ctx(), pool, actor, admin.ID); !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("operator removes the last enabled admin beside a disabled one: %v, want a 409 rule error", err)
	}
	if !enabled(admin.ID) {
		t.Fatal("the vendor's last enabled admin lost access")
	}

	// An enabled admin whose account cannot sign in keeps nobody's org running either.
	setDisabled(second.ID, false)
	setActive := func(on bool) {
		t.Helper()
		if _, err := pool.Exec(testutil.Ctx(), `UPDATE users SET is_active = $1 WHERE id = $2`, on, second.ID); err != nil {
			t.Fatal(err)
		}
	}
	setActive(false)
	if _, err := auth.DisableMember(testutil.Ctx(), pool, actor, admin.ID); !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("operator disables the last admin who can sign in: %v, want a 409 rule error", err)
	}
	if err := auth.RemoveMember(testutil.Ctx(), pool, actor, admin.ID); !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("operator removes the last admin who can sign in: %v, want a 409 rule error", err)
	}
	if !enabled(admin.ID) {
		t.Fatal("the vendor's last admin who can sign in lost access")
	}

	setActive(true)
	if _, err := auth.DisableMember(testutil.Ctx(), pool, actor, admin.ID); err != nil {
		t.Fatalf("operator disables one of two admins: %v", err)
	}
	if enabled(admin.ID) || !enabled(second.ID) {
		t.Error("want the first admin disabled and the second still enabled")
	}
}

// Two operators disabling the org's last two admins at the same moment: the
// second waits for the first, then sees it took the other admin, and refuses.
func TestIntegrationOperatorsRacingKeepAVendorAdmin(t *testing.T) {
	pool, q, cleanup := testutil.SetupTestDB(t)
	defer cleanup()
	client := testutil.SeedTenant(t, q, "RacedClient")
	vendor := testutil.SeedVendorTenant(t, q, client.ID, "Raced Vendor")
	first := testutil.SeedUserWithRole(t, q, vendor.ID, "first@racedvendor.test", "pw", "admin")
	second := testutil.SeedUserWithRole(t, q, vendor.ID, "second@racedvendor.test", "pw", "admin")
	home := testutil.SeedTenant(t, q, "OperatorHome")
	operator := testutil.SeedUserWithRole(t, q, home.ID, "ops@operator.test", "pw", "owner")
	actor := auth.MemberActor{TenantID: vendor.ID, UserID: operator.ID, Role: auth.RoleOwner, NoOwnMembership: true}

	// The other operator's disable of the first admin, not yet committed.
	tx, err := pool.Begin(testutil.Ctx())
	if err != nil {
		t.Fatal(err)
	}
	defer tx.Rollback(testutil.Ctx()) //nolint:errcheck // a no-op after Commit
	if _, err := tx.Exec(testutil.Ctx(),
		`UPDATE memberships SET disabled_at = now(), disabled_reason = 'offboarded' WHERE tenant_id = $1 AND user_id = $2`, vendor.ID, first.ID); err != nil {
		t.Fatal(err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := auth.DisableMember(testutil.Ctx(), pool, actor, second.ID)
		done <- err
	}()
	testutil.WaitBlockedBy(t, pool, testutil.BackendPID(t, tx))
	if err := tx.Commit(testutil.Ctx()); err != nil {
		t.Fatal(err)
	}

	var rule auth.MemberRuleError
	if err := <-done; !errors.As(err, &rule) || rule.Status != http.StatusConflict {
		t.Fatalf("the racing operator disable: %v, want a 409 rule error", err)
	}
	m, err := q.GetMembership(testutil.Ctx(), db.GetMembershipParams{UserID: second.ID, TenantID: vendor.ID})
	if err != nil {
		t.Fatal(err)
	}
	if m.DisabledAt.Valid {
		t.Error("both admins ended disabled")
	}
}
