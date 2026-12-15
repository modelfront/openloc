package vendorwork

// analyses.go — the Analyses tab of the vendor's project page. The vendor
// reads the finished analyses of the client and of other vendors cut to its
// own jobs, and runs, exports and deletes analyses of its own jobs, which the
// client also lists with the vendor's name. For the vendor's admins and
// project managers, like the project page.

import (
	"context"
	"errors"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/analysis"
	"openloc/internal/analysisbands"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// errNotVendorJobs refuses an analysis over a job without a vendor task.
var errNotVendorJobs = httputil.NewClientError("job_ids must be jobs with your organization's tasks")

// HandleListAnalyses — GET /api/vendor-work/projects/{projectID}/analyses.
func (h *Handler) HandleListAnalyses(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	rows, err := h.ListAnalyses(r.Context(), id)
	if httputil.ServiceError(w, err, "list", "project") {
		return
	}
	httputil.Data(w, rows)
}

// ListAnalyses lists the analyses of a project the vendor has tasks in that
// it may read: the client's and other vendors' finished ones, cut to its own
// jobs, and its own. pgx.ErrNoRows for any other project.
func (s *Service) ListAnalyses(ctx context.Context, projectID int64) ([]db.ListVendorAnalysesRow, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return nil, err
	}
	if _, err := s.queries.GetVendorProject(ctx, db.GetVendorProjectParams{
		ProjectID: projectID, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	}); err != nil {
		return nil, err
	}
	rows, err := s.queries.ListVendorAnalyses(ctx, db.ListVendorAnalysesParams{
		ProjectID: projectID, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return nil, fmt.Errorf("list vendor analyses: %w", err)
	}
	return rows, nil
}

// HandleCreateAnalysis — POST /api/vendor-work/projects/{projectID}/analyses
// with {name?, job_ids?}: CreateAnalysis.
func (h *Handler) HandleCreateAnalysis(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	var req struct {
		Name   string  `json:"name"`
		JobIDs []int64 `json:"job_ids"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	a, err := h.CreateAnalysis(r.Context(), id, req.Name, req.JobIDs)
	var inputErr analysis.InputError
	switch {
	case err == nil:
		httputil.Created(w, map[string]any{"id": a.ID, "name": a.Name, "status": a.Status})
	case errors.As(err, &inputErr):
		httputil.BadRequest(w, inputErr.Msg)
	case errors.Is(err, analysis.ErrEnqueue):
		httputil.ServerError(w, "enqueue", "analysis")
	default:
		if _, client := httputil.AsClientError(err); !client && !errors.Is(err, pgx.ErrNoRows) {
			logging.Error(r.Context(), err, "creating vendor analysis failed", "vendor-analysis-create-failed", logging.ProjectID(id))
		}
		httputil.ServiceError(w, err, "create", "project")
	}
}

// CreateAnalysis runs an analysis of the vendor's own over jobIDs of the
// project (every job of it with a vendor task when none), each of which must
// be the vendor's. pgx.ErrNoRows when the project has no task of the vendor.
func (s *Service) CreateAnalysis(ctx context.Context, projectID int64, name string, jobIDs []int64) (db.Analysis, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return db.Analysis{}, err
	}
	mine, err := s.queries.ListVendorProjectJobIDs(ctx, db.ListVendorProjectJobIDsParams{
		ProjectID: projectID, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return db.Analysis{}, fmt.Errorf("list vendor jobs: %w", err)
	}
	if len(mine) == 0 {
		return db.Analysis{}, fmt.Errorf("vendor project: %w", pgx.ErrNoRows)
	}
	if len(jobIDs) == 0 {
		jobIDs = mine
	} else if !allIn(jobIDs, mine) {
		return db.Analysis{}, errNotVendorJobs
	}
	return analysis.Create(ctx, s.queries, s.analyses, sc.clientID, auth.UserIDFromContext(ctx),
		analysis.CreateInput{ProjectID: projectID, Name: name, JobIDs: jobIDs, VendorID: &sc.vendorID})
}

// HandleGetAnalysis — GET /api/vendor-work/analyses/{analysisID}: one
// analysis with its rows for the vendor's jobs.
func (h *Handler) HandleGetAnalysis(w http.ResponseWriter, r *http.Request) {
	a, rows, ok := h.readAnalysis(w, r)
	if !ok {
		return
	}
	httputil.Data(w, map[string]any{"analysis": a, "breakdowns": rows})
}

// HandleExportAnalysis — GET /api/vendor-work/analyses/{analysisID}/export?format=csv|xlsx:
// the vendor's rows of a finished analysis as a file.
func (h *Handler) HandleExportAnalysis(w http.ResponseWriter, r *http.Request) {
	format, ok := analysis.ParseExportFormat(r)
	if !ok {
		httputil.BadRequest(w, "format must be csv or xlsx")
		return
	}
	a, rows, ok := h.readAnalysis(w, r)
	if !ok {
		return
	}
	analysis.ServeExport(w, r, db.Analysis{
		ID: a.ID, ProjectID: a.ProjectID, Name: a.Name, Status: a.Status, SourceLanguage: a.SourceLanguage,
		JobIds: a.JobIds, CreatedAt: a.CreatedAt, CompletedAt: a.CompletedAt,
	}, rows, format)
}

// HandleDeleteAnalysis — DELETE /api/vendor-work/analyses/{analysisID}:
// DeleteAnalysis.
func (h *Handler) HandleDeleteAnalysis(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "analysisID")
	if err != nil {
		httputil.BadRequest(w, "invalid analysis ID")
		return
	}
	if httputil.ServiceError(w, h.DeleteAnalysis(r.Context(), id), "delete", "analysis") {
		return
	}
	httputil.NoContent(w)
}

// DeleteAnalysis deletes one of the vendor's own analyses; the client's are
// not its to delete (pgx.ErrNoRows).
func (s *Service) DeleteAnalysis(ctx context.Context, id int64) error {
	sc, err := s.scope(ctx)
	if err != nil {
		return err
	}
	return analysis.Delete(ctx, s.queries, sc.clientID, &sc.vendorID, id)
}

// readAnalysis reads the analysis of the request's {analysisID} (GetAnalysis).
// It answers the request itself when it returns false.
func (h *Handler) readAnalysis(w http.ResponseWriter, r *http.Request) (db.GetVendorAnalysisRow, []db.JobAnalysis, bool) {
	id, err := httputil.ParseID(r, "analysisID")
	if err != nil {
		httputil.BadRequest(w, "invalid analysis ID")
		return db.GetVendorAnalysisRow{}, nil, false
	}
	a, rows, err := h.GetAnalysis(r.Context(), id)
	if httputil.ServiceError(w, err, "get", "analysis") {
		return db.GetVendorAnalysisRow{}, nil, false
	}
	return a, rows, true
}

// GetAnalysis is one analysis the vendor may see, with its rows for the
// vendor's jobs (fuzzy bands filled, analysisbands.Fill); pgx.ErrNoRows for
// any other.
func (s *Service) GetAnalysis(ctx context.Context, id int64) (db.GetVendorAnalysisRow, []db.JobAnalysis, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return db.GetVendorAnalysisRow{}, nil, err
	}
	a, err := s.queries.GetVendorAnalysis(ctx, db.GetVendorAnalysisParams{
		ID: id, ClientTenantID: sc.clientID, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return db.GetVendorAnalysisRow{}, nil, err
	}
	rows, err := s.queries.ListVendorJobAnalysis(ctx, db.ListVendorJobAnalysisParams{AnalysisID: id, VendorTenantID: &sc.vendorID})
	if err != nil {
		return db.GetVendorAnalysisRow{}, nil, fmt.Errorf("list vendor job analysis: %w", err)
	}
	if err := analysisbands.Fill(rows); err != nil {
		return db.GetVendorAnalysisRow{}, nil, err
	}
	if err := analysisbands.StripWeights(rows); err != nil {
		return db.GetVendorAnalysisRow{}, nil, err
	}
	return a, rows, nil
}

// allIn reports whether every id is in set.
func allIn(ids, set []int64) bool {
	in := make(map[int64]bool, len(set))
	for _, id := range set {
		in[id] = true
	}
	for _, id := range ids {
		if !in[id] {
			return false
		}
	}
	return true
}
