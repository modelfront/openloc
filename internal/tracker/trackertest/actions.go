package trackertest

import (
	"net/http"
	"slices"
	"strings"
	"time"

	"openloc/pkg/trackerapi"
)

// reopenedByReply are the statuses a reporter's reply moves back to open. An
// issue in QA stays in QA: only Reopen moves it.
var reopenedByReply = []string{"resolved", "wont_fix", "duplicate", "needs_info"}

// issueAction answers the reporter's POSTs on one issue: a reply, a
// confirmation of the fix, a reopen.
func (f *Fake) issueAction(w http.ResponseWriter, c Call, action string, i *Issue) {
	a := c.Actor
	switch action {
	case "comments":
		body := c.Form[trackerapi.FieldBody]
		if strings.TrimSpace(body) == "" {
			writeError(w, http.StatusBadRequest, "Bad Request", "Write a comment or attach a file.")
			return
		}
		if slices.Contains(reopenedByReply, i.Status) {
			i.Status = "open"
		}
		uid := a.User.ID
		i.Comments = append(i.Comments, trackerapi.CommentView{ID: int64(len(i.Comments) + 1), AuthorID: &uid,
			AuthorSide: "reporter", AuthorName: a.User.Name, Body: &body, Attachments: []trackerapi.AttachmentView{},
			CreatedAt: time.Now().UTC()})
		writeJSON(w, http.StatusCreated, f.detail(a, i))
	case "confirm":
		if i.Status != "resolved" && i.Status != "qa" || i.ConfirmedAt != nil {
			writeError(w, http.StatusConflict, "Conflict", "Only the fix of an issue in QA or resolved can be confirmed, once.")
			return
		}
		now := time.Now().UTC()
		i.Status, i.ConfirmedAt = "resolved", &now
		writeJSON(w, http.StatusOK, f.detail(a, i))
	case "reopen":
		if i.Status != "qa" {
			writeError(w, http.StatusConflict, "Conflict", "Only an issue in QA can be reopened.")
			return
		}
		i.Status = "open"
		writeJSON(w, http.StatusOK, f.detail(a, i))
	default:
		writeError(w, http.StatusNotFound, "Not Found", "not found")
	}
}
