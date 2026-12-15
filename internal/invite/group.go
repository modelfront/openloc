package invite

import (
	"errors"
	"net/http"
	"slices"

	"openloc/internal/auth"
)

// Group is one of the People lists an invite belongs to: the team (a member
// invite for any role but customer), the customers (a member invite as
// customer) or the vendors (a vendor-org invite). The zero Group is every
// invite.
type Group string

const (
	GroupTeam     Group = "team"
	GroupCustomer Group = "customer"
	GroupVendor   Group = "vendor"
)

// parseGroup reads ?group=.
func parseGroup(r *http.Request) (Group, error) {
	switch g := Group(r.URL.Query().Get("group")); g {
	case "", GroupTeam, GroupCustomer, GroupVendor:
		return g, nil
	}
	return "", errors.New("group must be 'team', 'customer' or 'vendor'")
}

// narrow keeps the stored roles and the kind of invite the group lists, from
// the roles the caller may handle.
func (g Group) narrow(roles []string) ([]string, *string) {
	customer := auth.StoredRole(auth.RoleCustomer)
	switch g {
	case GroupTeam:
		kind := auth.InviteKindMember
		return slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r == customer }), &kind
	case GroupCustomer:
		kind := auth.InviteKindMember
		return slices.DeleteFunc(slices.Clone(roles), func(r string) bool { return r != customer }), &kind
	case GroupVendor:
		kind := auth.InviteKindVendorOrg
		return roles, &kind
	}
	return roles, nil
}
