package vendorwork

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// DueDate is the vendor's own due date a write gives its tasks: Set false
// leaves their dates alone; Set with an invalid At clears them.
type DueDate struct {
	Set bool
	At  pgtype.Timestamptz
}

// dueDateField is an optional due date in a request body: absent leaves the
// tasks' dates alone, null clears them, an ISO 8601 date sets them.
type dueDateField struct {
	set   bool
	value *string
}

func (f *dueDateField) UnmarshalJSON(b []byte) error {
	f.set = true
	return json.Unmarshal(b, &f.value)
}

// parse is the field as a DueDate; false for a malformed date.
func (f dueDateField) parse() (DueDate, bool) {
	if !f.set {
		return DueDate{}, true
	}
	at, ok := httputil.ParseDeadline(f.value)
	return DueDate{Set: true, At: at}, ok
}

// HandleSetDueDate — POST /api/vendor-work/tasks/due-date with
// {"task_ids": [...], "due_date": "<ISO 8601>"} or {"due_date": null}: sets
// the vendor's own due date on up to 200 of its open tasks, or clears it.
func (h *Handler) HandleSetDueDate(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskIDs []int64      `json:"task_ids"`
		DueDate dueDateField `json:"due_date"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	due, ok := req.DueDate.parse()
	if !ok || !due.Set {
		httputil.BadRequest(w, "due_date must be an ISO 8601 date, or null to clear it")
		return
	}
	n, err := h.SetDueDate(r.Context(), req.TaskIDs, due.At)
	if httputil.ServiceError(w, err, "update", "task") {
		return
	}
	httputil.Data(w, map[string]any{"updated": n, "due_date": formatDueDate(due.At)})
}

// SetDueDate sets the vendor's own due date on its tasks taskIDs (1 to 200),
// or clears it with an invalid at, and reports how many. Every task must be
// an open task of the vendor and the date no later than any task's client
// deadline, or nothing changes.
func (s *Service) SetDueDate(ctx context.Context, taskIDs []int64, at pgtype.Timestamptz) (int, error) {
	ids, ok := httputil.DistinctIDs(taskIDs, maxIDList)
	if !ok {
		return 0, errTaskIDs
	}
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.LockVendorTasks(ctx, db.LockVendorTasksParams{Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
			return err
		}
		tasks, err := openVendorTasks(ctx, q, sc, ids, errDueDateDone)
		if err != nil {
			return err
		}
		return writeDueDate(ctx, q, sc, tasks, DueDate{Set: true, At: at})
	})
	if err != nil {
		return 0, err
	}
	return len(ids), nil
}

// writeDueDate gives the locked open tasks the vendor's due date, when due
// says to: never later than a task's client deadline. A task without a client
// deadline takes any date.
func writeDueDate(ctx context.Context, q db.Querier, sc scope, tasks []db.ListVendorTasksByIDsRow, due DueDate) error {
	if !due.Set {
		return nil
	}
	ids := make([]int64, len(tasks))
	for i, t := range tasks {
		ids[i] = t.ID
		if due.At.Valid && t.Deadline.Valid && due.At.Time.After(t.Deadline.Time) {
			return httputil.NewClientError(fmt.Sprintf(
				"The due date is after the client's deadline (%s). Pick that date or an earlier one.",
				t.Deadline.Time.UTC().Format("Jan 2, 2006 15:04 UTC")))
		}
	}
	_, err := q.SetVendorTaskDeadlines(ctx, db.SetVendorTaskDeadlinesParams{
		VendorDeadline: due.At, Ids: ids, VendorTenantID: &sc.vendorID,
	})
	if err != nil {
		return fmt.Errorf("set vendor due date: %w", err)
	}
	return nil
}

// errDueDateDone refuses a due date on a task already done.
var errDueDateDone = httputil.NewClientError("a completed task keeps its due date")

// openVendorTasks loads the vendor's tasks ids; every one must exist and be
// open, else done is the error.
func openVendorTasks(ctx context.Context, q db.Querier, sc scope, ids []int64, done error) ([]db.ListVendorTasksByIDsRow, error) {
	tasks, err := q.ListVendorTasksByIDs(ctx, db.ListVendorTasksByIDsParams{Ids: ids, VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
	if err != nil {
		return nil, err
	}
	if len(tasks) != len(ids) {
		return nil, errTaskNotFound
	}
	for _, t := range tasks {
		if t.Status != "pending" && t.Status != "in_progress" {
			return nil, done
		}
	}
	return tasks, nil
}

// formatDueDate is a date as the API returns it: RFC 3339 in UTC, or nil.
func formatDueDate(at pgtype.Timestamptz) *string {
	if !at.Valid {
		return nil
	}
	s := at.Time.UTC().Format("2006-01-02T15:04:05Z07:00")
	return &s
}
