package notification

import (
	"fmt"

	"openloc/internal/emaillayout"
	"openloc/internal/langcode"
)

// The notices about a vendor's answer to its client's tasks: a decline and a
// proposed deadline for the client, the client's verdict on the deadline for
// the vendor's managers. A notice about several tasks of one project names
// the count (TaskCount); about one, the task.

// deadlineText is how a notice prints a proposed deadline.
func deadlineText(e Event) string {
	return e.DeadlineAt.Format("Jan 2, 2006 3:04 PM")
}

// taskText names one task, or the count of several.
func taskText(e Event) string {
	if e.TaskCount > 1 {
		return taskCount(e.TaskCount)
	}
	return fmt.Sprintf("the %q step for %s (%s)", e.StepName, e.FileName, e.TargetLang)
}

func vendorAnswerSubject(e Event) string {
	one := fmt.Sprintf("%s — %s (%s)", e.StepName, e.FileName, e.TargetLang)
	switch {
	case e.Type == EventVendorTaskDeclined && e.TaskCount > 1:
		return fmt.Sprintf("%s declined %s in %s", e.VendorOrgName, taskCount(e.TaskCount), e.ProjectName)
	case e.Type == EventVendorTaskDeclined:
		return fmt.Sprintf("Declined by %s: %s", e.VendorOrgName, one)
	case e.Type == EventVendorDeadlineProposed && e.TaskCount > 1:
		return fmt.Sprintf("%s proposes a new deadline for %s in %s", e.VendorOrgName, taskCount(e.TaskCount), e.ProjectName)
	case e.Type == EventVendorDeadlineProposed:
		return fmt.Sprintf("New deadline proposed by %s: %s", e.VendorOrgName, one)
	case e.Approved && e.TaskCount > 1:
		return fmt.Sprintf("%s approved the deadline of %s in %s", e.ClientOrgName, taskCount(e.TaskCount), e.ProjectName)
	case e.Approved:
		return fmt.Sprintf("Deadline approved: %s", one)
	case e.TaskCount > 1:
		return fmt.Sprintf("%s did not approve the deadline of %s in %s", e.ClientOrgName, taskCount(e.TaskCount), e.ProjectName)
	default:
		return fmt.Sprintf("Deadline not approved: %s", one)
	}
}

func vendorAnswerPreview(e Event) string {
	switch {
	case e.Type == EventVendorTaskDeclined:
		return fmt.Sprintf("%s declined %s in project %s. Reason: %s", e.VendorOrgName, taskText(e), e.ProjectName, e.Reason)
	case e.Type == EventVendorDeadlineProposed:
		return fmt.Sprintf("%s proposes %s as the deadline of %s in project %s. Approve or reject it on the project's Tasks tab.",
			e.VendorOrgName, deadlineText(e), taskText(e), e.ProjectName)
	case e.Approved && e.DeadlineAt.IsZero():
		return fmt.Sprintf("%s approved the deadlines you proposed for %s in project %s. %s accepted.",
			e.ClientOrgName, taskText(e), e.ProjectName, theTasksAre(e))
	case e.Approved:
		return fmt.Sprintf("%s approved %s as the deadline of %s in project %s. %s accepted.",
			e.ClientOrgName, deadlineText(e), taskText(e), e.ProjectName, theTasksAre(e))
	default:
		return fmt.Sprintf("%s did not approve the deadline you proposed for %s in project %s. %s for your answer again.",
			e.ClientOrgName, taskText(e), e.ProjectName, theTasksWait(e))
	}
}

// renderVendorAnswer is the email of a vendor answer notice.
func renderVendorAnswer(e Event, baseURL string) (emaillayout.Email, error) {
	c := emaillayout.Content{Preheader: vendorAnswerPreview(e), Details: []emaillayout.Row{{Label: "Project", Value: e.ProjectName}}}
	if e.TaskCount <= 1 {
		c.Details = append(c.Details,
			emaillayout.Row{Label: "File", Value: e.FileName},
			emaillayout.Row{Label: "Language", Value: langcode.Label(e.TargetLang)},
			emaillayout.Row{Label: "Step", Value: e.StepName})
	}
	path, button := fmt.Sprintf("/projects/%d", e.ProjectID), "Open the project's tasks"
	switch {
	case e.Type == EventVendorTaskDeclined:
		c.Heading = fmt.Sprintf("%s declined %s", e.VendorOrgName, taskCountOrTask(e))
		c.Body = emaillayout.Join(
			emaillayout.P("The work is back with your organization. Assign it again on the project's Tasks tab."),
			emaillayout.Callout("Reason", e.Reason))
	case e.Type == EventVendorDeadlineProposed:
		c.Heading = fmt.Sprintf("%s proposes a new deadline", e.VendorOrgName)
		c.Body = emaillayout.P("%s asks for %s. Approve or reject it on the project's Tasks tab; the vendor does not start until then.",
			emaillayout.Strong(e.VendorOrgName), emaillayout.Strong(deadlineText(e)))
	default:
		path, button = "/tasks", "Open tasks"
		switch {
		case e.Approved && e.TaskCount > 1:
			c.Heading = fmt.Sprintf("Your deadline is approved for %s", taskCount(e.TaskCount))
			c.Body = emaillayout.P("%s approved the deadlines you proposed. The tasks are accepted; assign them on your Tasks page.",
				emaillayout.Strong(e.ClientOrgName))
		case e.Approved:
			c.Heading = "Your deadline is approved"
			c.Body = emaillayout.P("%s approved %s. The task is accepted; assign it on your Tasks page.",
				emaillayout.Strong(e.ClientOrgName), emaillayout.Strong(deadlineText(e)))
		case e.TaskCount > 1:
			c.Heading = fmt.Sprintf("Your deadline is not approved for %s", taskCount(e.TaskCount))
			c.Body = emaillayout.P("%s kept its own deadlines. Accept the tasks, decline them or propose another deadline on your Tasks page.",
				emaillayout.Strong(e.ClientOrgName))
		default:
			c.Heading = "Your deadline is not approved"
			c.Body = emaillayout.P("%s kept its own deadline. Accept the task, decline it or propose another deadline on your Tasks page.",
				emaillayout.Strong(e.ClientOrgName))
		}
	}
	if url := emaillayout.AppURL(baseURL, path); url != "" {
		c.Button = &emaillayout.Button{Label: button, URL: url}
	}
	c.Footer = settingsFooter(baseURL, "Sent by OpenLoc about work you sent to or took from another organization.")
	return emaillayout.Render(baseURL, c)
}

// theTasksAre is "The task is" or "The tasks are".
func theTasksAre(e Event) string {
	if e.TaskCount > 1 {
		return "The tasks are"
	}
	return "The task is"
}

// theTasksWait is "The task waits" or "The tasks wait".
func theTasksWait(e Event) string {
	if e.TaskCount > 1 {
		return "The tasks wait"
	}
	return "The task waits"
}

// taskCountOrTask is "a task" or "n tasks".
func taskCountOrTask(e Event) string {
	if e.TaskCount > 1 {
		return taskCount(e.TaskCount)
	}
	return "a task"
}
