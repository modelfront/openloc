package notification

import (
	"fmt"
	"html/template"
	"net/url"
	"strconv"
	"strings"
	"time"

	"openloc/internal/emaillayout"
	"openloc/internal/langcode"
)

// Subject returns the email subject line for an event.
func Subject(e Event) string {
	switch e.Type {
	case EventAssignment:
		if e.PreviousStep != "" {
			return fmt.Sprintf("Ready to start: %s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
		}
		return fmt.Sprintf("You've been assigned to %s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
	case EventAssignmentUpcoming:
		return fmt.Sprintf("Coming up: %s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
	case EventTasksAssigned:
		if e.FilteredView {
			return fmt.Sprintf("You've been assigned %s in a view of %s", taskCount(e.TaskCount), e.ProjectName)
		}
		return fmt.Sprintf("You've been assigned %s in %s", taskCount(e.TaskCount), e.ProjectName)
	case EventRejection:
		return fmt.Sprintf("Step rejected: %s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
	case EventCompletion:
		return fmt.Sprintf("Workflow completed: %s (%s)", e.FileName, e.TargetLang)
	case EventDeadline:
		return fmt.Sprintf("Deadline approaching: %s (%s)", e.FileName, e.TargetLang)
	case EventPortalRequestReady:
		return portalSubject(e)
	case EventMTFailed:
		return fmt.Sprintf("Machine translation failed: %s (%s)", e.FileName, e.TargetLang)
	case EventJobFailed:
		return fmt.Sprintf("Job failed: %s (%s)", e.FileName, e.TargetLang)
	case EventIssueUpdated:
		return fmt.Sprintf("Update on your issue: %s", e.IssueTitle)
	case EventIssueResolved:
		return fmt.Sprintf("Issue resolved: %s", e.IssueTitle)
	case EventVendorAdminAdded:
		return fmt.Sprintf("%s has a new admin: %s", e.VendorOrgName, e.MemberName)
	case EventJoinRequested:
		if e.JoinPortal {
			return fmt.Sprintf("%s asks to use your translation portal", e.MemberName)
		}
		return fmt.Sprintf("%s asks to join your organization", e.MemberName)
	case EventAIKeyLimit:
		if e.KeyModel != "" {
			if e.LimitLevel >= 100 {
				return fmt.Sprintf("%s key %q reached its monthly token limit for %s", e.KeyVendor, e.KeyName, e.KeyModel)
			}
			return fmt.Sprintf("%s key %q used %d%% of its monthly token limit for %s", e.KeyVendor, e.KeyName, e.LimitLevel, e.KeyModel)
		}
		if e.LimitLevel >= 100 {
			return fmt.Sprintf("%s key %q reached its monthly token limit", e.KeyVendor, e.KeyName)
		}
		return fmt.Sprintf("%s key %q used %d%% of its monthly token limit", e.KeyVendor, e.KeyName, e.LimitLevel)
	case EventVendorTaskReceived:
		return fmt.Sprintf("%s sent you %s in %s", e.ClientOrgName, taskCount(e.TaskCount), e.ProjectName)
	case EventVendorTaskReady:
		return fmt.Sprintf("Ready to deliver: %s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
	case EventCommentMention:
		return fmt.Sprintf("%s mentioned you — %s (%s)", e.ActorName, e.FileName, e.TargetLang)
	case EventCommentReply:
		return fmt.Sprintf("%s replied to a comment — %s (%s)", e.ActorName, e.FileName, e.TargetLang)
	case EventVendorTaskDeclined, EventVendorDeadlineProposed, EventVendorDeadlineAnswered:
		return vendorAnswerSubject(e)
	case EventVendorDeadlineMoved:
		return fmt.Sprintf("%s moved the deadline of %s in %s", e.ClientOrgName, taskCount(e.TaskCount), e.ProjectName)
	case EventVendorDueSoon:
		return fmt.Sprintf("%s due to %s within 24 hours in %s", taskCount(e.TaskCount), e.ClientOrgName, e.ProjectName)
	default:
		return "OpenLoc notification"
	}
}

// IssueSubject is the subject of every email about one issue, to the support
// team and to the reporter alike: one subject per issue, so mail apps keep
// the issue's emails in one conversation. title is the title at filing, which
// a rename does not change.
func IssueSubject(id int64, title string) string {
	return fmt.Sprintf("Issue #%d: %s", id, title)
}

// EmailSubject is the subject of an event's email. A job email is titled by
// its project alone, so every email about a project lands in one inbox
// thread; the file and language are in the body. An issue update takes the
// issue's own subject. Anything else uses the bell's subject.
func EmailSubject(e Event) string {
	if e.Type == EventIssueUpdated {
		title := e.IssueSubjectTitle
		if title == "" {
			title = e.IssueTitle
		}
		return IssueSubject(e.IssueID, title)
	}
	if isProjectEmail(e) && e.ProjectName != "" {
		return "[OpenLoc] " + e.ProjectName
	}
	return Subject(e)
}

// EmailThread is the conversation an event's email belongs to: the event's
// own thread when it has one, else the project's for a job email. A project
// thread has no root email; every email refers to the same id. The id holds
// the app's host and the tenant, so two deployments or orgs never share one.
func EmailThread(e Event, baseURL string) emaillayout.Thread {
	if e.Thread != (emaillayout.Thread{}) || !isProjectEmail(e) || e.ProjectID <= 0 {
		return e.Thread
	}
	host := "openloc"
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return emaillayout.Thread{ID: fmt.Sprintf("project-%d-%d.%s", e.TenantID, e.ProjectID, host)}
}

// isProjectEmail reports whether e's email is about a job in a project.
func isProjectEmail(e Event) bool {
	switch e.Type {
	case EventAssignment, EventAssignmentUpcoming, EventTasksAssigned, EventRejection, EventCompletion, EventDeadline, EventVendorTaskReady,
		EventCommentMention, EventCommentReply,
		EventVendorTaskDeclined, EventVendorDeadlineProposed:
		return true
	}
	return false
}

// BodyPreview returns a short plain-text preview for the notification list.
func BodyPreview(e Event) string {
	switch e.Type {
	case EventAssignment:
		preview := fmt.Sprintf("You've been assigned to the \"%s\" step for %s (%s) in project %s.", e.StepName, e.FileName, e.TargetLang, e.ProjectName)
		if e.PreviousStep != "" {
			preview = fmt.Sprintf("%s is done. The \"%s\" step for %s (%s) in project %s is ready for you.", e.PreviousStep, e.StepName, e.FileName, e.TargetLang, e.ProjectName)
		}
		if !e.DeadlineAt.IsZero() {
			preview += " Due " + dueShort(e.DeadlineAt) + "."
		}
		if e.Comment != "" {
			preview += " Comment: " + e.Comment
		}
		return preview
	case EventAssignmentUpcoming:
		preview := fmt.Sprintf("You're assigned the \"%s\" step for %s (%s) in project %s", e.StepName, e.FileName, e.TargetLang, e.ProjectName)
		if !e.DeadlineAt.IsZero() {
			preview += ", due " + dueShort(e.DeadlineAt)
		}
		return preview + ". " + startsAfter(e) + " You'll get another notification when it's ready."
	case EventTasksAssigned:
		return tasksAssignedSummary(e)
	case EventRejection:
		if e.Reason != "" {
			return fmt.Sprintf("Your work on \"%s\" for %s (%s) was rejected by %s. Reason: %s", e.StepName, e.FileName, e.TargetLang, e.ActorName, e.Reason)
		}
		return fmt.Sprintf("Your work on \"%s\" for %s (%s) was rejected by %s.", e.StepName, e.FileName, e.TargetLang, e.ActorName)
	case EventCompletion:
		return fmt.Sprintf("All workflow steps completed for %s (%s) in project %s.", e.FileName, e.TargetLang, e.ProjectName)
	case EventDeadline:
		return fmt.Sprintf("Deadline approaching for %s (%s) in project %s — due %s.", e.FileName, e.TargetLang, e.ProjectName, e.DeadlineAt.Format("Jan 2, 2006 3:04 PM"))
	case EventMTFailed, EventJobFailed:
		return e.Reason
	case EventPortalRequestReady:
		return portalPreview(e)
	case EventIssueUpdated:
		return issueUpdateSummary(e)
	case EventIssueResolved:
		return "The support team resolved an issue your organization reported."
	case EventVendorAdminAdded:
		return fmt.Sprintf("Promoted by %s.", e.ActorName)
	case EventJoinRequested:
		return "Invite them or dismiss the request in the Team list."
	case EventAIKeyLimit:
		calls := "AI calls with this key"
		if e.KeyModel != "" {
			calls = "AI calls to " + e.KeyModel + " with this key"
		}
		if e.LimitLevel >= 100 {
			return fmt.Sprintf("%s stop until the 1st (UTC) or until an owner or admin raises the limit of %s tokens on Integrations.", calls, groupDigits(e.Limit))
		}
		return fmt.Sprintf("The limit is %s tokens. At the limit, %s stop until the 1st (UTC).", groupDigits(e.Limit), calls)
	case EventVendorTaskReceived:
		if !queuedForAnswer(e) {
			return fmt.Sprintf("%s from %s in project %s, on your Tasks page.", taskCount(e.TaskCount), e.ClientOrgName, e.ProjectName)
		}
		return fmt.Sprintf("%s from %s in project %s wait for your answer on your Tasks page.", taskCount(e.TaskCount), e.ClientOrgName, e.ProjectName)
	case EventVendorTaskDeclined, EventVendorDeadlineProposed, EventVendorDeadlineAnswered:
		return vendorAnswerPreview(e)
	case EventVendorTaskReady:
		preview := fmt.Sprintf("%s completed the \"%s\" step for %s (%s) in project %s. It is ready to deliver.", e.ActorName, e.StepName, e.FileName, e.TargetLang, e.ProjectName)
		if e.Comment != "" {
			preview += " Comment: " + e.Comment
		}
		return preview
	case EventCommentMention, EventCommentReply:
		return commentPreview(e)
	case EventVendorDeadlineMoved:
		return fmt.Sprintf("%s set an earlier deadline on %s in project %s, so your due date there now matches it.", e.ClientOrgName, taskCount(e.TaskCount), e.ProjectName)
	case EventVendorDueSoon:
		return fmt.Sprintf("%s in project %s %s not delivered yet. The first is due to %s %s.", taskCount(e.TaskCount), e.ProjectName, areOrIs(e.TaskCount), e.ClientOrgName, e.DeadlineAt.Format("Jan 2, 2006 3:04 PM"))
	default:
		return ""
	}
}

// areOrIs is the verb for n tasks.
func areOrIs(n int) string {
	if n == 1 {
		return "is"
	}
	return "are"
}

// issueUpdateSummary is one line for the bell: the new status, the comment, or both.
func issueUpdateSummary(e Event) string {
	switch {
	case e.IssueStatus != "" && e.Reason != "":
		return fmt.Sprintf("Status: %s. %s", e.IssueStatus, e.Reason)
	case e.IssueStatus != "":
		return fmt.Sprintf("Status: %s.", e.IssueStatus)
	default:
		return e.Reason
	}
}

// RenderHTML renders the email body for an event. baseURL is the app's
// origin; without it the email has no button or settings link.
func RenderHTML(e Event, baseURL string) (emaillayout.Email, error) {
	if e.Type == EventIssueUpdated {
		return renderIssueUpdate(e, baseURL)
	}
	switch e.Type {
	case EventVendorTaskReceived:
		return renderVendorTasks(e, baseURL)
	case EventVendorTaskDeclined, EventVendorDeadlineProposed, EventVendorDeadlineAnswered:
		return renderVendorAnswer(e, baseURL)
	case EventVendorDeadlineMoved, EventVendorDueSoon:
		return renderVendorProject(e, baseURL)
	case EventPortalRequestReady:
		return renderPortalReady(e, baseURL)
	}
	if e.Type == EventTasksAssigned {
		return renderTasksAssigned(e, baseURL)
	}
	if e.Type == EventCommentMention || e.Type == EventCommentReply {
		return renderComment(e, baseURL)
	}
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Heading:   heading(e.Type),
		Details: []emaillayout.Row{
			{Label: "Project", Value: e.ProjectName},
			{Label: "File", Value: e.FileName},
			{Label: "Language", Value: langcode.Label(e.TargetLang)},
		},
	}
	buttonLabel := "Open job"
	switch e.Type {
	case EventAssignment:
		c.Body = emaillayout.P("You've been assigned to the %s step.", emaillayout.Strong(e.StepName))
		if e.PreviousStep != "" {
			c.Heading = "Your step is ready to start"
			c.Body = emaillayout.P("%s is done. You can start the %s step now.", emaillayout.Strong(e.PreviousStep), emaillayout.Strong(e.StepName))
		}
		addDue(&c, e)
		if e.Comment != "" {
			c.Body = emaillayout.Join(c.Body, emaillayout.Callout("Comment", e.Comment))
		}
		if e.ActorName != "" {
			c.Details = append(c.Details, emaillayout.Row{Label: "Assigned by", Value: e.ActorName})
		}
		buttonLabel = "Open task"
	case EventAssignmentUpcoming:
		c.Body = emaillayout.Join(
			emaillayout.P("You're assigned the %s step.", emaillayout.Strong(e.StepName)),
			emaillayout.P("%s We'll email you again when it's ready.", startsAfter(e)),
		)
		addDue(&c, e)
		if e.ActorName != "" {
			c.Details = append(c.Details, emaillayout.Row{Label: "Assigned by", Value: e.ActorName})
		}
		buttonLabel = "View task"
	case EventRejection:
		c.Body = emaillayout.P("The %s step was sent back for revision.", emaillayout.Strong(e.StepName))
		if e.Reason != "" {
			c.Body = emaillayout.Join(c.Body, emaillayout.Callout("Reason", e.Reason))
		}
		if e.ActorName != "" {
			c.Details = append(c.Details, emaillayout.Row{Label: "Rejected by", Value: e.ActorName})
		}
	case EventCompletion:
		c.Body = emaillayout.P("All workflow steps are done for %s.", emaillayout.Strong(e.FileName))
	case EventDeadline:
		c.Body = emaillayout.P("%s is due %s.", emaillayout.Strong(e.FileName), emaillayout.Strong(e.DeadlineAt.Format("January 2, 2006 at 3:04 PM")))
		c.Details = append(c.Details, emaillayout.Row{Label: "Current step", Value: e.StepName})
	case EventVendorTaskReady:
		c.Body = emaillayout.P("%s completed the %s step. Deliver it to your client, or send it back.", emaillayout.Strong(e.ActorName), emaillayout.Strong(e.StepName))
		if e.Comment != "" {
			c.Body = emaillayout.Join(c.Body, emaillayout.Callout("Comment", e.Comment))
		}
		buttonLabel = "Review task"
	}

	if e.ProjectID > 0 && e.JobID > 0 {
		if url := emaillayout.AppURL(baseURL, fmt.Sprintf("/projects/%d/jobs/%d/edit", e.ProjectID, e.JobID)); url != "" {
			c.Button = &emaillayout.Button{Label: buttonLabel, URL: url}
		}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about a job you work on.")
	return emaillayout.Render(baseURL, c)
}

// renderIssueUpdate is the email for an operator's comment or status change on
// an issue the recipient reported.
func renderIssueUpdate(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Heading:   heading(e.Type),
		Body:      emaillayout.P("%s", emaillayout.Strong(e.IssueTitle)),
	}
	if e.IssueStatus != "" {
		c.Body = emaillayout.Join(c.Body, emaillayout.P("The status is now %s.", emaillayout.Strong(e.IssueStatus)))
	}
	if e.Reason != "" {
		c.Body = emaillayout.Join(c.Body, emaillayout.Callout("Comment", e.Reason))
	}
	if e.Link != "" {
		c.Button = &emaillayout.Button{Label: "View the issue", URL: e.Link}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about an issue you reported.")
	return emaillayout.Render(baseURL, c)
}

// renderVendorTasks is the email to a vendor's managers when a client puts
// tasks in its queue.
func renderVendorTasks(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Heading:   fmt.Sprintf("New work from %s", e.ClientOrgName),
		Body:      emaillayout.P("%s sent your organization %s.", emaillayout.Strong(e.ClientOrgName), emaillayout.Strong(taskCount(e.TaskCount))),
		Details:   []emaillayout.Row{{Label: "Project", Value: e.ProjectName}},
	}
	if queuedForAnswer(e) {
		c.Body = emaillayout.Join(c.Body, emaillayout.P("Accept them, decline them or propose another deadline on your Tasks page."))
	}
	if url := emaillayout.AppURL(baseURL, "/tasks"); url != "" {
		c.Button = &emaillayout.Button{Label: "Open tasks", URL: url}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about your organization's tasks.")
	return emaillayout.Render(baseURL, c)
}

// queuedForAnswer reports whether a "tasks received" notice is the one to the
// vendor's managers about tasks entering its queue, which wait for their
// answer. The other one, to a member given several tasks, names the manager
// who gave them (ActorID); those tasks were accepted already.
func queuedForAnswer(e Event) bool {
	return e.Type == EventVendorTaskReceived && e.ActorID == 0
}

// renderVendorProject is the email to a vendor's managers about the client's
// deadlines of their tasks on one project: moved earlier, or close.
func renderVendorProject(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Details:   []emaillayout.Row{{Label: "Project", Value: e.ProjectName}},
	}
	if e.Type == EventVendorDeadlineMoved {
		c.Heading = "Your due dates moved"
		c.Body = emaillayout.P("%s set a deadline earlier than your own due date on %s. Your due date there now matches the new deadline.",
			emaillayout.Strong(e.ClientOrgName), emaillayout.Strong(taskCount(e.TaskCount)))
	} else {
		c.Heading = fmt.Sprintf("Due to %s soon", e.ClientOrgName)
		c.Body = emaillayout.P("%s %s not delivered yet. The first is due %s.",
			emaillayout.Strong(taskCount(e.TaskCount)), areOrIs(e.TaskCount), emaillayout.Strong(e.DeadlineAt.Format("January 2, 2006 at 3:04 PM")))
	}
	if url := emaillayout.AppURL(baseURL, fmt.Sprintf("/projects/%d", e.ProjectID)); url != "" {
		c.Button = &emaillayout.Button{Label: "Open project", URL: url}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about your organization's tasks.")
	return emaillayout.Render(baseURL, c)
}

// taskCount is "1 task" or "n tasks".
func taskCount(n int) string {
	if n == 1 {
		return "1 task"
	}
	return fmt.Sprintf("%d tasks", n)
}

// settingsFooter is the footer of an email the recipient can mute: why they
// got it, then a link to their notification settings. Empty without the app's
// origin, so the email keeps the default footer.
func settingsFooter(baseURL, why string) template.HTML {
	settings := emaillayout.AppURL(baseURL, "/settings")
	if settings == "" {
		return ""
	}
	return emaillayout.Text("%s %s", why, emaillayout.Link(settings, "Notification settings"))
}

func heading(t EventType) string {
	switch t {
	case EventAssignment:
		return "You've been assigned a new step"
	case EventAssignmentUpcoming:
		return "You have a step coming up"
	case EventRejection:
		return "Your step was rejected"
	case EventCompletion:
		return "Workflow completed"
	case EventDeadline:
		return "Deadline approaching"
	case EventIssueUpdated:
		return "Your issue has an update"
	case EventVendorTaskReady:
		return "A task is ready to deliver"
	case EventCommentMention:
		return "You were mentioned in a comment"
	case EventCommentReply:
		return "New reply to a comment"
	default:
		return ""
	}
}

// renderTasksAssigned is the email to a person given several tasks of one
// project at once.
func renderTasksAssigned(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{
		Preheader: BodyPreview(e),
		Heading:   "You've been assigned new tasks",
		Body:      emaillayout.P("%s", tasksAssignedSummary(e)),
		Details:   []emaillayout.Row{{Label: "Project", Value: e.ProjectName}},
	}
	if e.ActorName != "" {
		c.Details = append(c.Details, emaillayout.Row{Label: "Assigned by", Value: e.ActorName})
	}
	if url := emaillayout.AppURL(baseURL, "/tasks"); url != "" {
		c.Button = &emaillayout.Button{Label: "Open tasks", URL: url}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about a job you work on.")
	return emaillayout.Render(baseURL, c)
}

// tasksAssignedSummary says how many of the tasks can start now and how
// many wait for an earlier step.
func tasksAssignedSummary(e Event) string {
	waiting := e.TaskCount - e.ReadyCount
	where := "in project " + e.ProjectName
	if e.FilteredView {
		where = "in a view of project " + e.ProjectName
	}
	switch {
	case waiting == 0:
		return fmt.Sprintf("%s %s, ready to start now.", taskCount(e.TaskCount), where)
	case e.ReadyCount == 0:
		return fmt.Sprintf("%s %s. They start once the steps before them are done; you'll get a notification for each.", taskCount(e.TaskCount), where)
	default:
		return fmt.Sprintf("%s %s: %d ready to start now, %d once the steps before them are done.", taskCount(e.TaskCount), where, e.ReadyCount, waiting)
	}
}

// startsAfter is the sentence that says what a waiting task waits for.
func startsAfter(e Event) string {
	if e.PreviousStep == "" {
		return "It starts when the job starts."
	}
	return fmt.Sprintf("It starts once %s is done.", e.PreviousStep)
}

// addDue adds the task's due date to an email's details.
func addDue(c *emaillayout.Content, e Event) {
	if !e.DeadlineAt.IsZero() {
		c.Details = append(c.Details, emaillayout.Row{Label: "Due", Value: dueLong(e.DeadlineAt)})
	}
}

// dueShort and dueLong write a due date in UTC, the zone a notice can name
// without knowing the reader's.
func dueShort(t time.Time) string { return t.UTC().Format("Jan 2, 2006 3:04 PM") + " UTC" }
func dueLong(t time.Time) string  { return t.UTC().Format("January 2, 2006 at 3:04 PM") + " UTC" }

// groupDigits writes n with comma thousands separators: 1,000,000.
func groupDigits(n int64) string {
	s := strconv.FormatInt(n, 10)
	neg := strings.HasPrefix(s, "-")
	s = strings.TrimPrefix(s, "-")
	var b strings.Builder
	for i, r := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(r)
	}
	if neg {
		return "-" + b.String()
	}
	return b.String()
}
