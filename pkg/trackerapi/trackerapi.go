// Package trackerapi is the contract between an OpenLoc server and the issue
// tracker: the instance API an OpenLoc server calls with its Store
// instance key, and the messages the tracker's embedded pages send to the
// OpenLoc page that frames them. Only the OpenLoc server calls the API;
// browsers only load the embedded pages.
package trackerapi

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"time"
)

// Prefix is where the instance API lives on the tracker.
const Prefix = "/instance/v1"

// Paths under Prefix.
const (
	PathStatus      = "/status"
	PathIssues      = "/issues"
	PathIssuesCheck = "/issues/check"
	PathIssuesCount = "/issues/count"
	PathEmbedPasses = "/embed-passes"
	PathEvents      = "/events"
)

// IssuePath is one issue: GET, PATCH, DELETE.
func IssuePath(id int64) string { return fmt.Sprintf("/issues/%d", id) }

// CommentsPath takes a multipart reply (BodyField, FilesField).
func CommentsPath(id int64) string { return fmt.Sprintf("/issues/%d/comments", id) }

// ConfirmPath confirms the fix of a resolved issue, or of one in QA, which
// it moves to resolved.
func ConfirmPath(id int64) string { return fmt.Sprintf("/issues/%d/confirm", id) }

// ReopenPath reopens an issue in QA whose fix does not work: it goes back to
// open, to the team member who sent it to QA. A reply alone leaves it in QA.
func ReopenPath(id int64) string { return fmt.Sprintf("/issues/%d/reopen", id) }

// AnswersPath takes the answers (Answers) to the questions one entry of the
// conversation asks.
func AnswersPath(issueID, entryID int64) string {
	return fmt.Sprintf("/issues/%d/questions/%d/answers", issueID, entryID)
}

// OrgPath is DELETE: the org was closed; its issues, files and users go.
func OrgPath(orgID int64) string { return fmt.Sprintf("/orgs/%d", orgID) }

// UserPath is DELETE: the user's account was deleted; their reports go.
func UserPath(userID int64) string { return fmt.Sprintf("/users/%d", userID) }

// MemberPath is PUT (MemberRole: the role changed) or DELETE (the user left
// the org).
func MemberPath(orgID, userID int64) string { return fmt.Sprintf("/orgs/%d/members/%d", orgID, userID) }

// ActorHeader names the acting user on the issue routes and the pass route:
// base64url JSON of Actor.
const ActorHeader = "X-OpenLoc-Actor"

// Roles the actor and MemberRole carry: OpenLoc's own. Owners, admins and
// project managers see the org's issues; others their own.
var Roles = []string{"owner", "admin", "project_manager", "linguist", "requester"}

// ActorOrg is the org the user acts in, with the instance's own id.
type ActorOrg struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
}

// ActorUser is the acting user, with the instance's own id.
type ActorUser struct {
	ID    int64  `json:"id"`
	Name  string `json:"name"`
	Email string `json:"email"`
	Role  string `json:"role"`
}

// Actor is who an issue call acts for. The tracker stores the org and user as
// sent, on every call.
type Actor struct {
	Org  ActorOrg  `json:"org"`
	User ActorUser `json:"user"`
}

// Encode is the header's value: unpadded base64url of the JSON.
func (a Actor) Encode() (string, error) {
	b, err := json.Marshal(a)
	if err != nil {
		return "", err
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

// Error codes the tracker answers with, besides the HTTP status text it uses
// for plain validation errors.
const (
	// The instance key is refused: no store access for this server.
	ErrKeyMissing    = "key_missing"
	ErrKeyInvalid    = "key_invalid"
	ErrKeyExpired    = "key_expired"
	ErrRevoked       = "revoked"
	ErrNotConfigured = "not_configured"
	// ErrActorInvalid: the actor header is wrong.
	ErrActorInvalid = "actor_invalid"
	// ErrInstanceRefused and ErrSessionExpired come only to embedded pages.
	ErrInstanceRefused = "instance_refused"
	ErrSessionExpired  = "session_expired"
	// ErrTeamRefused: a pass for the team's view (EmbedPassRequest.Team) is
	// not given to this server or this user.
	ErrTeamRefused = "team_refused"
)

// ErrorBody is every error answer; Message is safe to show.
type ErrorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// Status is GET /status: the key works.
type Status struct {
	InstanceID string `json:"instance_id"`
	Plan       string `json:"plan"`
}

// Form fields of POST /issues (multipart) and of POST /issues/{id}/comments.
const (
	FieldKind     = "kind"
	FieldSeverity = "severity"
	// FieldReportedPriority is the reporter's priority: low, medium or high.
	// A tracker before it ignores the field and takes a report without one.
	FieldReportedPriority = "reported_priority"
	// FieldAreas is one part per area; none is other.
	FieldAreas = "areas"
	// FieldArea is the one area a tracker before several areas reads; a
	// newer tracker takes FieldAreas when both come.
	FieldArea        = "area"
	FieldTitle       = "title"
	FieldDescription = "description"
	FieldContext     = "context"
	FieldTrail       = "trail"
	FieldRecording   = "recording"
	FieldFiles       = "files"
	// FieldVerification and FieldVerificationNote are the assistant's check
	// of a report it wrote; FieldVerificationTokenID is the id of the token
	// the instance checked. Each id counts once per instance.
	FieldVerification        = "verification"
	FieldVerificationNote    = "verification_note"
	FieldVerificationTokenID = "verification_token_id"
	// FieldBody is a reply's text; FieldReplyTo the id of a message of the
	// same issue it quotes.
	FieldBody    = "body"
	FieldReplyTo = "reply_to"
)

// Limits of one report or reply.
const (
	MaxFiles    = 10
	MaxFileSize = 25 << 20
)

// ViaAssistant, as the context's "via", marks a report the AI assistant wrote.
const ViaAssistant = "AI assistant"

// Check is POST /issues/check: 204, or the error Create would give. Area is
// for a tracker before several areas.
type Check struct {
	Kind             string   `json:"kind"`
	Severity         string   `json:"severity"`
	ReportedPriority string   `json:"reported_priority"`
	Areas            []string `json:"areas"`
	Area             string   `json:"area,omitempty"`
	Title            string   `json:"title"`
	Description      string   `json:"description"`
	Verification     string   `json:"verification"`
	VerificationNote string   `json:"verification_note"`
}

// Update is PATCH /issues/{id}; a field left out stays as it is. Kind,
// severity, reported priority and area: the reporter or a manager who sees
// the issue; title and description: the reporter only.
// Areas replaces the list ([] is other); Area is for a tracker before
// several areas.
type Update struct {
	Kind             *string   `json:"kind,omitempty"`
	Severity         *string   `json:"severity,omitempty"`
	ReportedPriority *string   `json:"reported_priority,omitempty"`
	Areas            *[]string `json:"areas,omitempty"`
	Area             *string   `json:"area,omitempty"`
	Title            *string   `json:"title,omitempty"`
	Description      *string   `json:"description,omitempty"`
}

// List filters of GET /issues and GET /issues/count: comma lists, the text,
// the order, the page.
const (
	QueryStatus   = "status"
	QueryKind     = "kind"
	QueryArea     = "area"
	QuerySeverity = "severity"
	QueryText     = "q"
	QuerySort     = "sort"
	QueryCursor   = "cursor"
	QueryLimit    = "limit"
)

// Page is a list answer.
type Page[T any] struct {
	Data    []T    `json:"data"`
	Cursor  string `json:"cursor"`
	HasMore bool   `json:"has_more"`
}

// Count is GET /issues/count.
type Count struct {
	Count int64 `json:"count"`
}

// Data is every other answer with a body.
type Data[T any] struct {
	Data T `json:"data"`
}

// IssueView is an issue as the reporter's org sees it. Areas is never empty,
// sorted by label; a tracker before several areas sends Area instead.
type IssueView struct {
	ID       int64   `json:"id"`
	Kind     string  `json:"kind"`
	Severity *string `json:"severity"`
	// ReportedPriority is the reporter's priority; nil on a report from a
	// server before it.
	ReportedPriority *string          `json:"reported_priority"`
	Areas            []string         `json:"areas"`
	Area             string           `json:"area,omitempty"`
	Title            string           `json:"title"`
	Description      string           `json:"description"`
	Status           string           `json:"status"`
	Context          json.RawMessage  `json:"context"`
	Attachments      []AttachmentView `json:"attachments"`
	LastActivityBy   string           `json:"last_activity_by"`
	CreatedAt        time.Time        `json:"created_at"`
	UpdatedAt        time.Time        `json:"updated_at"`
	ResolvedAt       *time.Time       `json:"resolved_at"`
	ConfirmedAt      *time.Time       `json:"confirmed_at"`
	Assignee         *AssigneeView    `json:"assignee,omitempty"`
	DuplicateOf      *IssueRef        `json:"duplicate_of,omitempty"`
	ReporterName     string           `json:"reporter_name,omitempty"`
	ReporterEmail    string           `json:"reporter_email,omitempty"`
	CanDelete        bool             `json:"can_delete"`
	CanEdit          bool             `json:"can_edit"`
}

// AssigneeView is the team member working on an issue; Name may be empty.
type AssigneeView struct {
	Name string `json:"name"`
}

// IssueRef points at another issue; Title is empty when the viewer may not
// open it.
type IssueRef struct {
	ID      int64  `json:"id"`
	Title   string `json:"title,omitempty"`
	Status  string `json:"status"`
	CanOpen bool   `json:"can_open"`
}

// AttachmentView is a file on an issue or a reply.
type AttachmentView struct {
	ID        int64  `json:"id"`
	Filename  string `json:"filename"`
	SizeBytes int64  `json:"size_bytes"`
	IsImage   bool   `json:"is_image"`
}

// CommentView is one entry of the conversation.
type CommentView struct {
	ID          int64            `json:"id"`
	AuthorID    *int64           `json:"author_id"`
	AuthorSide  string           `json:"author_side"`
	AuthorName  string           `json:"author_name"`
	Body        *string          `json:"body"`
	Status      *string          `json:"status"`
	Internal    bool             `json:"internal,omitempty"`
	Change      *ChangeView      `json:"change,omitempty"`
	Edit        *EditView        `json:"edit,omitempty"`
	Attachments []AttachmentView `json:"attachments"`
	CreatedAt   time.Time        `json:"created_at"`
	// ReplyToID is the message of the same issue this one quotes.
	ReplyToID *int64 `json:"reply_to_id"`
	// Questions is what the entry asks the reporter, with the answers once
	// sent. AnswersTo, on the entry the answers were sent with, is the id of
	// the entry that asked.
	Questions *QuestionsView `json:"questions,omitempty"`
	AnswersTo *int64         `json:"answers_to,omitempty"`
}

// QuestionsView is the questions an entry asks and, once sent, the answers.
// Open is true until someone answers; a set is answered once.
type QuestionsView struct {
	Intro        string         `json:"intro,omitempty"`
	Items        []QuestionView `json:"items"`
	Open         bool           `json:"open"`
	AnsweredBy   string         `json:"answered_by,omitempty"`
	AnsweredSide string         `json:"answered_side,omitempty"`
	AnsweredAt   *time.Time     `json:"answered_at,omitempty"`
	// Extra is the free text the answerer added to the answers, if any.
	Extra string `json:"extra,omitempty"`
}

// QuestionView is one question with its options and, once sent, its answer.
type QuestionView struct {
	Text    string      `json:"text"`
	Options []string    `json:"options"`
	Answer  *AnswerView `json:"answer,omitempty"`
}

// AnswerView is the answer to one question: the option's text, or the
// answerer's own text (Other).
type AnswerView struct {
	Text  string `json:"text"`
	Other bool   `json:"other"`
}

// Answers is POST AnswersPath: one answer per question, in the questions'
// order, and Extra, an optional free text that goes with them.
type Answers struct {
	Answers []Answer `json:"answers"`
	Extra   string   `json:"extra"`
}

// Answer answers one question: Option is the index of the option picked, or
// Other is the answerer's own text. Exactly one is set.
type Answer struct {
	Option *int   `json:"option"`
	Other  string `json:"other"`
}

// ChangeView is a field an entry changed, besides the status.
type ChangeView struct {
	Field string  `json:"field"`
	From  *string `json:"from,omitempty"`
	To    *string `json:"to,omitempty"`
}

// EditView is what an edit of the title and description changed.
type EditView struct {
	TitleEdited       bool    `json:"title_edited"`
	DescriptionEdited bool    `json:"description_edited"`
	TitleFrom         *string `json:"title_from,omitempty"`
	TitleTo           *string `json:"title_to,omitempty"`
	DescriptionFrom   *string `json:"description_from,omitempty"`
	DescriptionTo     *string `json:"description_to,omitempty"`
	TextsRemoved      bool    `json:"texts_removed,omitempty"`
}

// IssueDetail is an issue with its conversation, oldest entry first, without
// the team's internal entries.
type IssueDetail struct {
	Issue    IssueView     `json:"issue"`
	Comments []CommentView `json:"comments"`
}

// Themes an embed pass takes.
const (
	ThemeLight = "light"
	ThemeDark  = "dark"
)

// EmbedPassRequest is POST /embed-passes. Origin is the OpenLoc page's origin
// (https, or http on localhost); only it may frame the pages. IssueID, when
// set, opens that issue instead of the list. Palette is a built-in palette id.
// Team asks for the support team's view, every org's issues, in place of the
// member's: the tracker gives it only to the servers it names, for a user
// whose email is a team account's, and answers ErrTeamRefused otherwise.
type EmbedPassRequest struct {
	Origin  string `json:"origin"`
	IssueID int64  `json:"issue_id,omitempty"`
	Theme   string `json:"theme,omitempty"`
	Palette string `json:"palette,omitempty"`
	Team    bool   `json:"team,omitempty"`
}

// EmbedPass opens the embedded pages once, within ExpiresAt. URL carries the
// pass in its fragment.
type EmbedPass struct {
	Pass      string    `json:"pass"`
	ExpiresAt time.Time `json:"expires_at"`
	URL       string    `json:"url"`
}

// QueryView, on the embed URL's query, names the view a pass opens when it
// is not the member's: ViewTeam on a pass given for EmbedPassRequest.Team.
const (
	QueryView = "view"
	ViewTeam  = "team"
)

// QueryPaletteAnchors, on the embed URL's query, carries a custom palette:
// base64url JSON of the seven #rrggbb anchors.
const QueryPaletteAnchors = "palette_anchors"

// Messages an embedded page posts to the framing page, to its origin only.
const (
	MessageReady   = "tracker:ready"
	MessageReport  = "tracker:report"
	MessageRoute   = "tracker:route"
	MessageResize  = "tracker:resize"
	MessageExpired = "tracker:expired"
)

// Event kinds of GET /events.
const (
	// EventIssueUpdated tells the reporter: the bell, and an email unless they
	// muted issue emails. A move to QA sends none: the reporter hears of the
	// fix when it is resolved.
	EventIssueUpdated = "issue_updated"
	// EventIssueResolved rings the bell of the org's owners, admins and
	// project managers, except the reporter.
	EventIssueResolved = "issue_resolved"
)

// Event is one thing to tell the instance's users. OrgID is the org's id on
// the instance.
type Event struct {
	ID        int64           `json:"id"`
	Kind      string          `json:"kind"`
	OrgID     int64           `json:"org_id"`
	IssueID   int64           `json:"issue_id"`
	Payload   json.RawMessage `json:"payload"`
	CreatedAt time.Time       `json:"created_at"`
}

// Events is GET /events?after=<id>&limit=<n>, oldest first. Next is the id to
// pass as after; asking with it marks every event up to it read.
type Events struct {
	Data    []Event `json:"data"`
	Next    int64   `json:"next"`
	HasMore bool    `json:"has_more"`
}

// Query parameters of GET /events.
const (
	QueryAfter      = "after"
	MaxEventsPage   = 500
	EventsPollEvery = time.Minute
)

// EventPayload is what both kinds carry. ReporterID is the instance's user
// id. Status is the new status's label when the status changed, Reason a
// reply's first 300 characters. SubjectTitle is the title at filing: every
// email about the issue uses "Issue #<id>: <subject_title>"; with CreatedAt
// and the id it names the email thread. ActorName is a team member's name or
// "The support team", never an email address.
type EventPayload struct {
	IssueID      int64     `json:"issue_id"`
	ReporterID   int64     `json:"reporter_id"`
	Title        string    `json:"title"`
	SubjectTitle string    `json:"subject_title"`
	CreatedAt    time.Time `json:"created_at"`
	ActorName    string    `json:"actor_name"`
	Status       string    `json:"status,omitempty"`
	StatusValue  string    `json:"status_value,omitempty"`
	Reason       string    `json:"reason,omitempty"`
}

// MemberRole is PUT /orgs/{id}/members/{user}.
type MemberRole struct {
	Role string `json:"role"`
}
