package tenantdelete

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/usererase"
)

// ErrNotClosed: the organization was not marked 'deleting' and nothing
// changed. Close: there is no such organization. CloseDisabled: it is gone,
// already being deleted, not disabled or rejected, or no customer
// organization.
var ErrNotClosed = errors.New("organization not closed")

// Closer starts the delete of an organization. Every organization delete
// goes through it, so none is closed without listing the accounts that go
// with it: the people of the organization, its test organization and its
// vendor organizations who belong to no other organization (usererase).
// Platform admins' accounts always stay.
type Closer struct {
	conn database.TxBeginner
	keep usererase.Keep
}

// NewCloser returns a Closer on conn that never lists platformAdminEmails.
func NewCloser(conn database.TxBeginner, platformAdminEmails []string) *Closer {
	return &Closer{conn: conn, keep: usererase.KeepEmails(platformAdminEmails)}
}

// Close marks tenantID 'deleting', which shuts every member out, and lists
// its people to erase, in one transaction. Returns how many people are
// listed. The caller then starts the delete (Enqueue), or leaves it to the
// sweep.
func (c *Closer) Close(ctx context.Context, tenantID int64) (int64, error) {
	return c.close(ctx, tenantID, db.Querier.MarkTenantDeleting)
}

// CloseDisabled is Close for a platform admin's delete: only a customer
// organization, not a test one, that is disabled or rejected.
func (c *Closer) CloseDisabled(ctx context.Context, tenantID int64) (int64, error) {
	return c.close(ctx, tenantID, db.Querier.MarkDisabledTenantDeleting)
}

func (c *Closer) close(ctx context.Context, tenantID int64, mark func(db.Querier, context.Context, int64) (int64, error)) (int64, error) {
	var people int64
	err := database.InTx(ctx, c.conn, func(_ pgx.Tx, q db.Querier) error {
		n, err := mark(q, ctx, tenantID)
		if err != nil {
			return fmt.Errorf("mark organization deleting: %w", err)
		}
		if n == 0 {
			return ErrNotClosed
		}
		if people, err = usererase.MarkOrgPeople(ctx, q, tenantID, c.keep); err != nil {
			return fmt.Errorf("list the people to erase: %w", err)
		}
		return nil
	})
	if err != nil {
		return 0, err
	}
	return people, nil
}
