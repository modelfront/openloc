package trackertest

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"openloc/pkg/trackerapi"
)

// Ask adds the support team's questions with answer options to an issue,
// which then waits for information, and returns the id of the entry.
func (f *Fake) Ask(issueID int64, questions ...trackerapi.QuestionView) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	i := f.find(issueID)
	if i == nil {
		return 0
	}
	body, status := "The support team asks.", "needs_info"
	i.Status = status
	id := int64(len(i.Comments) + 1)
	i.Comments = append(i.Comments, trackerapi.CommentView{ID: id, AuthorSide: "operator", AuthorName: "The support team",
		Body: &body, Status: &status, Attachments: []trackerapi.AttachmentView{},
		Questions: &trackerapi.QuestionsView{Items: questions, Open: true}, CreatedAt: time.Now().UTC()})
	return id
}

// answer is POST AnswersPath: whoever sees the issue answers the open
// questions of one entry, once, one answer per question.
func (f *Fake) answer(w http.ResponseWriter, c Call, entry string, i *Issue) {
	var in trackerapi.Answers
	if json.Unmarshal(c.Body, &in) != nil {
		writeError(w, http.StatusBadRequest, "Bad Request", "invalid request body")
		return
	}
	var asked *trackerapi.CommentView
	for n := range i.Comments {
		if entry == strconv.FormatInt(i.Comments[n].ID, 10) && i.Comments[n].Questions != nil {
			asked = &i.Comments[n]
		}
	}
	switch {
	case asked == nil:
		writeError(w, http.StatusNotFound, "Not Found", "not found")
		return
	case !asked.Questions.Open:
		writeError(w, http.StatusBadRequest, "Bad Request", "These questions are already answered.")
		return
	case len(in.Answers) != len(asked.Questions.Items):
		writeError(w, http.StatusBadRequest, "Bad Request", "Answer every question.")
		return
	}
	lines := make([]string, 0, len(in.Answers))
	for n, a := range in.Answers {
		q := &asked.Questions.Items[n]
		switch {
		case a.Option != nil && a.Other == "" && *a.Option >= 0 && *a.Option < len(q.Options):
			q.Answer = &trackerapi.AnswerView{Text: q.Options[*a.Option]}
		case a.Option == nil && strings.TrimSpace(a.Other) != "":
			q.Answer = &trackerapi.AnswerView{Text: a.Other, Other: true}
		default:
			writeError(w, http.StatusBadRequest, "Bad Request", "Pick one option or write your own answer.")
			return
		}
		lines = append(lines, q.Answer.Text)
	}
	now := time.Now().UTC()
	asked.Questions.Open, asked.Questions.AnsweredBy, asked.Questions.AnsweredSide = false, c.Actor.User.Name, "reporter"
	asked.Questions.AnsweredAt, asked.Questions.Extra = &now, in.Extra
	i.Status = "open"
	uid, body, to := c.Actor.User.ID, strings.Join(lines, "\n"), asked.ID
	i.Comments = append(i.Comments, trackerapi.CommentView{ID: int64(len(i.Comments) + 1), AuthorID: &uid,
		AuthorSide: "reporter", AuthorName: c.Actor.User.Name, Body: &body, AnswersTo: &to,
		Attachments: []trackerapi.AttachmentView{}, CreatedAt: now})
	writeJSON(w, http.StatusCreated, f.detail(c.Actor, i))
}
