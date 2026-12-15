package auth

import (
	"context"
	"testing"
)

// An owner without platform admins also needs an approved organization, read
// from the database: TestIntegrationAppStore_GateFollowsPlatformAdmins.
func TestIsInstanceAdmin(t *testing.T) {
	owner := &Claims{Scope: ScopeTenant, Role: "owner"}
	admin := &Claims{Scope: ScopeTenant, Role: "admin"}
	identity := &Claims{Scope: ScopeIdentity}
	impersonating := &Claims{Scope: ScopeTenant, Role: "owner", Impersonated: true}
	demo := &Claims{Scope: ScopeTenant, Role: "owner", Demo: true}

	withOps := &Handler{platformAdmins: NewEmailSet([]string{"ops@openloc.example"})}
	noOps := &Handler{platformAdmins: NewEmailSet(nil)}
	for _, tc := range []struct {
		name   string
		h      *Handler
		email  string
		claims *Claims
		want   bool
	}{
		{"platform admin", withOps, "OPS@openloc.example", identity, true},
		{"owner when platform admins are configured", withOps, "owner@acme.example", owner, false},
		{"admin without platform admins", noOps, "admin@acme.example", admin, false},
		{"no organization without platform admins", noOps, "owner@acme.example", identity, false},
		{"operator viewing an organization", withOps, "ops@openloc.example", impersonating, false},
		{"Playground", noOps, "owner@acme.example", demo, false},
		{"no claims", noOps, "owner@acme.example", nil, false},
	} {
		if got := tc.h.IsInstanceAdmin(context.Background(), tc.email, tc.claims); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}
