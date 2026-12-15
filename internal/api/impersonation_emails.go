package api

import (
	"context"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
)

// impersonationEmails returns, for a platform operator's session, the
// operator's address and the address the session shows: the org owner's when
// the operator opened the org, the member's when they signed in as one.
// sessionEmail is the token user's address. Best-effort: a failed lookup
// leaves that address "".
func impersonationEmails(ctx context.Context, q db.Querier, claims *auth.Claims, sessionEmail string) (operator, shown string) {
	if claims.AsUser() {
		if u, err := q.GetActiveUser(ctx, claims.RealUserID); err == nil {
			operator = u.Email
		}
		return operator, sessionEmail
	}
	if claims.TenantID != 0 {
		if owner, err := q.GetTenantOwner(ctx, claims.TenantID); err == nil {
			shown = owner.Email
		}
	}
	return sessionEmail, shown
}
