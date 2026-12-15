// Package usererase erases people's accounts: the people of a deleted
// organization who belong to no other organization, listed when the delete
// starts (tenantdelete.Closer) and erased once the organization's row is gone
// (tenantdelete), one short transaction per person.
//
// Erasing deletes the users row, so every row that exists only for that
// person goes by cascade and authorship elsewhere loses the link. When old
// work in an organization the person left still points at the row (a
// translation, a comment, an invite they sent), the row stays as an empty
// "Deleted user" stub instead: the same personal rows are deleted, every
// personal column is cleared, and sign-in is impossible.
package usererase

import (
	"context"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Keep is the addresses an organization delete never lists for erasing, in
// lower case: the platform admins'.
type Keep []string

// KeepEmails returns the Keep for platformAdminEmails.
func KeepEmails(platformAdminEmails []string) Keep {
	keep := make(Keep, 0, len(platformAdminEmails))
	for _, e := range platformAdminEmails {
		if e = strings.ToLower(strings.TrimSpace(e)); e != "" {
			keep = append(keep, e)
		}
	}
	return keep
}

// MarkOrgPeople lists, for the delete of tenantID, the people of the
// organization, its test organization and its vendor organizations who belong
// to no other organization; keep is never listed. It lists nobody unless the
// organization is marked 'deleting' and still there, so run it before
// anything of the organization is deleted. Running it again adds only people
// not listed yet. Returns how many people were listed.
func MarkOrgPeople(ctx context.Context, q db.Querier, tenantID int64, keep Keep) (int64, error) {
	if keep == nil {
		keep = Keep{}
	}
	return q.MarkOrgPeopleForErase(ctx, db.MarkOrgPeopleForEraseParams{TenantID: tenantID, KeepEmails: keep})
}

// EraseOrgPeople erases each person listed for tenantID who now belongs to no
// organization (the demo one and those being deleted aside), one transaction
// per person that also takes them off the list, so a retry continues with
// whoever is left. A person who joined another organization meanwhile keeps
// their account. A person still in an organization being deleted stays listed
// until it is gone, so its work does not turn them into a stub; the sweep
// comes back for them. Run it once the organization's row is gone.
func EraseOrgPeople(ctx context.Context, conn database.TxBeginner, q db.Querier, tenantID int64) error {
	ids, err := q.ListOrgPeopleToErase(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list people to erase: %w", err)
	}
	for _, id := range ids {
		if err := ctx.Err(); err != nil {
			return err
		}
		var kept, waits, stubbed bool
		err := database.InTx(ctx, conn, func(tx pgx.Tx, tq db.Querier) error {
			if err := tq.LockPersonToErase(ctx, id); err != nil {
				return fmt.Errorf("lock person %d: %w", id, err)
			}
			member, err := tq.HasOrgMembership(ctx, id)
			if err != nil {
				return fmt.Errorf("check person %d: %w", id, err)
			}
			if !member {
				if waits, err = tq.IsInOrgBeingDeleted(ctx, id); err != nil || waits {
					return err
				}
				if stubbed, err = Erase(ctx, tx, id); err != nil {
					return err
				}
			}
			kept = member
			// A deleted users row took its list row already.
			return tq.ClearPersonToErase(ctx, db.ClearPersonToEraseParams{TenantID: tenantID, UserID: id})
		})
		if err != nil {
			return err
		}
		if waits {
			logging.Info(ctx, "person waits: another organization of theirs is being deleted", "user-erase-waits",
				logging.TenantID(tenantID), logging.UserID(id))
			continue
		}
		if kept {
			logging.Info(ctx, "person kept: they belong to another organization", "user-erase-kept",
				logging.TenantID(tenantID), logging.UserID(id))
			continue
		}
		logging.Info(ctx, "person erased with their organization", "user-erased",
			logging.TenantID(tenantID), logging.UserID(id), logging.Label("stub", fmt.Sprint(stubbed)))
	}
	return nil
}

// Erase erases one person inside tx. It reports true when the row had to stay
// as a stub because other rows still point at it.
func Erase(ctx context.Context, tx pgx.Tx, userID int64) (stubbed bool, err error) {
	// A savepoint: a refused delete leaves tx usable for the stub.
	err = database.InTx(ctx, tx, func(_ pgx.Tx, q db.Querier) error { return q.DeleteUserRow(ctx, userID) })
	if err == nil {
		return false, nil
	}
	if !httputil.IsForeignKeyViolation(err) {
		return false, fmt.Errorf("delete person %d: %w", userID, err)
	}
	if err := deleteOwnRows(ctx, tx, userID); err != nil {
		return false, err
	}
	if err := db.New(tx).StubErasedUser(ctx, userID); err != nil {
		return false, fmt.Errorf("stub person %d: %w", userID, err)
	}
	return true, nil
}

// ownRowsSQL lists a DELETE for every table whose foreign key to users
// cascades: the rows that exist only for a person (sign-ins, tokens,
// notifications, settings), which deleting the users row would take. Read
// from the catalog, so a table added later is covered without a change here.
const ownRowsSQL = `
SELECT format('DELETE FROM %s WHERE %I = $1', c.conrelid::regclass, a.attname)
FROM pg_constraint c
JOIN pg_attribute a ON a.attrelid = c.conrelid AND a.attnum = c.conkey[1]
WHERE c.contype = 'f' AND c.confrelid = 'users'::regclass AND c.confdeltype = 'c'
  AND cardinality(c.conkey) = 1
ORDER BY 1`

func deleteOwnRows(ctx context.Context, tx pgx.Tx, userID int64) error {
	rows, err := tx.Query(ctx, ownRowsSQL)
	if err != nil {
		return fmt.Errorf("list a person's own tables: %w", err)
	}
	stmts, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		return fmt.Errorf("list a person's own tables: %w", err)
	}
	for _, stmt := range stmts {
		if _, err := tx.Exec(ctx, stmt, userID); err != nil {
			return fmt.Errorf("delete a person's own rows (%s): %w", stmt, err)
		}
	}
	return nil
}
