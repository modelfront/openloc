package auth_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"openloc/internal/auth"
)

func TestRoleAtLeast(t *testing.T) {
	for _, tc := range []struct {
		role, other string
		want        bool
	}{
		{auth.RoleOwner, auth.RoleAdmin, true},
		{auth.RoleOwner, auth.RoleOwner, true},
		{auth.RoleAdmin, auth.RoleAdmin, true},
		{auth.RoleAdmin, auth.RoleOwner, false},
		{auth.RoleProjectManager, auth.RoleLinguist, true},
		{auth.RoleLinguist, auth.RoleProjectManager, false},
		// An unknown role on either side never passes.
		{"", auth.RoleLinguist, false},
		{"vendor", auth.RoleLinguist, false},
		{auth.RoleOwner, "vendor", false},
		{auth.RoleOwner, "", false},
	} {
		if got := auth.RoleAtLeast(tc.role, tc.other); got != tc.want {
			t.Errorf("RoleAtLeast(%q, %q) = %v, want %v", tc.role, tc.other, got, tc.want)
		}
	}
}

// The portal is for owner, admin, project managers and customers; a linguist
// and an unknown role are refused.
func TestRequirePortalUser(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusOK) })
	gate := auth.RequirePortalUser()(ok)
	for role, want := range map[string]int{
		auth.RoleOwner: http.StatusOK, auth.RoleAdmin: http.StatusOK,
		auth.RoleProjectManager: http.StatusOK, auth.RoleCustomer: http.StatusOK,
		auth.RoleLinguist: http.StatusForbidden, "": http.StatusForbidden, "vendor": http.StatusForbidden,
	} {
		r := httptest.NewRequest(http.MethodGet, "/api/portal/config", nil)
		r = r.WithContext(auth.WithClaims(r.Context(), &auth.Claims{Role: role}))
		rec := httptest.NewRecorder()
		gate.ServeHTTP(rec, r)
		if rec.Code != want {
			t.Errorf("role %q: %d, want %d", role, rec.Code, want)
		}
	}
}

// The customer role is stored as "requester": every read maps the stored
// value to RoleCustomer and every write maps it back, and ranks treat both
// spellings as one role.
func TestCustomerRoleStoredValue(t *testing.T) {
	if got := auth.NormalizeRole("requester"); got != auth.RoleCustomer {
		t.Errorf(`NormalizeRole("requester") = %q, want %q`, got, auth.RoleCustomer)
	}
	if got := auth.StoredRole(auth.RoleCustomer); got != "requester" {
		t.Errorf("StoredRole(customer) = %q, want requester", got)
	}
	for _, r := range []string{auth.RoleOwner, auth.RoleAdmin, auth.RoleProjectManager, auth.RoleLinguist, ""} {
		if auth.NormalizeRole(r) != r || auth.StoredRole(r) != r {
			t.Errorf("role %q changed by the customer mapping", r)
		}
	}
	if !auth.RoleAtLeast(auth.RoleLinguist, "requester") || !auth.RoleAtLeast("requester", auth.RoleCustomer) {
		t.Error("the stored customer value does not rank as a customer")
	}
	if auth.RoleAbove("requester", auth.RoleLinguist) {
		t.Error("a stored customer ranks above a linguist")
	}
}
