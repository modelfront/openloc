package editor

import (
	"net/http"

	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/httputil"
)

// HandleEdits answers GET /api/jobs/{jobID}/editor/edits: who last edited
// each row of the scope by hand, and when. The editor loads it only for its
// Edited by and Edited date filters.
func (h *Handler) HandleEdits(w http.ResponseWriter, r *http.Request) {
	scope, ok := h.scope(w, r)
	if !ok {
		return
	}
	rows, err := h.queries.ListEditorEdits(r.Context(), db.ListEditorEditsParams{
		TargetLanguage: scope.TargetLanguage, FileIds: scope.FileIDs(), TenantID: scope.TenantID,
		ViewerVendorID: auth.ActingVendorID(r.Context()),
		ViewTaskIds:    scope.ViewTasks,
	})
	if err != nil {
		httputil.ServiceError(w, err, "list", "edits")
		return
	}
	httputil.Data(w, buildEdits(rows))
}

// buildEdits turns the edit rows into one array per field, and lists each
// editor once, in the order they first appear.
func buildEdits(rows []db.ListEditorEditsRow) Edits {
	out := Edits{
		SegmentIDs: make([]int64, len(rows)), UserIDs: make([]int64, len(rows)),
		EditedAt: make([]pgtype.Timestamptz, len(rows)), Editors: []Editor{},
	}
	seen := map[int64]bool{}
	for i, r := range rows {
		out.SegmentIDs[i] = r.SegmentID
		out.UserIDs[i] = r.UserID
		out.EditedAt[i] = r.EditedAt
		if !seen[r.UserID] {
			seen[r.UserID] = true
			out.Editors = append(out.Editors, Editor{ID: r.UserID, Name: r.UserName})
		}
	}
	return out
}
