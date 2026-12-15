package vendorwork

import (
	"context"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/notification"
)

// errNotReady refuses a send-back when a task no longer waits for delivery:
// delivered, sent back or taken back meanwhile.
var errNotReady = httputil.NewConflictError("a task is no longer waiting for delivery; reload to see where it stands")

// HandleReadyCount — GET /api/vendor-work/tasks/ready-count: how many of the
// vendor's tasks were handed in and wait for delivery. For the vendor's admins
// and project managers.
func (h *Handler) HandleReadyCount(w http.ResponseWriter, r *http.Request) {
	n, err := h.ReadyCount(r.Context())
	if httputil.ServiceError(w, err, "count", "vendor tasks") {
		return
	}
	httputil.Data(w, map[string]int32{"count": n})
}

// ReadyCount is how many of the vendor's tasks were handed in and wait for
// delivery.
func (s *Service) ReadyCount(ctx context.Context) (int32, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	return s.queries.CountVendorReadyTasks(ctx, db.CountVendorReadyTasksParams{VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
}

// HandleReturnedCount — GET /api/vendor-work/tasks/returned-count:
// ReturnedCount. For the vendor's admins and project managers.
func (h *Handler) HandleReturnedCount(w http.ResponseWriter, r *http.Request) {
	n, err := h.ReturnedCount(r.Context())
	if httputil.ServiceError(w, err, "count", "vendor tasks") {
		return
	}
	httputil.Data(w, map[string]int32{"count": n})
}

// ReturnedCount is how many of the vendor's tasks a later step sent back and
// nobody holds: they wait for an admin or project manager to pass them on.
func (s *Service) ReturnedCount(ctx context.Context) (int32, error) {
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	return s.queries.CountVendorReturnedTasks(ctx, db.CountVendorReturnedTasksParams{VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
}

// HandleSendBack — POST /api/vendor-work/tasks/send-back with
// {"task_ids": [...]}: SendBack.
func (h *Handler) HandleSendBack(w http.ResponseWriter, r *http.Request) {
	var req struct {
		TaskIDs []int64 `json:"task_ids"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	n, err := h.SendBack(r.Context(), req.TaskIDs)
	if httputil.ServiceError(w, err, "send back", "tasks") {
		return
	}
	httputil.Data(w, map[string]any{"sent_back": n})
}

// SendBack sends up to 200 handed-in tasks of the vendor back to whoever has
// them, who may open and complete them again, and reports how many. All or
// nothing: a task that no longer waits for delivery refuses the whole call.
func (s *Service) SendBack(ctx context.Context, taskIDs []int64) (int, error) {
	ids, ok := httputil.DistinctIDs(taskIDs, maxIDList)
	if !ok {
		return 0, errTaskIDs
	}
	sc, err := s.scope(ctx)
	if err != nil {
		return 0, err
	}
	var rows []db.SendBackVendorTasksRow
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.LockVendorTasks(ctx, db.LockVendorTasksParams{Ids: ids, VendorTenantID: &sc.vendorID}); err != nil {
			return err
		}
		var err error
		rows, err = q.SendBackVendorTasks(ctx, db.SendBackVendorTasksParams{Ids: ids, VendorTenantID: &sc.vendorID, ClientTenantID: sc.clientID})
		if err == nil && len(rows) != len(ids) {
			return errNotReady
		}
		return err
	})
	if err != nil {
		return 0, err
	}
	s.notifySentBack(ctx, sc, rows)
	return len(rows), nil
}

// notifySentBack tells each person whose task came back, in the vendor's bell,
// with the sent-back notice the client's own reviewers send.
func (s *Service) notifySentBack(ctx context.Context, sc scope, rows []db.SendBackVendorTasksRow) {
	if s.notify == nil {
		return
	}
	actor := auth.UserIDFromContext(ctx)
	name := ""
	if u, err := s.queries.GetUser(ctx, actor); err == nil {
		name = u.Name
	}
	for _, t := range rows {
		if t.AssignedTo == nil || *t.AssignedTo == actor {
			continue
		}
		s.notify(ctx, notification.Event{
			Type: notification.EventRejection, TenantID: sc.vendorID, RecipientID: *t.AssignedTo,
			ActorID: actor, ActorName: name, JobID: t.JobID, ProjectID: t.ProjectID, ProjectName: t.ProjectName,
			FileName: t.FileName, TargetLang: t.TargetLanguage, StepName: t.StepName,
		})
	}
}
