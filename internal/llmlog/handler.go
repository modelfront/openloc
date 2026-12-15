package llmlog

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
)

// maxPageLimit is low because one call carries up to 2 × 32 KiB of text.
const maxPageLimit = 50

// Handler serves the org's own calls to the AI and MT "Logs" tabs.
type Handler struct{ svc *Service }

func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// HandleList is GET /api/llm-calls: the caller's org's calls, newest first.
// Query: kind (comma list of mt, qe, ape, extension), job_id, file_id,
// project_id, from and to (RFC 3339), cursor (the previous page's cursor) and
// limit. Managers and up.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httputil.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	q, msg := parseQuery(r)
	if msg != "" {
		httputil.BadRequest(w, msg)
		return
	}
	res, err := h.svc.ForTenant(r.Context(), claims.TenantID, q)
	switch {
	case errors.Is(err, ErrNotFound):
		httputil.NotFound(w, "job, file or project")
		return
	case errors.Is(err, ErrNoLog):
		httputil.NotFound(w, "LLM call log")
		return
	case err != nil:
		logging.Error(r.Context(), err, "list llm calls failed", "llm-calls-list-failed")
		httputil.ServerError(w, "list", "LLM calls")
		return
	}
	entries := res.Entries
	if entries == nil {
		entries = []llmdebug.Entry{}
	}
	resp := map[string]any{
		"data":     entries,
		"cursor":   res.Next,
		"has_more": res.Next != 0,
		"partial":  res.Partial,
	}
	if !res.Oldest.IsZero() {
		resp["oldest"] = res.Oldest.UTC().Format(time.RFC3339)
	}
	httputil.JSON(w, http.StatusOK, resp)
}

// HandleGet is GET /api/llm-calls/{callID}: one of the caller's org's calls,
// for a link to it. A call of another org and a call the log no longer keeps
// are the same 404. Managers and up.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	claims, ok := auth.ClaimsFromContext(r.Context())
	if !ok {
		httputil.Error(w, http.StatusUnauthorized, "unauthorized")
		return
	}
	e, err := h.svc.Call(r.Context(), claims.TenantID, chi.URLParam(r, "callID"))
	switch {
	case errors.Is(err, ErrNotFound):
		httputil.NotFound(w, "LLM call")
		return
	case errors.Is(err, ErrNoLog):
		httputil.NotFound(w, "LLM call log")
		return
	case err != nil:
		logging.Error(r.Context(), err, "get llm call failed", "llm-call-get-failed")
		httputil.ServerError(w, "load", "LLM call")
		return
	}
	httputil.Data(w, e)
}

// parseQuery reads the filters; a non-empty message is a bad request.
func parseQuery(r *http.Request) (Query, string) {
	v := r.URL.Query()
	p := httputil.ParseCursor(r, maxPageLimit)
	q := Query{Limit: int(p.Limit), Before: uint64(p.Cursor)}
	if raw := v.Get("kind"); raw != "" {
		for k := range strings.SplitSeq(raw, ",") {
			if !ValidKind(k) {
				return q, "kind must be a comma list of mt, qe, ape and extension"
			}
			q.Kinds = append(q.Kinds, k)
		}
	}
	for _, id := range []struct {
		name string
		dst  *int64
	}{{"job_id", &q.JobID}, {"file_id", &q.FileID}, {"project_id", &q.ProjectID}} {
		raw := v.Get(id.name)
		if raw == "" {
			continue
		}
		n, err := strconv.ParseInt(raw, 10, 64)
		if err != nil || n <= 0 {
			return q, id.name + " must be a positive number"
		}
		*id.dst = n
	}
	for _, t := range []struct {
		name string
		dst  *time.Time
	}{{"from", &q.From}, {"to", &q.To}} {
		raw := v.Get(t.name)
		if raw == "" {
			continue
		}
		ts, err := time.Parse(time.RFC3339, raw)
		if err != nil {
			return q, t.name + " must be an RFC 3339 time"
		}
		*t.dst = ts
	}
	return q, ""
}
