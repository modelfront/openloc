package project

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/pipeline"
	"openloc/internal/projectevents"
)

// Trash, behind DELETE /api/projects/{id}, GET /api/projects/trash and
// POST /api/projects/{id}/restore. A deleted project that is not a draft
// stays in Trash for TrashDays: every read leaves it out, and an owner or
// admin may restore it with its files, jobs, translations, settings and
// assignments, in the status it had. The projectdelete sweep purges it after.

// TrashDays is how long a deleted project stays in Trash.
const TrashDays = 30

const trashListMaxLimit = 100

var errDeleteForbidden = httputil.NewForbiddenError("insufficient permissions")

// Delete marks the project deleted. A draft is to be purged at once
// (purgeNow); any other project goes to Trash, its automation stops, and
// project.trashed is recorded.
// Without admin only a draft may be deleted: the manager filling the wizard
// in throws it away with Discard. An unknown, foreign or deleted project is
// pgx.ErrNoRows.
func (h *Handler) Delete(ctx context.Context, tenantID, id int64, admin bool) (purgeNow bool, err error) {
	err = database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		// Locked, so the status read here is the one the delete sees: a draft
		// published meanwhile waits for this transaction.
		p, err := q.LockLiveProject(ctx, db.LockLiveProjectParams{ID: id, TenantID: tenantID})
		if err != nil {
			return err
		}
		draft := p.Status == db.ProjectStatusDraft
		if !admin && !draft {
			return errDeleteForbidden
		}
		if _, err := q.MarkProjectDeleted(ctx, db.MarkProjectDeletedParams{
			ID: id, TenantID: tenantID, DraftOnly: !admin, TrashDays: TrashDays,
		}); err != nil {
			return fmt.Errorf("mark deleted: %w", err)
		}
		purgeNow = draft
		if draft {
			return nil
		}
		if err := q.StopProjectJobsForTrash(ctx, db.StopProjectJobsForTrashParams{
			TenantID: tenantID, ProjectID: id,
			AiLabel: pipeline.StoppedStepLabel(pipeline.PhaseQEAPE, pipeline.RunState{}),
			MtLabel: pipeline.StoppedStepLabel("", pipeline.RunState{}),
		}); err != nil {
			return fmt.Errorf("stop the project's automation: %w", err)
		}
		actorID, actorName := projectevents.ActorFromContext(ctx)
		return projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: id,
			TenantID:  tenantID,
			Type:      projectevents.TypeProjectTrashed,
			ActorID:   actorID,
			ActorName: actorName,
			Details:   map[string]any{"status": string(p.Status)},
		})
	})
	return purgeNow, err
}

// Restore takes a project out of Trash, retries its failed connector
// deliveries and records project.restored. A project not in Trash, past its
// time there, or of another tenant is pgx.ErrNoRows.
func (h *Handler) Restore(ctx context.Context, tenantID, id int64) (db.Project, error) {
	var project db.Project
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		p, err := q.RestoreProject(ctx, db.RestoreProjectParams{ID: id, TenantID: tenantID})
		if err != nil {
			return err
		}
		project = p
		if err := q.RearmProjectCMSDeliveries(ctx, db.RearmProjectCMSDeliveriesParams{TenantID: tenantID, ProjectID: id}); err != nil {
			return fmt.Errorf("retry the project's connector deliveries: %w", err)
		}
		actorID, actorName := projectevents.ActorFromContext(ctx)
		return projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: id,
			TenantID:  tenantID,
			Type:      projectevents.TypeProjectRestored,
			ActorID:   actorID,
			ActorName: actorName,
			Details:   map[string]any{"status": string(p.Status)},
		})
	})
	if err != nil {
		return db.Project{}, err
	}
	return project, nil
}

// HandleDeleteForever — DELETE /api/projects/trash/{projectID}. Owner/admin.
// Deletes a project in Trash for good now, instead of after its time there:
// it is purged with everything it owns and can no longer be restored. A
// project not in Trash, past its time there, or of another tenant is a 404.
func (h *Handler) HandleDeleteForever(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	n, err := h.queries.DueTrashedProject(r.Context(), db.DueTrashedProjectParams{ID: id, TenantID: tenantID})
	if httputil.ServiceError(w, err, "delete", "project") {
		return
	}
	if n == 0 {
		httputil.NotFound(w, "project")
		return
	}
	if h.purge(w, r, tenantID, id) {
		httputil.NoContent(w)
	}
}

// HandleRestore — POST /api/projects/{projectID}/restore. Owner/admin.
func (h *Handler) HandleRestore(w http.ResponseWriter, r *http.Request) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	project, err := h.Restore(r.Context(), auth.TenantIDFromContext(r.Context()), id)
	if err != nil {
		WriteServiceError(w, err, "restore", "project")
		return
	}
	httputil.Data(w, project)
}

// HandleListTrash — GET /api/projects/trash?q=&cursor=&limit=. Owner/admin.
// The projects in Trash, newest first.
func (h *Handler) HandleListTrash(w http.ResponseWriter, r *http.Request) {
	page := httputil.ParseCursor(r, trashListMaxLimit)
	params := db.ListTrashedProjectsParams{
		TenantID: auth.TenantIDFromContext(r.Context()),
		Cursor:   page.Cursor,
		Lim:      page.Limit + 1,
	}
	if q := strings.TrimSpace(r.URL.Query().Get("q")); q != "" {
		params.Q = &q
	}
	rows, err := h.queries.ListTrashedProjects(r.Context(), params)
	if httputil.ServiceError(w, err, "list", "trash") {
		return
	}
	hasMore := int32(len(rows)) > page.Limit
	if hasMore {
		rows = rows[:page.Limit]
	}
	var nextCursor int64
	if hasMore && len(rows) > 0 {
		nextCursor = rows[len(rows)-1].ID
	}
	httputil.Paginated(w, rows, nextCursor, hasMore, -1)
}
