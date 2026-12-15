package terminology

import (
	"context"
	"iter"

	db "openloc/internal/database/sqlcgen"
)

// ImportRowsForTest runs the mapped import over rows a test supplies, so a
// test can make the source fail part way, which no real file does on demand.
func (s *Service) ImportRowsForTest(ctx context.Context, base db.TermBasis, userID int64, m SheetMapping, rows iter.Seq2[[]string, error]) (ImportResult, error) {
	plan, err := m.plan(base)
	if err != nil {
		return ImportResult{}, err
	}
	return s.importRows(ctx, base, userID, plan, rows)
}
