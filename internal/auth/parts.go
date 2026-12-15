package auth

import "context"

// PartActor is the user whose parts limit a write on a task split into
// parts (translation_outside_part), or nil when the caller writes anywhere:
// a manager, a portal customer (who reaches only their own requests) and a
// caller with no user (a worker).
func PartActor(ctx context.Context) *int64 {
	c, ok := ClaimsFromContext(ctx)
	if !ok || c == nil || c.UserID == 0 || IsManagerRole(c.Role) || c.Role == RoleCustomer {
		return nil
	}
	id := c.UserID
	return &id
}
