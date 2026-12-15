package main

import (
	"context"
	"log"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/seedid"
)

// seedOperator ensures the dev platform admin exists and is an admin of the
// second org (acmeID). PLATFORM_ADMIN_EMAILS in the Makefile names this user,
// the dev server's platform admin.
func seedOperator(ctx context.Context, q *db.Queries, acmeID int64) {
	if acmeID == 0 {
		return
	}
	user, err := ensureSeedUser(ctx, q, seedid.OperatorEmail, seedid.OperatorName)
	if err != nil {
		log.Printf("⚠ Failed to create the operator: %v", err)
		return
	}
	if err := q.CreateMembership(ctx, db.CreateMembershipParams{UserID: user.ID, TenantID: acmeID, Role: "admin"}); err != nil {
		log.Printf("⚠ Failed to create the operator's membership: %v", err)
		return
	}
	log.Printf("✓ Operator: %s (platform admin in dev)", seedid.OperatorEmail)
}
