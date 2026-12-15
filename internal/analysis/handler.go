package analysis

import (
	"encoding/json"
	"errors"
	"net/http"

	"github.com/jackc/pgx/v5"
	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Enqueuer dispatches the saved-analysis task to the asynq queue. The
// worker (analysis.Service) picks it up and computes breakdowns. nil is
// allowed in tests that exercise the gate without driving the worker.
type Enqueuer interface {
	EnqueueAnalysis(analysisID, tenantID int64) error
}

type Handler struct {
	queries  db.Querier
	enqueuer Enqueuer
}

func NewHandler(q db.Querier, e Enqueuer) *Handler {
	return &Handler{queries: q, enqueuer: e}
}

// createAnalysisRequest is the POST body shape.
type createAnalysisRequest struct {
	Name   string  `json:"name"`    // optional; defaults to "Analysis YYYY-MM-DD HH:MM"
	JobIDs []int64 `json:"job_ids"` // required, non-empty
}

// HandleCreate implements POST /api/projects/{projectID}/analyses. Creates
// an analysis row with status='pending' and enqueues the worker (see Create).
func (h *Handler) HandleCreate(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	var req createAnalysisRequest
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
		httputil.BadRequest(w, "invalid request body: "+err.Error())
		return
	}
	a, err := Create(ctx, h.queries, h.enqueuer, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx),
		CreateInput{ProjectID: projectID, Name: req.Name, JobIDs: req.JobIDs})
	var inputErr InputError
	switch {
	case err == nil:
		httputil.Created(w, a)
	case errors.As(err, &inputErr):
		httputil.BadRequest(w, inputErr.Msg)
	case errors.Is(err, pgx.ErrNoRows):
		httputil.NotFound(w, "project")
	case errors.Is(err, ErrEnqueue):
		httputil.ServerError(w, "enqueue", "analysis")
	default:
		logging.Error(ctx, err, "creating analysis failed", "analysis.create_failed")
		httputil.ServerError(w, "create", "analysis")
	}
}

// HandleList implements GET /api/projects/{projectID}/analyses. Returns
// the list of analyses for the project, most recent first. Detail view
// (per-job breakdowns) is fetched via HandleGet.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	rows, err := List(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), projectID)
	if err != nil {
		if httputil.DBError(w, err, "project") {
			return
		}
		httputil.ServerError(w, "list", "analyses")
		return
	}
	httputil.Data(w, rows)
}

// HandleGet implements GET /api/analyses/{analysisID}. Returns the
// analysis row plus its breakdown rows. Tenant-scoped.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	a, breakdowns, ok := h.load(w, r)
	if !ok {
		return
	}
	httputil.Data(w, map[string]any{
		"analysis":   a,
		"breakdowns": breakdowns,
	})
}

// load reads the analysis named by {analysisID}, tenant-scoped, with its
// breakdown rows. A customer reaches only an analysis of their own portal
// request; any other reads as not found. When it reports false it has
// answered the request.
func (h *Handler) load(w http.ResponseWriter, r *http.Request) (db.Analysis, []db.JobAnalysis, bool) {
	id, err := httputil.ParseID(r, "analysisID")
	if err != nil {
		httputil.BadRequest(w, "invalid analysis ID")
		return db.Analysis{}, nil, false
	}
	a, breakdowns, err := Get(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), id)
	if httputil.DBError(w, err, "analysis") {
		return db.Analysis{}, nil, false
	}
	own, err := auth.CustomerMayReadProject(r.Context(), h.queries, a.ProjectID)
	if err != nil {
		httputil.ServiceError(w, err, "verify", "portal request")
		return db.Analysis{}, nil, false
	}
	if !own {
		// The same answer as a missing id, so no id can be probed.
		httputil.NotFound(w, "analysis")
		return db.Analysis{}, nil, false
	}
	return a, breakdowns, true
}

// HandleDelete implements DELETE /api/analyses/{analysisID}. Soft delete
// (see Delete); an id with no live analysis is a no-op 204.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "analysisID")
	if err != nil {
		httputil.BadRequest(w, "invalid analysis ID")
		return
	}
	if err := Delete(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), nil, id); err != nil && !errors.Is(err, pgx.ErrNoRows) {
		logging.Error(r.Context(), err, "deleting analysis failed", "analysis.delete_failed", logging.AnalysisID(id))
		httputil.ServerError(w, "delete", "analysis")
		return
	}
	httputil.NoContent(w)
}

// ── helpers ──

func uniqueIntCount(s []int64) int {
	seen := map[int64]bool{}
	for _, v := range s {
		seen[v] = true
	}
	return len(seen)
}

func findMissing(want []int64, got []db.ListJobsByIDsForProjectRow) []int64 {
	have := map[int64]bool{}
	for _, r := range got {
		have[r.ID] = true
	}
	var missing []int64
	for _, id := range want {
		if !have[id] {
			missing = append(missing, id)
		}
	}
	return missing
}
