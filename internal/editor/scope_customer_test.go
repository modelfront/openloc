package editor

import (
	"context"
	"errors"
	"testing"

	"openloc/internal/auth"
)

// A customer uses the single-file editor on their own portal requests only:
// every multi-file scope is refused, before any lookup.
func TestRequireAssignedRefusesCustomer(t *testing.T) {
	ctx := auth.WithClaims(context.Background(), &auth.Claims{Role: auth.RoleCustomer, UserID: 7, TenantID: 1})
	scope := Scope{Jobs: []ScopeJob{{JobID: 3}}}
	if err := requireAssigned(ctx, nil, scope); !errors.Is(err, errNotAssigned) {
		t.Fatalf("customer scope: err = %v, want errNotAssigned", err)
	}
	owner := auth.WithClaims(context.Background(), &auth.Claims{Role: auth.RoleOwner, UserID: 7, TenantID: 1})
	if err := requireAssigned(owner, nil, scope); err != nil {
		t.Fatalf("owner scope: err = %v, want nil", err)
	}
}
