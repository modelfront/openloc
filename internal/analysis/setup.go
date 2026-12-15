package analysis

import (
	"context"
	"fmt"

	"openloc/internal/analysisbands"
	db "openloc/internal/database/sqlcgen"
)

// ProjectSetup is the analysis bands and weights a new analysis of the
// project would use: its own, else the organization's.
func ProjectSetup(ctx context.Context, q db.Querier, projectID, tenantID int64) (analysisbands.Setup, error) {
	src, err := q.GetProjectAnalysisSetup(ctx, db.GetProjectAnalysisSetupParams{ProjectID: projectID, TenantID: tenantID})
	if err != nil {
		return analysisbands.Setup{}, fmt.Errorf("read analysis bands: %w", err)
	}
	org, err := analysisbands.Parse(src.OrgBands)
	if err != nil {
		return analysisbands.Setup{}, err
	}
	own, err := analysisbands.ParseOwn(src.OwnBands)
	if err != nil {
		return analysisbands.Setup{}, err
	}
	if own != nil {
		return *own, nil
	}
	return org, nil
}
