package translationmemory

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tmx"
)

// ConflictResolution is a person's decision on a unit an import held for
// review.
type ConflictResolution string

const (
	// ResolveKeepExisting leaves the entry as it is and drops the unit.
	ResolveKeepExisting ConflictResolution = "keep_existing"
	// ResolveTakeIncoming gives the entry the unit's target, with the
	// entry's old target in its history.
	ResolveTakeIncoming ConflictResolution = "take_incoming"
	// ResolveKeepBoth adds the unit as another entry.
	ResolveKeepBoth ConflictResolution = "keep_both"
)

// ParseConflictResolution reads a decision; there is no default.
func ParseConflictResolution(s string) (ConflictResolution, error) {
	switch r := ConflictResolution(s); r {
	case ResolveKeepExisting, ResolveTakeIncoming, ResolveKeepBoth:
		return r, nil
	}
	return "", invalid("resolution must be %q, %q or %q", ResolveKeepExisting, ResolveTakeIncoming, ResolveKeepBoth)
}

// MaxResolveIDs caps the conflicts one decision names by id.
const MaxResolveIDs = 500

// resolveChunk is how many conflicts one transaction decides, and
// resolveRounds how many transactions one call with all runs: 10,000
// conflicts, well inside a request's time. Variables so a test can lower
// them.
var (
	resolveChunk  int32 = 500
	resolveRounds       = 20
)

// ResolveConflicts applies one decision to the TM's held conflicts: the ones
// ids names, or with all the ones that wait, up to resolveRounds chunks. A
// conflict decided meanwhile is left as it is. It returns how many it
// decided, and with all whether more wait: the caller asks again. The
// caller has checked that the TM belongs to the tenant; userID is who
// decides.
func (s *Service) ResolveConflicts(ctx context.Context, tenantID, tmID, userID int64, ids []int64, all bool, res ConflictResolution) (decided int, more bool, err error) {
	switch {
	case !all && len(ids) == 0:
		return 0, false, invalid("name the conflicts to decide (ids), or decide all")
	case all && len(ids) > 0:
		return 0, false, invalid("give either ids or all, not both")
	case len(ids) > MaxResolveIDs:
		return 0, false, invalid("at most %d conflicts can be named at once; decide all to decide more", MaxResolveIDs)
	}
	editor, err := s.userLabel(ctx, userID)
	if err != nil {
		return 0, false, err
	}
	for round := 1; ; round++ {
		n := 0
		err := s.inImportTx(ctx, tmID, func(tx pgx.Tx, q *db.Queries) error {
			rows, err := q.LockOpenTMImportConflicts(ctx, db.LockOpenTMImportConflictsParams{
				TmID: tmID, TenantID: tenantID, EveryOne: all, Ids: ids, Lim: resolveChunk,
			})
			if err != nil {
				return fmt.Errorf("lock held conflicts: %w", err)
			}
			n = len(rows)
			if n == 0 {
				return nil
			}
			if err := applyResolution(ctx, tx, q, tenantID, tmID, userID, editor, res, rows); err != nil {
				return err
			}
			done := make([]int64, len(rows))
			for i, r := range rows {
				done[i] = r.ID
			}
			if err := q.ResolveTMImportConflicts(ctx, db.ResolveTMImportConflictsParams{
				Resolution: string(res), ResolvedBy: auth.UserIDPtr(userID), TmID: tmID, TenantID: tenantID, Ids: done,
			}); err != nil {
				return fmt.Errorf("record the decision: %w", err)
			}
			return nil
		})
		if err != nil {
			return decided, false, err
		}
		decided += n
		if !all || n < int(resolveChunk) {
			return decided, false, nil
		}
		if round == resolveRounds {
			return decided, true, nil
		}
	}
}

// applyResolution writes a decision on locked conflicts, in the caller's
// transaction. Taking the incoming unit overwrites the entry the person saw,
// one unit after another when several meet one entry; an entry gone since
// makes the unit a new entry. A unit added as a new entry is not added when
// the TM holds it already; one that names nobody goes in under editor
// (unitUsers).
func applyResolution(ctx context.Context, tx pgx.Tx, q *db.Queries, tenantID, tmID, userID int64, editor string, res ConflictResolution, rows []db.TmImportConflict) error {
	var add []importUnit
	switch res {
	case ResolveKeepExisting:
		return nil
	case ResolveKeepBoth:
		for _, r := range rows {
			add = append(add, conflictUnit(r))
		}
	case ResolveTakeIncoming:
		for _, round := range entryRounds(rows) {
			gone, err := overwriteEntries(ctx, q, tenantID, tmID, userID, editor, changeReasonImportReview, round)
			if err != nil {
				return err
			}
			for _, g := range gone {
				add = append(add, g.unit)
			}
		}
		for _, r := range rows {
			if r.EntryID == nil {
				add = append(add, conflictUnit(r))
			}
		}
	}
	if len(add) == 0 {
		return nil
	}
	identical, _, err := identicalEntries(ctx, q, tenantID, tmID, add)
	if err != nil {
		return err
	}
	fresh := add[:0]
	seen := make(map[unitKey]bool, len(add))
	for _, u := range add {
		if _, ok := identical(u); ok || seen[u.key()] {
			continue
		}
		seen[u.key()] = true
		fresh = append(fresh, u)
	}
	if len(fresh) == 0 {
		return nil
	}
	if err := insertUnits(ctx, tx, tmID, fresh, editor); err != nil {
		return fmt.Errorf("insert TM entries: %w", err)
	}
	return nil
}

// entryRounds splits the overwrites of conflicts that still name an entry so
// no round overwrites one entry twice: the n-th conflict of an entry goes in
// round n.
func entryRounds(rows []db.TmImportConflict) [][]overwrite {
	seen := make(map[int64]int, len(rows))
	var rounds [][]overwrite
	for _, r := range rows {
		if r.EntryID == nil {
			continue
		}
		n := seen[*r.EntryID]
		seen[*r.EntryID] = n + 1
		if n == len(rounds) {
			rounds = append(rounds, nil)
		}
		rounds[n] = append(rounds[n], overwrite{entryID: *r.EntryID, unit: conflictUnit(r)})
	}
	return rounds
}

// conflictUnit is a held conflict as the unit the import read.
func conflictUnit(c db.TmImportConflict) importUnit {
	return importUnit{
		Entry: tmx.Entry{
			SourceLang: c.SourceLanguage, TargetLang: c.TargetLanguage,
			SourceText: c.SourceText, TargetText: c.TargetText,
			SourceRichText: c.SourceRichText, TargetRichText: c.TargetRichText,
			TUId: c.TuID, Creator: c.Creator, ChangeUser: c.ChangeUser,
			CreationDate: formatTMXDate(c.FileCreatedAt), ChangeDate: formatTMXDate(c.FileChangedAt),
		},
		id:  c.UnitID,
		pos: c.Position,
	}
}
