package project

import (
	"context"
	"fmt"
	"net/http"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
)

// Archive and unarchive, behind POST /api/projects/{id}/archive and
// /unarchive and shared with the public API and the MCP tools. An archived
// project is read-only (projectarchive) and left out of the project list, the
// task lists and the reminders. Its status stays as it was, so unarchiving
// gives it back.

var (
	errArchiveDraft   = httputil.NewConflictError("A draft can't be archived. Discard it instead.")
	errArchiveRunning = httputil.NewConflictError(
		"Automation is still running on this project. Wait for it to finish, or stop it, then archive the project.")
)

// Archive archives a published project and records project.archived. A
// project already archived comes back unchanged. A draft, or a project with
// automation queued or running, is a ConflictError; an unknown or foreign
// project pgx.ErrNoRows.
func (h *Handler) Archive(ctx context.Context, tenantID, id int64) (db.Project, error) {
	return h.setArchived(ctx, tenantID, id, true)
}

// Unarchive puts an archived project back in the list with the status it had
// and records project.unarchived. A project not archived comes back unchanged.
func (h *Handler) Unarchive(ctx context.Context, tenantID, id int64) (db.Project, error) {
	return h.setArchived(ctx, tenantID, id, false)
}

func (h *Handler) setArchived(ctx context.Context, tenantID, id int64, archived bool) (db.Project, error) {
	var project db.Project
	err := database.InTx(ctx, h.pool, func(_ pgx.Tx, q db.Querier) error {
		p, err := q.LockLiveProject(ctx, db.LockLiveProjectParams{ID: id, TenantID: tenantID})
		if err != nil {
			return err
		}
		project = p
		if p.ArchivedAt.Valid == archived {
			return nil
		}
		if archived {
			if p.Status == db.ProjectStatusDraft {
				return errArchiveDraft
			}
			running, err := q.CountRunningProjectJobs(ctx, id)
			if err != nil {
				return fmt.Errorf("count running jobs: %w", err)
			}
			if running > 0 {
				return errArchiveRunning
			}
		}
		project, err = q.SetProjectArchived(ctx, db.SetProjectArchivedParams{Archived: archived, ID: id, TenantID: tenantID})
		if err != nil {
			return fmt.Errorf("set archived: %w", err)
		}
		eventType := projectevents.TypeProjectUnarchived
		if archived {
			eventType = projectevents.TypeProjectArchived
		}
		actorID, actorName := projectevents.ActorFromContext(ctx)
		return projectevents.EmitInTx(ctx, q, projectevents.Event{
			ProjectID: id,
			TenantID:  tenantID,
			Type:      eventType,
			ActorID:   actorID,
			ActorName: actorName,
			Details:   map[string]any{"status": string(project.Status)},
		})
	})
	if err != nil {
		return db.Project{}, err
	}
	return project, nil
}

// HandleArchive — POST /api/projects/{projectID}/archive. Manager-level.
func (h *Handler) HandleArchive(w http.ResponseWriter, r *http.Request) {
	h.handleSetArchived(w, r, h.Archive, "archive")
}

// HandleUnarchive — POST /api/projects/{projectID}/unarchive. Manager-level.
func (h *Handler) HandleUnarchive(w http.ResponseWriter, r *http.Request) {
	h.handleSetArchived(w, r, h.Unarchive, "unarchive")
}

func (h *Handler) handleSetArchived(w http.ResponseWriter, r *http.Request,
	set func(context.Context, int64, int64) (db.Project, error), verb string) {
	id, err := httputil.ParseID(r, "projectID")
	if err != nil {
		httputil.BadRequest(w, "invalid project ID")
		return
	}
	project, err := set(r.Context(), auth.TenantIDFromContext(r.Context()), id)
	if err != nil {
		WriteServiceError(w, err, verb, "project")
		return
	}
	httputil.Data(w, project)
}
