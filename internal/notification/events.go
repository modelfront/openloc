package notification

import (
	"time"

	"openloc/internal/emaillayout"
)

// EventType represents a notification trigger.
type EventType string

const (
	// A person was given a task in progress, or the task they hold started
	// because the step before it was done (Event.PreviousStep set).
	EventAssignment EventType = "assignment"
	// A person was given a task whose step waits for an earlier one: a
	// heads-up, followed by an assignment when the task starts.
	EventAssignmentUpcoming EventType = "assignment_upcoming"
	// A person was given several tasks of one project in one write.
	EventTasksAssigned EventType = "tasks_assigned"
	EventRejection     EventType = "rejection"
	EventCompletion    EventType = "completion"
	EventDeadline      EventType = "deadline"
	// Every translation of a portal request is done or failed: its customer
	// hears once, instead of once per job (FailedCount, TaskCount).
	EventPortalRequestReady EventType = "portal_request_ready"

	// Failure events are bell only: no org rule, no email.
	EventJobFailed EventType = "job_failed"
	EventMTFailed  EventType = "mt_failed"

	// An operator commented on or changed the status of an issue the
	// recipient reported. Personal: no org rule, but the user may mute the email.
	EventIssueUpdated EventType = "issue_updated"
	// The support team resolved an issue of the recipient's org, reported by
	// someone else. For the org's owners, admins and project managers; bell only.
	EventIssueResolved EventType = "issue_resolved"

	// A vendor org made one of its people an admin. For the client's owners
	// and admins, who see the vendor's admins in their Vendors list; bell only.
	EventVendorAdminAdded EventType = "vendor_admin_added"

	// An AI key reached 80% of a monthly token limit, or reached the limit
	// and a call was refused. For the org's owners and admins; bell only.
	EventAIKeyLimit EventType = "ai_key_limit"

	// Someone whose email domain is the org's asked to join it. For the
	// org's owners and admins, who also get an email; bell only.
	EventJoinRequested EventType = "join_requested"

	// A client put tasks in a vendor org's queue (for the vendor's admins and
	// project managers, who assign them), or the vendor gave several tasks
	// to one member at once (for that member). The org rules do not apply (a
	// vendor org has none); the person may mute the email like an assignment.
	EventVendorTaskReceived EventType = "vendor_task_received"
	// A vendor's linguist completed a task: it waits for the vendor's admins
	// and project managers to deliver it to the client. No org rule; the
	// person may mute the email like a completion.
	EventVendorTaskReady EventType = "vendor_task_ready"
	// A vendor declined tasks with a reason; they are back with the client.
	// For whoever sent them, or the project's creator when a step's default
	// did. No org rule; the person may mute the email like a rejection.
	EventVendorTaskDeclined EventType = "vendor_task_declined"
	// A vendor proposed another deadline for tasks; the client approves or
	// rejects it. For the same person as a decline. No org rule; the person
	// may mute the email like a deadline.
	EventVendorDeadlineProposed EventType = "vendor_deadline_proposed"
	// The client approved or rejected the deadline the vendor proposed
	// (Approved). For the vendor's admins and project managers. No org rule;
	// the person may mute the email like a deadline.
	EventVendorDeadlineAnswered EventType = "vendor_deadline_answered"
	// The client set a deadline earlier than the vendor's own due date on
	// some of the vendor's tasks, so those dates moved back to it. For the
	// vendor's admins and project managers; the person may mute the email
	// like a deadline reminder.
	EventVendorDeadlineMoved EventType = "vendor_deadline_moved"
	// The client's deadline of some of the vendor's open tasks falls in the
	// next 24 hours. For the vendor's admins and project managers, once per
	// project; the person may mute the email like a deadline reminder.
	EventVendorDueSoon EventType = "vendor_due_soon"

	// Someone mentioned the recipient in a comment on a segment, or replied in
	// a comment thread the recipient wrote in. No org rule; the person may
	// mute the email (Comments).
	EventCommentMention EventType = "comment_mention"
	EventCommentReply   EventType = "comment_reply"
)

// bellOnly reports whether an event skips the org rules and email.
func (t EventType) bellOnly() bool {
	return t == EventJobFailed || t == EventMTFailed || t == EventIssueResolved || t == EventVendorAdminAdded || t == EventAIKeyLimit || t == EventJoinRequested
}

// skipsOrgRules reports whether the org's admin switches do not apply.
func (t EventType) skipsOrgRules() bool {
	switch t {
	case EventIssueUpdated, EventVendorTaskReceived, EventVendorTaskReady,
		EventVendorDeadlineMoved, EventVendorDueSoon,
		EventVendorTaskDeclined, EventVendorDeadlineProposed, EventVendorDeadlineAnswered,
		EventCommentMention, EventCommentReply:
		return true
	}
	return t.bellOnly()
}

// Event carries all context needed to render and deliver a notification.
type Event struct {
	Type        EventType
	TenantID    int64
	RecipientID int64  // user to notify
	ActorID     int64  // user who triggered (0 for system/deadline)
	ActorName   string // display name of the actor
	JobID       int64
	ProjectID   int64
	ProjectName string
	FileName    string
	TargetLang  string
	StepName    string
	Reason      string    // rejection reason, what a failure says, or an operator's comment
	Comment     string    // assignment: the hand-off note the previous step left
	DeadlineAt  time.Time // deadline events, and the task's due date on an assignment
	// PreviousStep is the step a task waits for (heads-up), or the step that
	// was just done and started it (assignment).
	PreviousStep string

	// Issue events.
	IssueID    int64
	IssueTitle string
	// IssueSubjectTitle is the issue's title at filing, which its email
	// subject keeps so a renamed issue stays one conversation; empty uses
	// IssueTitle.
	IssueSubjectTitle string
	IssueStatus       string // the new status's label, when the status changed
	Link              string // absolute URL the email links to

	// Vendor org events: the vendor org and the member it is about.
	VendorOrgID   int64
	VendorOrgName string
	MemberName    string
	// ClientOrgName names the client that sent a vendor org work; TaskCount
	// is how many tasks it sent.
	ClientOrgName string
	TaskCount     int
	// Approved is the client's verdict on a deadline its vendor proposed.
	Approved bool
	// ReadyCount is how many of TaskCount are in progress (tasks_assigned).
	ReadyCount int
	// AI key limit events: the key, the model whose limit it is (empty for
	// the key's one limit), the level reached (80 or 100) and the limit in
	// tokens, input and output together.
	KeyTokenID int64
	KeyName    string
	KeyVendor  string
	KeyModel   string
	LimitLevel int
	Limit      int64
	// FilteredView: the tasks of a tasks_assigned are tasks a filtered view
	// created; TaskCount counts them, not the files they span.
	FilteredView bool
	// FailedCount is how many of TaskCount failed (portal_request_ready,
	// where TaskCount counts every translation of the request).
	FailedCount int

	// JoinRequestID is the join request a join_requested event is about;
	// MemberName names who asked. JoinPortal: they ask for the translation
	// portal, not for the team.
	JoinRequestID int64
	JoinPortal    bool

	// Comment events: the comment's text with each mention as @Name, and
	// where in the app it opens (LinkPath, a path from the app's root).
	CommentExcerpt string
	LinkPath       string

	// Thread puts the email in a conversation with the other emails about
	// the same thing; the zero Thread is none.
	Thread emaillayout.Thread
}
