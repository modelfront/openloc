package vendorwork

import (
	"context"
	"fmt"
	"strconv"

	"openloc/internal/analysis"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/job"
	"openloc/internal/notification"
	"openloc/internal/pipeline"
	"openloc/internal/ptr"
)

// Service is a vendor org's side of its client's work, for the vendor-work
// routes and the MCP tools a vendor org's members call. Every method runs on
// the vendor org's own ctx (the member's claims) and reaches the client only
// through queries scoped by the vendor and its client. Who may call what is
// the caller's gate: listing projects, analyses and assigning are for the
// vendor's admins and project managers.
type Service struct {
	queries  db.Querier
	pool     database.TxBeginner
	notify   func(context.Context, notification.Event) // nil sends no notices
	jobs     JobLister
	analyses analysis.Enqueuer // nil queues no analysis worker
}

// JobLister builds the client's job rows, the ones its own project page
// shows; the vendor's project page reuses them for its jobs.
type JobLister interface {
	ListByProjectIDs(ctx context.Context, tenantID, projectID int64, jobIDs []int64) ([]job.JobView, error)
}

// NewService builds the service; notify and analyses may be nil.
func NewService(q db.Querier, pool database.TxBeginner, notify func(context.Context, notification.Event), jobs JobLister, analyses analysis.Enqueuer) *Service {
	return &Service{queries: q, pool: pool, notify: notify, jobs: jobs, analyses: analyses}
}

// errNotVendorOrg answers a vendor-work call made from an ordinary org.
var errNotVendorOrg = httputil.NewClientError("only a vendor organization has vendor work")

// scope is the caller's vendor org and its client.
type scope struct {
	vendorID, clientID     int64
	vendorName, clientName string
}

func (s *Service) scope(ctx context.Context) (scope, error) {
	return loadScope(ctx, s.queries)
}

// loadScope is the vendor org on ctx and its client; errNotVendorOrg in any
// other org.
func loadScope(ctx context.Context, q db.Querier) (scope, error) {
	vendorID := auth.TenantIDFromContext(ctx)
	t, err := q.GetTenant(ctx, vendorID)
	if err != nil {
		return scope{}, fmt.Errorf("get tenant: %w", err)
	}
	if t.Kind != auth.TenantKindVendor || t.ClientTenantID == nil {
		return scope{}, errNotVendorOrg
	}
	sc := scope{vendorID: vendorID, clientID: *t.ClientTenantID, vendorName: t.Name}
	if c, err := q.GetTenant(ctx, sc.clientID); err == nil {
		sc.clientName = c.Name
	}
	return sc, nil
}

// pageSize bounds the vendor lists; the client's lists use the same limits.
const (
	defaultLimit = 50
	maxLimit     = 200
)

// clampLimit is limit within 1..maxLimit, defaultLimit when unset.
func clampLimit(limit int32) int32 {
	if limit <= 0 {
		return defaultLimit
	}
	return min(limit, maxLimit)
}

// ProjectPage is one page of the client's projects with tasks for the
// vendor; Cursor is empty on the last page.
type ProjectPage struct {
	Projects []db.ListVendorProjectsRow
	Cursor   string
}

// ListProjects lists one page of the client's projects with tasks for the
// vendor, newest first, after cursor (a previous page's Cursor, or empty).
func (s *Service) ListProjects(ctx context.Context, limit int32, cursor string) (ProjectPage, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return ProjectPage{}, err
	}
	limit = clampLimit(limit)
	params := db.ListVendorProjectsParams{VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID, Lim: limit + 1}
	if cursor != "" {
		id, err := strconv.ParseInt(cursor, 10, 64)
		if err != nil {
			return ProjectPage{}, httputil.NewClientError("invalid cursor")
		}
		params.After, params.CursorID = true, id
	}
	rows, err := s.queries.ListVendorProjects(ctx, params)
	if err != nil {
		return ProjectPage{}, fmt.Errorf("list vendor projects: %w", err)
	}
	page := ProjectPage{Projects: rows}
	if len(rows) > int(limit) {
		page.Projects = rows[:limit]
		page.Cursor = strconv.FormatInt(page.Projects[len(page.Projects)-1].ID, 10)
	}
	return page, nil
}

// ProjectView is one project as the vendor sees it: its name, the languages
// of the vendor's tasks, and the vendor's jobs and tasks in the shape of the
// client's task matrix.
type ProjectView struct {
	Project db.GetVendorProjectRow
	Jobs    []job.JobView
	Tasks   []db.ListVendorProjectTasksRow
}

// GetProject is one project the vendor has tasks in; pgx.ErrNoRows for any
// other.
func (s *Service) GetProject(ctx context.Context, projectID int64) (ProjectView, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return ProjectView{}, err
	}
	project, err := s.queries.GetVendorProject(ctx, db.GetVendorProjectParams{
		ProjectID: projectID, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return ProjectView{}, err
	}
	tasks, err := s.queries.ListVendorProjectTasks(ctx, db.ListVendorProjectTasksParams{
		VendorTenantID: &sc.vendorID, ProjectID: projectID, ClientTenantID: sc.clientID,
	})
	if err != nil {
		return ProjectView{}, fmt.Errorf("list vendor project tasks: %w", err)
	}
	jobs, err := s.vendorJobs(ctx, sc, projectID, tasks)
	if err != nil {
		return ProjectView{}, fmt.Errorf("list vendor project jobs: %w", err)
	}
	return ProjectView{Project: project, Jobs: jobs, Tasks: tasks}, nil
}

// hideClientPipeline shows a job whose current step is the client's as idle:
// what its automation is doing, stopped or failed on, is the client's.
func hideClientPipeline(v *job.JobView) {
	switch v.PipelineStatus {
	case "queued", "in_progress", "failed", "stopped":
		v.PipelineStatus, v.CurrentStep = "in_progress", pipeline.IdleStep
	}
	v.StopRequestedAt, v.TranslatedCount, v.TotalCount = nil, nil, nil
}

// vendorJobs is the client's job rows for the jobs the vendor has a task in,
// cut to what the vendor may see: the current task only when it is the
// vendor's, named after its own member; no pipeline error or MT detail.
func (s *Service) vendorJobs(ctx context.Context, sc scope, projectID int64, tasks []db.ListVendorProjectTasksRow) ([]job.JobView, error) {
	mine := make(map[int64]db.ListVendorProjectTasksRow, len(tasks))
	var jobIDs []int64
	seen := map[int64]bool{}
	for _, t := range tasks {
		mine[t.ID] = t
		if !seen[t.JobID] {
			seen[t.JobID] = true
			jobIDs = append(jobIDs, t.JobID)
		}
	}
	if len(jobIDs) == 0 {
		return []job.JobView{}, nil
	}
	views, err := s.jobs.ListByProjectIDs(ctx, sc.clientID, projectID, jobIDs)
	if err != nil {
		return nil, err
	}
	for i := range views {
		v := &views[i]
		v.ErrorMessage, v.MTSkipReason, v.FailedPhase, v.Resources = nil, nil, "", nil
		var t db.ListVendorProjectTasksRow
		ok := false
		if v.WorkflowStep != nil {
			t, ok = mine[v.WorkflowStep.ID]
		}
		if !ok {
			// The job's current step is the client's, and so is its automation.
			v.WorkflowStep = nil
			hideClientPipeline(v)
			continue
		}
		v.WorkflowStep.AssignedTo, v.WorkflowStep.AssigneeName = t.AssignedTo, ptr.Deref(t.AssigneeName)
		v.WorkflowStep.VendorOrgID, v.WorkflowStep.VendorOrgName = nil, ""
		// A delivered last step: whatever runs on the job now is the client's.
		if t.Status != "pending" && t.Status != "in_progress" {
			hideClientPipeline(v)
		}
	}
	return views, nil
}
