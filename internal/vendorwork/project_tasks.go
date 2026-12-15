package vendorwork

import (
	"context"
	"fmt"
	"strconv"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// ProjectTaskPage is a project the vendor has tasks in, with one page of
// those tasks; Cursor is empty on the last page.
type ProjectTaskPage struct {
	Project db.GetVendorProjectRow
	Tasks   []db.ListVendorProjectTaskPageRow
	Cursor  string
}

// ProjectTasks is one project the vendor has tasks in, with one page of its
// tasks there by task id, after cursor (a previous page's Cursor, or empty);
// pgx.ErrNoRows for any other project.
func (s *Service) ProjectTasks(ctx context.Context, projectID int64, limit int32, cursor string) (ProjectTaskPage, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return ProjectTaskPage{}, err
	}
	project, err := s.queries.GetVendorProject(ctx, db.GetVendorProjectParams{
		ProjectID: projectID, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return ProjectTaskPage{}, err
	}
	limit = clampLimit(limit)
	params := db.ListVendorProjectTaskPageParams{
		VendorTenantID: &sc.vendorID, ProjectID: projectID, ClientTenantID: sc.clientID, Lim: limit + 1,
	}
	if cursor != "" {
		id, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return ProjectTaskPage{}, httputil.NewClientError("invalid cursor")
		}
		params.After, params.CursorID = true, id
	}
	rows, err := s.queries.ListVendorProjectTaskPage(ctx, params)
	if err != nil {
		return ProjectTaskPage{}, fmt.Errorf("list vendor project tasks: %w", err)
	}
	page := ProjectTaskPage{Project: project, Tasks: rows}
	if len(rows) > int(limit) {
		page.Tasks = rows[:limit]
		page.Cursor = strconv.FormatInt(page.Tasks[len(page.Tasks)-1].ID, 10)
	}
	return page, nil
}
