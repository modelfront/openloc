package mcp

import (
	"testing"

	"openloc/internal/auth"
)

func TestHasToolTier(t *testing.T) {
	for role, want := range map[string]bool{
		auth.RoleOwner:          true,
		auth.RoleAdmin:          true,
		auth.RoleProjectManager: true,
		auth.RoleLinguist:       true,
		auth.RoleCustomer:       false,
		"":                      false,
	} {
		if got := hasToolTier(role); got != want {
			t.Errorf("hasToolTier(%q) = %v, want %v", role, got, want)
		}
	}
}

// Over /mcp a customer has a tier of their own; the assistant stays closed.
func TestHasMCPTier(t *testing.T) {
	for role, want := range map[string]bool{
		auth.RoleOwner:    true,
		auth.RoleLinguist: true,
		auth.RoleCustomer: true,
		"":                false,
	} {
		if got := hasMCPTier(role); got != want {
			t.Errorf("hasMCPTier(%q) = %v, want %v", role, got, want)
		}
	}
}
