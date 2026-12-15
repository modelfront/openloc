package auth

import (
	"testing"

	db "openloc/internal/database/sqlcgen"
)

// An email change names each org's role as the app shows it: a membership
// stored as "requester" is planned as a customer, and an admin may enable it.
func TestPlanEmailChangeNamesCustomerRole(t *testing.T) {
	rows := []db.LockEmailChangeMembersRow{
		{TenantID: 1, TenantName: "Org", TenantKind: TenantKindCustomer, UserID: 7, Role: "requester", ActiveUser: true},
		{TenantID: 1, TenantName: "Org", TenantKind: TenantKindCustomer, UserID: 8, Role: RoleAdmin, ActiveUser: true},
	}
	plan := planEmailChange(7, rows)
	if len(plan.blocked) != 0 {
		t.Fatalf("blocked = %+v, want none: an admin may enable a customer", plan.blocked)
	}
	if len(plan.disable) != 1 || plan.disable[0].Role != RoleCustomer {
		t.Fatalf("disable = %+v, want the one org with role %q", plan.disable, RoleCustomer)
	}
	if got := plan.enablers[1]; len(got) != 1 || got[0] != 8 {
		t.Errorf("enablers = %v, want the admin", got)
	}
}
