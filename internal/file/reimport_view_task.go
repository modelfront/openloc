package file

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
	"openloc/internal/parser"
	"openloc/internal/pipeline"
)

// onlyViewTaskRows keeps, when the import is for a filtered view task, the
// rows of the segments that task holds: the upload's other units then count
// as not in the file, and the file's other segments as left alone.
func onlyViewTaskRows(ctx context.Context, txq db.Querier, req ReimportRequest, rows []db.ListTranslationsByFileForReimportRow) ([]db.ListTranslationsByFileForReimportRow, error) {
	if req.ViewTaskID == 0 {
		return rows, nil
	}
	ids, err := txq.ListViewTaskSegmentIDs(ctx, db.ListViewTaskSegmentIDsParams{
		FileID: req.FileID, TargetLanguage: req.TargetLanguage, ViewTaskID: req.ViewTaskID,
	})
	if err != nil {
		return nil, fmt.Errorf("list view task segments: %w", err)
	}
	keep := make(map[int64]bool, len(ids))
	for _, id := range ids {
		keep[id] = true
	}
	return slices.DeleteFunc(rows, func(r db.ListTranslationsByFileForReimportRow) bool { return !keep[r.SegmentID] }), nil
}

// HandleReimportViewTask updates a created task of a filtered view from a
// bilingual XLIFF of one of its files, as its download gives them: the
// XLIFF's `original` names the file, and only the task's segments of that
// file change. Same options and report as HandleReimport. Managers (the
// route's gate).
func (h *Handler) HandleReimportViewTask(w http.ResponseWriter, r *http.Request) {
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
	tenantID := auth.TenantIDFromContext(r.Context())
	files, err := pipeline.ViewTaskFiles(r.Context(), h.queries, tenantID, viewID, taskID)
	if errors.Is(err, pgx.ErrNoRows) {
		httputil.NotFound(w, "view")
		return
	}
	if httputil.ServiceError(w, err, "reimport", "view task") {
		return
	}
	name, content, ok := readReimportUpload(w, r)
	if !ok {
		return
	}
	file, err := viewTaskImportFile(files, name, content)
	if err != nil {
		httputil.ServiceError(w, err, "reimport", "view task")
		return
	}
	target, err := h.ResolveReimportTarget(r.Context(), tenantID, file.FileID, file.TargetLanguage)
	if err != nil {
		httputil.ServiceError(w, err, "reimport", "file")
		return
	}
	target.ViewTaskID = taskID
	result, err := h.ImportFile(r.Context(), target, name, content, reimportOptions(r))
	writeReimportResult(w, r, file.FileID, result, err)
}

// viewTaskImportFile is the task's file an uploaded XLIFF is for: the one its
// `original` names.
func viewTaskImportFile(files []db.ListViewTaskFilesRow, name string, content []byte) (db.ListViewTaskFilesRow, error) {
	const again = "Import an XLIFF downloaded from this task."
	if parser.FormatFromFilename(name) != "xliff" {
		return db.ListViewTaskFilesRow{}, httputil.NewClientError("A view task is updated from its bilingual XLIFF (.xlf, .xliff). " + again)
	}
	original, err := parser.XLIFFOriginal(content)
	if err != nil {
		return db.ListViewTaskFilesRow{}, httputil.NewClientError("could not parse XLIFF — check that the file is well-formed")
	}
	if original == "" {
		return db.ListViewTaskFilesRow{}, httputil.NewClientError("This XLIFF does not name its file. " + again)
	}
	var match []db.ListViewTaskFilesRow
	for _, f := range files {
		if f.FileName == original {
			match = append(match, f)
		}
	}
	switch len(match) {
	case 0:
		return db.ListViewTaskFilesRow{}, httputil.NewClientError(fmt.Sprintf("This XLIFF is for %s, which is not one of this task's files. %s", original, again))
	case 1:
		return match[0], nil
	}
	return db.ListViewTaskFilesRow{}, httputil.NewClientError(fmt.Sprintf("Several files of this task are named %s, so the XLIFF does not say which one it is for. Update that file from its own row on the Files list.", original))
}
