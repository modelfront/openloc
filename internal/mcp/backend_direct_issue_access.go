package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"openloc/internal/tracker"
	"openloc/pkg/trackerapi"
)

// The issue tools act as the app's Reported issues page does, through the
// tracker's instance API as the caller: they see and act on what the caller
// sees there (an owner, admin or project manager the organization's issues,
// anyone else their own), and never the support team's side.

// maxIssuePage is the app's own page cap for the issue lists.
const maxIssuePage = 100

func (b *directBackend) ListIssues(ctx context.Context, in ListIssuesIn) (IssueList, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueList{}, err
	}
	f := tracker.Filter{Statuses: in.Statuses, Kinds: in.Kinds, Areas: in.Areas, Severities: in.Severities,
		Search: in.Query, Sort: in.Sort}
	page, err := svc.List(ctx, m, f, in.Cursor, min(clampLimit(in.Limit), maxIssuePage))
	if err != nil {
		return IssueList{}, trackerErr(err, "list issues")
	}
	total, err := svc.Count(ctx, m, f)
	if err != nil {
		return IssueList{}, trackerErr(err, "count issues")
	}
	out := IssueList{Issues: make([]IssueSummary, 0, len(page.Data)), Count: len(page.Data), Total: total,
		NextCursor: page.Cursor, HasMore: page.HasMore}
	for _, v := range page.Data {
		out.Issues = append(out.Issues, issueSummary(v))
	}
	return out, nil
}

func (b *directBackend) GetIssue(ctx context.Context, in IssueIDIn) (IssueThread, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueThread{}, err
	}
	d, err := svc.Get(ctx, m, in.IssueID)
	if err != nil {
		return IssueThread{}, trackerErr(err, "get issue")
	}
	return issueThread(d)
}

func (b *directBackend) ReplyToIssue(ctx context.Context, in ReplyToIssueIn) (IssueThread, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueThread{}, err
	}
	d, err := svc.Comment(ctx, m, in.IssueID, in.Text)
	if err != nil {
		return IssueThread{}, trackerErr(err, "reply to issue")
	}
	return issueThread(d)
}

func (b *directBackend) ConfirmIssueFix(ctx context.Context, in IssueIDIn) (IssueThread, error) {
	return b.issueAction(ctx, in.IssueID, (*tracker.Service).Confirm, "confirm issue fix")
}

func (b *directBackend) ReopenIssue(ctx context.Context, in IssueIDIn) (IssueThread, error) {
	return b.issueAction(ctx, in.IssueID, (*tracker.Service).Reopen, "reopen issue")
}

// issueAction runs one of the reporter's actions on an issue as the caller.
func (b *directBackend) issueAction(ctx context.Context, issueID int64,
	act func(*tracker.Service, context.Context, tracker.Member, int64) (trackerapi.IssueDetail, error), what string) (IssueThread, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueThread{}, err
	}
	d, err := act(svc, ctx, m, issueID)
	if err != nil {
		return IssueThread{}, trackerErr(err, what)
	}
	return issueThread(d)
}

// AnswerIssueQuestions sends the caller's answers to the open questions of
// one entry. An option is given by its text and sent as its index.
func (b *directBackend) AnswerIssueQuestions(ctx context.Context, in AnswerIssueQuestionsIn) (IssueThread, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueThread{}, err
	}
	d, err := svc.Get(ctx, m, in.IssueID)
	if err != nil {
		return IssueThread{}, trackerErr(err, "get issue")
	}
	answers, err := issueAnswers(d.Comments, in)
	if err != nil {
		return IssueThread{}, err
	}
	d, err = svc.Answer(ctx, m, in.IssueID, in.EntryID, answers)
	if err != nil {
		return IssueThread{}, trackerErr(err, "answer issue questions")
	}
	return issueThread(d)
}

// issueAnswers checks the answers against the questions the entry asks and
// turns each option's text into its index.
func issueAnswers(comments []trackerapi.CommentView, in AnswerIssueQuestionsIn) (trackerapi.Answers, error) {
	var qs *trackerapi.QuestionsView
	for _, c := range comments {
		if c.ID == in.EntryID {
			qs = c.Questions
		}
	}
	switch {
	case qs == nil:
		return trackerapi.Answers{}, invalidf("entry %d of this issue asks no questions with options; read the issue again", in.EntryID)
	case !qs.Open:
		return trackerapi.Answers{}, invalidf("these questions are already answered; send a reply to add something")
	case len(in.Answers) != len(qs.Items):
		return trackerapi.Answers{}, invalidf("give one answer per question: the entry asks %d, you gave %d", len(qs.Items), len(in.Answers))
	}
	out := trackerapi.Answers{Answers: make([]trackerapi.Answer, 0, len(in.Answers)), Extra: in.Extra}
	for n, a := range in.Answers {
		option, other := oneSpaced(a.Option), strings.TrimSpace(a.Other)
		switch {
		case (option == "") == (other == ""):
			return trackerapi.Answers{}, invalidf("answer %d: give either option or other", n+1)
		case other != "":
			out.Answers = append(out.Answers, trackerapi.Answer{Other: other})
		default:
			i := slices.IndexFunc(qs.Items[n].Options, func(o string) bool { return oneSpaced(o) == option })
			if i < 0 {
				return trackerapi.Answers{}, invalidf("answer %d: %q is not an option of that question; use the exact text of one, or other", n+1, option)
			}
			out.Answers = append(out.Answers, trackerapi.Answer{Option: &i})
		}
	}
	return out, nil
}

// oneSpaced is s with every run of white space as one space and none at the
// ends: an option that came back through a reply button reads like that.
func oneSpaced(s string) string { return strings.Join(strings.Fields(s), " ") }

func (b *directBackend) UpdateIssue(ctx context.Context, in UpdateIssueIn) (IssueThread, error) {
	svc, m, err := b.issueMember(ctx)
	if err != nil {
		return IssueThread{}, err
	}
	if in.Priority != "" {
		if err := tracker.CheckPriority(in.Priority); err != nil {
			return IssueThread{}, trackerErr(err, "check issue priority")
		}
	}
	areas, area := tracker.UpdateAreas(in.Areas)
	d, err := svc.Update(ctx, m, in.IssueID, trackerapi.Update{
		Kind: nonEmpty(in.Kind), Severity: nonEmpty(in.Severity), ReportedPriority: nonEmpty(in.Priority), Areas: areas, Area: area,
		Title: nonEmpty(in.Title), Description: nonEmpty(in.Description),
	})
	if err != nil {
		return IssueThread{}, trackerErr(err, "update issue")
	}
	return issueThread(d)
}

// nonEmpty is v, or nil when the argument was left empty.
func nonEmpty(v string) *string {
	if v == "" {
		return nil
	}
	return &v
}

func issueSummary(v trackerapi.IssueView) IssueSummary {
	s := IssueSummary{
		ID: v.ID, Kind: v.Kind, Severity: v.Severity, Areas: tracker.ViewAreas(v), Title: v.Title, Status: v.Status,
		LastActivityBy: v.LastActivityBy, CreatedAt: timeString(v.CreatedAt), UpdatedAt: timeString(v.UpdatedAt),
		ResolvedAt: optRFC3339(v.ResolvedAt), ConfirmedAt: optRFC3339(v.ConfirmedAt),
		ReporterName: v.ReporterName, ReporterEmail: v.ReporterEmail, Path: fmt.Sprintf("/issues/%d", v.ID),
	}
	// The tracker answers a question or feedback with an empty priority.
	if p := v.ReportedPriority; p != nil && *p != "" {
		s.Priority = p
	}
	if v.Assignee != nil {
		s.Assignee = v.Assignee.Name
		if s.Assignee == "" {
			s.Assignee = "the support team"
		}
	}
	if d := v.DuplicateOf; d != nil {
		l := issueLink(*d)
		s.DuplicateOf = &l
	}
	return s
}

// issueLink points at another issue as the tracker's view gives it.
func issueLink(r trackerapi.IssueRef) IssueLink {
	return IssueLink{ID: r.ID, Title: r.Title, Status: r.Status, CanOpen: r.CanOpen}
}

func issueThread(d trackerapi.IssueDetail) (IssueThread, error) {
	t := IssueThread{IssueSummary: issueSummary(d.Issue), Description: d.Issue.Description,
		Files: issueFiles(d.Issue.Attachments), Entries: issueEntries(d.Comments)}
	if len(d.Issue.Context) > 0 {
		if err := json.Unmarshal(d.Issue.Context, &t.Context); err != nil {
			return IssueThread{}, fmt.Errorf("issue context: %w", err)
		}
	}
	return t, nil
}

// issueEntries is a conversation as the tools give it. A member's
// conversation holds no internal entry; the support team's marks them.
func issueEntries(comments []trackerapi.CommentView) []IssueEntry {
	out := make([]IssueEntry, 0, len(comments))
	for _, c := range comments {
		e := IssueEntry{AuthorSide: c.AuthorSide, AuthorName: c.AuthorName, Text: c.Body, Status: c.Status,
			Internal: c.Internal, Files: issueFiles(c.Attachments), CreatedAt: timeString(c.CreatedAt),
			ID: c.ID, Questions: issueQuestions(c.Questions), AnswersTo: c.AnswersTo}
		if c.Change != nil {
			e.Change = &IssueChange{Field: c.Change.Field, From: c.Change.From, To: c.Change.To}
		}
		if c.Edit != nil {
			e.Edit = &IssueEdit{TitleEdited: c.Edit.TitleEdited, DescriptionEdited: c.Edit.DescriptionEdited,
				TitleFrom: c.Edit.TitleFrom, TitleTo: c.Edit.TitleTo,
				DescriptionFrom: c.Edit.DescriptionFrom, DescriptionTo: c.Edit.DescriptionTo, TextsRemoved: c.Edit.TextsRemoved}
		}
		out = append(out, e)
	}
	return out
}

func issueQuestions(q *trackerapi.QuestionsView) *IssueQuestions {
	if q == nil {
		return nil
	}
	out := &IssueQuestions{Open: q.Open, Intro: q.Intro, Items: make([]IssueQuestion, 0, len(q.Items)),
		AnsweredBy: q.AnsweredBy, AnsweredSide: q.AnsweredSide, AnsweredAt: optRFC3339(q.AnsweredAt), Extra: q.Extra}
	for _, it := range q.Items {
		item := IssueQuestion{Text: it.Text, Options: it.Options}
		if it.Answer != nil {
			item.Answer, item.AnswerIsOther = it.Answer.Text, it.Answer.Other
		}
		out.Items = append(out.Items, item)
	}
	return out
}

func issueFiles(files []trackerapi.AttachmentView) []IssueFile {
	out := make([]IssueFile, 0, len(files))
	for _, f := range files {
		out = append(out, IssueFile{ID: f.ID, Filename: f.Filename, SizeBytes: f.SizeBytes, IsImage: f.IsImage})
	}
	return out
}

func optRFC3339(t *time.Time) *string {
	if t == nil {
		return nil
	}
	s := timeString(*t)
	return &s
}
