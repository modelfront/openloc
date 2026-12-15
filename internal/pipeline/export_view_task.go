package pipeline

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
	"openloc/internal/projectevents"
	"openloc/internal/reviewdoc"
)

// errViewTaskEmpty refuses a download or an upload for a created task that
// holds no segment now.
var errViewTaskEmpty = httputil.NewClientError(
	"This task holds no segments now: its view is not ready, or its files have moved on to their next step.")

// ViewTaskFiles is the files the created task taskID of the tenant's filtered
// view viewID holds segments of. pgx.ErrNoRows for a view that is not the
// tenant's, or a task that is not the view's; a client error when the task
// holds no segment now.
func ViewTaskFiles(ctx context.Context, q db.Querier, tenantID, viewID, taskID int64) ([]db.ListViewTaskFilesRow, error) {
	rows, err := q.ListViewTaskFiles(ctx, db.ListViewTaskFilesParams{ViewTaskID: taskID, ViewID: viewID, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("list view task files: %w", err)
	}
	if len(rows) > 0 {
		return rows, nil
	}
	if _, err := q.GetTaskView(ctx, db.GetTaskViewParams{ID: viewID, TenantID: tenantID}); err != nil {
		return nil, err
	}
	tasks, err := q.ListTaskViewTasks(ctx, []int64{viewID})
	if err != nil {
		return nil, fmt.Errorf("list view tasks: %w", err)
	}
	for _, t := range tasks {
		if t.ID == taskID {
			return nil, errViewTaskEmpty
		}
	}
	return nil, pgx.ErrNoRows
}

// ViewTaskFormats are the downloads a filtered view task has: the bilingual
// ones, which carry chosen segments. A translated file or the upload is the
// whole document, never one task's share of it.
const ViewTaskFormats = "xliff, sdlxliff, review_docx, review_xlsx"

// viewTaskFormat checks a view task download's format; "" is the XLIFF.
func viewTaskFormat(format string) (string, bool) {
	switch format {
	case "", "xliff":
		return "xliff", true
	case "sdlxliff":
		return format, true
	}
	_, ok := reviewdoc.ParseFormat(format)
	return format, ok
}

// ExportViewTask is the file's download in format (viewTaskFormat) with only
// the segments the filtered view task viewTaskID holds of it. Its rows keep
// the file's ids and its name the file's, so the file's own import takes it
// back as well. The caller checked the task is the tenant's.
func (s *Service) ExportViewTask(ctx context.Context, tenantID, fileID int64, sourceLang, targetLang string, viewTaskID int64, format string, includeLocked bool) ([]byte, string, error) {
	ids, err := s.queries.ListViewTaskSegmentIDs(ctx, db.ListViewTaskSegmentIDsParams{
		FileID: fileID, TargetLanguage: targetLang, ViewTaskID: viewTaskID,
	})
	if err != nil {
		return nil, "", fmt.Errorf("list view task segments: %w", err)
	}
	keep := make(map[int64]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	switch format {
	case "xliff":
		return s.exportBilingualXLIFF(ctx, tenantID, fileID, sourceLang, targetLang, keep)
	case "sdlxliff":
		return s.exportBilingualSDLXLIFF(ctx, tenantID, fileID, sourceLang, targetLang, keep)
	}
	review, _ := reviewdoc.ParseFormat(format)
	return s.exportReview(ctx, tenantID, fileID, sourceLang, targetLang, review, includeLocked, keep)
}

// keepSegments is rows, only those of the segments in keep when it is not nil.
func keepSegments(rows []db.ListAllForBilingualExportRow, keep map[int64]bool) []db.ListAllForBilingualExportRow {
	if keep == nil {
		return rows
	}
	return slices.DeleteFunc(rows, func(r db.ListAllForBilingualExportRow) bool { return !keep[r.SegmentID] })
}

// HandleExportViewTask downloads a created task of a filtered view in one of
// the bilingual formats (`?format=`, ViewTaskFormats; the XLIFF by default,
// `include_locked=false` as for a review file): one file per joined file it
// holds segments of, each with only those segments; several come as one ZIP.
// Managers (the route's gate).
func (h *Handler) HandleExportViewTask(w http.ResponseWriter, r *http.Request) {
	viewID, err := httputil.ParseID(r, "viewID")
	if err != nil {
		httputil.BadRequest(w, "invalid view ID")
		return
	}
	taskID, err := httputil.ParseID(r, "taskID")
	if err != nil {
		httputil.BadRequest(w, "invalid task ID")
		return
	}
	format, ok := viewTaskFormat(r.URL.Query().Get("format"))
	if !ok {
		httputil.BadRequest(w, fmt.Sprintf("unsupported format %q (expected: %s)", r.URL.Query().Get("format"), ViewTaskFormats))
		return
	}
	includeLocked := IncludeLocked(r)
	tenantID := auth.TenantIDFromContext(r.Context())
	rows, err := ViewTaskFiles(r.Context(), h.queries, tenantID, viewID, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.NotFound(w, "view")
		return
	}
	if httputil.ServiceError(w, err, "export", "view task") {
		return
	}
	items := make([]downloadItem, len(rows))
	for i, row := range rows {
		file := db.File{ID: row.FileID, Name: row.FileName, ProjectID: row.ProjectID}
		jobID := row.JobID
		items[i] = downloadItem{
			build: func(ctx context.Context) (string, []byte, error) {
				data, name, err := h.service.ExportViewTask(ctx, tenantID, row.FileID, row.SourceLanguage, row.TargetLanguage, taskID, format, includeLocked)
				return name, data, err
			},
			events: []projectevents.Event{jobExportedEvent(tenantID, file, &jobID, row.TargetLanguage, format)},
		}
	}
	first := rows[0]
	h.serveDownload(w, r, first.ProjectID, items, format,
		fmt.Sprintf("%s_%s_task-%d_%s.zip", first.ProjectName, first.TargetLanguage, first.TaskOrder+1, format))
}
