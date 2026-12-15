package analytics

import (
	"net/http"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// Handler provides the productivity endpoints.
type Handler struct {
	queries db.Querier
}

func NewHandler(q db.Querier) *Handler {
	return &Handler{queries: q}
}

func wordsPerHour(words int32, timeMs int64) float64 {
	if timeMs <= 0 {
		return 0
	}
	hours := float64(timeMs) / 3_600_000
	if hours < 0.001 {
		return 0
	}
	return float64(words) / hours
}

// HandleProjectProductivity returns per-translator productivity for a
// project.
func (h *Handler) HandleProjectProductivity(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	entries, err := ProjectProductivity(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), projectID)
	if err != nil {
		if httputil.DBError(w, err, "project") {
			return
		}
		httputil.ServerError(w, "get", "productivity")
		return
	}
	httputil.Data(w, entries)
}

// HandleProjectStepProductivity returns per-workflow-step, per-translator
// productivity for a project. Where HandleProjectProductivity
// credits only the last editor, this attributes every confirm to the step it
// happened in.
func (h *Handler) HandleProjectStepProductivity(w http.ResponseWriter, r *http.Request) {
	projectID, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	entries, err := ProjectStepProductivity(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), projectID)
	if err != nil {
		if httputil.DBError(w, err, "project") {
			return
		}
		httputil.ServerError(w, "get", "step productivity")
		return
	}
	httputil.Data(w, entries)
}

// HandleOrgProductivity returns org-wide productivity for ?from=&to=
// (YYYY-MM-DD). Defaults to the last 30 days; an unparsable date falls back to
// its default.
func (h *Handler) HandleOrgProductivity(w http.ResponseWriter, r *http.Request) {
	from, to := DefaultProductivityRange(time.Now())
	if t, err := parseDate(r.URL.Query().Get("from")); err == nil {
		from = t
	}
	if t, err := parseDate(r.URL.Query().Get("to")); err == nil {
		to = t
	}
	entries, err := OrgProductivity(r.Context(), h.queries, auth.TenantIDFromContext(r.Context()), from, to)
	if err != nil {
		httputil.ServerError(w, "get", "productivity")
		return
	}
	httputil.Data(w, entries)
}

// DefaultProductivityRange is the org report's default window: the last 30
// days, through the end of today.
func DefaultProductivityRange(now time.Time) (from, to time.Time) {
	return now.AddDate(0, 0, -30), now.AddDate(0, 0, 1)
}

func parseDate(s string) (time.Time, error) {
	return time.Parse("2006-01-02", s)
}
