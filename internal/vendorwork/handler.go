// Package vendorwork serves a vendor organization's side of the work its
// client sends it: the projects with its tasks, the task queue, and the
// assignment of a task to one of its own members. Every route runs in the
// vendor org's own tenant; every query is scoped by the vendor and by its
// client, so nothing reaches another client or another vendor.
//
// Access: listing the projects and assigning is for the vendor's admins and
// project managers; every member lists their own tasks.
package vendorwork

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/analysis"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
)

// Handler serves the vendor-work routes over the Service.
type Handler struct {
	*Service
}

// NewHandler builds the handler and its service; notify and analyses may be
// nil.
func NewHandler(q db.Querier, pool database.TxBeginner, notify func(context.Context, notification.Event), jobs JobLister, analyses analysis.Enqueuer) *Handler {
	return &Handler{Service: NewService(q, pool, notify, jobs, analyses)}
}

func limitParam(r *http.Request) int32 {
	n, err := strconv.Atoi(r.URL.Query().Get("limit"))
	if err != nil || n <= 0 {
		return defaultLimit
	}
	return int32(min(n, maxLimit))
}

// HandleListProjects — GET /api/vendor-work/projects?cursor=: the client's
// projects with tasks for this vendor, newest first.
func (h *Handler) HandleListProjects(w http.ResponseWriter, r *http.Request) {
	page, err := h.ListProjects(r.Context(), limitParam(r), r.URL.Query().Get("cursor"))
	if httputil.ServiceError(w, err, "list", "vendor projects") {
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]any{"data": page.Projects, "has_more": page.Cursor != "", "cursor": page.Cursor})
}

// HandleGetProject — GET /api/vendor-work/projects/{projectID}: one project
// as the vendor sees it (GetProject).
func (h *Handler) HandleGetProject(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	v, err := h.GetProject(r.Context(), id)
	if httputil.ServiceError(w, err, "get", "project") {
		return
	}
	httputil.Data(w, map[string]any{"project": v.Project, "jobs": v.Jobs, "tasks": v.Tasks})
}

// HandleListTasks — GET /api/vendor-work/tasks?view=mine|all|queued|ready&cursor=:
// the vendor's open tasks (ListTasks).
func (h *Handler) HandleListTasks(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	page, err := ListTasks(r.Context(), h.queries, TaskView(q.Get("view")), limitParam(r), q.Get("cursor"))
	if httputil.ServiceError(w, err, "list", "vendor tasks") {
		return
	}
	httputil.JSON(w, http.StatusOK, map[string]any{"data": page.Tasks, "has_more": page.Cursor != "", "cursor": page.Cursor})
}

// taskCursor encodes the keyset (deadline, id); no deadline sorts last.
func taskCursor(deadline pgtype.Timestamptz, id int64) string {
	d := "inf"
	if deadline.Valid {
		d = strconv.FormatInt(deadline.Time.UnixMicro(), 10)
	}
	return d + "_" + strconv.FormatInt(id, 10)
}

func parseTaskCursor(c string) (pgtype.Timestamptz, int64, error) {
	for i := len(c) - 1; i >= 0; i-- {
		if c[i] != '_' {
			continue
		}
		id, err := strconv.ParseInt(c[i+1:], 10, 64)
		if err != nil {
			return pgtype.Timestamptz{}, 0, err
		}
		if c[:i] == "inf" {
			return pgtype.Timestamptz{InfinityModifier: pgtype.Infinity, Valid: true}, id, nil
		}
		us, err := strconv.ParseInt(c[:i], 10, 64)
		if err != nil {
			return pgtype.Timestamptz{}, 0, err
		}
		return pgtype.Timestamptz{Time: time.UnixMicro(us), Valid: true}, id, nil
	}
	return pgtype.Timestamptz{}, 0, errors.New("no separator")
}
