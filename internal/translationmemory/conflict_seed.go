package translationmemory

import (
	"context"
	"fmt"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/tmx"
)

// HoldConflicts records entries as units the import importID held for
// review, the way an import with OnConflict review does: each against the
// newest confirmed entry with its languages, source and source tags. A unit
// that meets no entry, or one with the same target, is not held. It returns
// how many it held. The demo seed uses it; imports hold units as they run.
func HoldConflicts(ctx context.Context, q *db.Queries, tenantID, tmID, importID int64, entries []tmx.Entry) (int, error) {
	units := make([]importUnit, len(entries))
	for i, e := range entries {
		units[i] = importUnit{Entry: e, id: strconv.Itoa(i + 1), pos: int32(i + 1)}
	}
	found, _, err := newestEntries(ctx, q, tenantID, tmID, units)
	if err != nil {
		return 0, fmt.Errorf("find the entries: %w", err)
	}
	var held []heldUnit
	for _, u := range units {
		if e, ok := found[u.sourceKey()]; ok && !e.same(u) {
			held = append(held, heldUnit{entryID: e.id, unit: u})
		}
	}
	if err := holdUnits(ctx, q, tenantID, tmID, importID, held); err != nil {
		return 0, err
	}
	return len(held), nil
}
