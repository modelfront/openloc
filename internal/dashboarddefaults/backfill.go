package dashboarddefaults

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
)

// BackfillVendorOrgs installs VendorDefaults in every approved vendor org that
// never had a dashboard: the vendor orgs made before vendor orgs had
// dashboards. A vendor org made since gets them at creation, and one whose
// admin deleted them keeps their soft-deleted rows, so neither is touched. The
// server runs it at start; it reports how many orgs it filled.
//
// Each org is one transaction holding its tenant row, so servers that start
// together install a set once.
func BackfillVendorOrgs(ctx context.Context, b database.TxBeginner, q db.Querier) (int, error) {
	ids, err := q.ListVendorOrgsWithoutDashboards(ctx)
	if err != nil {
		return 0, fmt.Errorf("list vendor orgs without dashboards: %w", err)
	}
	filled := 0
	for _, id := range ids {
		installed := false
		err := database.InTx(ctx, b, func(_ pgx.Tx, q db.Querier) error {
			if _, err := q.LockVendorOrg(ctx, id); err != nil {
				if errors.Is(err, pgx.ErrNoRows) {
					return nil // deleted since the list
				}
				return fmt.Errorf("lock: %w", err)
			}
			has, err := q.TenantHasDashboards(ctx, id)
			if err != nil || has {
				return err
			}
			installed = true
			return Install(ctx, q, id, nil, VendorDefaults)
		})
		if err != nil {
			return filled, fmt.Errorf("vendor org %d: %w", id, err)
		}
		if installed {
			filled++
		}
	}
	return filled, nil
}
