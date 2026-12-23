// Package joinrequest lets a person whose email domain already has an
// organization ask its owners and admins to invite them. The person signs in
// with no organization and clicks Request to join; the org's owners and admins
// get a bell notice and an email, the platform admins an email, and the Team
// list shows the request until someone invites the person or dismisses it.
// On the portal's sign-in page the same person asks for the translation portal
// instead: the platform admins are not told of those.
// The person never learns who the admins are; the admins learn the person's
// address.
package joinrequest

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	notif "openloc/internal/notification"
	"openloc/internal/projectevents"
)

// TeamRequestsPath is where an admin finds the open requests: the Team list
// of the People page, showing its join requests.
const TeamRequestsPath = "/org/people?status=requests"

// OrgParam names, in a link from outside the app, the org it is about; the
// app enters that org first when the person is in another one.
const OrgParam = "org"

// teamRequestsLink is TeamRequestsPath in a given org, for an email.
func teamRequestsLink(tenantID int64) string {
	return fmt.Sprintf("%s&%s=%d", TeamRequestsPath, OrgParam, tenantID)
}

// Refusals of a request; each is a coded error the person's page shows.
var (
	// ErrNoOrg: no organization owns the person's email domain.
	ErrNoOrg = errors.New("no organization for this domain")
	// ErrOrgInactive: the organization is rejected, disabled or being
	// deleted, so nobody in it can invite.
	ErrOrgInactive = errors.New("organization not active")
	// ErrAlreadyMember: the person already belongs to the organization.
	ErrAlreadyMember = errors.New("already a member")
)

// Service files join requests and tells who must hear of them.
type Service struct {
	q              db.Querier
	sender         notif.Sender
	bells          *notif.Service
	baseURL        string
	platformAdmins []string
}

// NewService builds the service. A nil sender sends no email and nil bells
// ring no bell; the request is filed either way.
func NewService(q db.Querier, sender notif.Sender, bells *notif.Service, baseURL string, platformAdmins []string) *Service {
	return &Service{q: q, sender: sender, bells: bells, baseURL: baseURL, platformAdmins: platformAdmins}
}

// Request files the person's request to join the team or the portal (kind) of
// the organization of their email domain. A request of the same kind asked in
// the last 24 hours is kept as it is and nobody hears of it again. The notices
// go out after the answer: a slow mail server must not hold the person's
// click, and each send has the sender's own timeout.
func (s *Service) Request(ctx context.Context, userID int64, kind string) error {
	user, err := s.q.GetUser(ctx, userID)
	if err != nil {
		return fmt.Errorf("load user: %w", err)
	}
	domain := auth.EmailDomain(user.Email)
	if domain == "" || auth.IsFreeEmailDomain(domain) {
		return ErrNoOrg
	}
	tenant, err := s.q.GetTenantByDomain(ctx, &domain)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNoOrg
	}
	if err != nil {
		return fmt.Errorf("load org: %w", err)
	}
	if tenant.Status != "pending" && tenant.Status != "approved" {
		return ErrOrgInactive
	}
	// On the app's own host a customer may ask for the team.
	if _, err := auth.MembershipHere(ctx, s.q, userID, tenant.ID); err == nil {
		return ErrAlreadyMember
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("load membership: %w", err)
	}

	req, err := s.q.UpsertJoinRequest(ctx, db.UpsertJoinRequestParams{TenantID: tenant.ID, UserID: userID, Kind: kind})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil // asked in the last 24 hours: the admins heard of it then
	}
	if err != nil {
		return fmt.Errorf("save request: %w", err)
	}
	logging.Info(ctx, "join request filed", "join-request-filed", logging.TenantID(tenant.ID), logging.UserID(userID), logging.Label("kind", kind))
	notices := context.WithoutCancel(ctx)
	go func() {
		defer errtrack.Monitor(notices, "join-request", "join-request-notices")
		s.notify(notices, req, tenant, user)
	}()
	return nil
}

// notify rings the bell of the organization's owners and admins and emails
// them and, for a team request, the platform admins. A failure never undoes
// the request (the Team list shows it anyway) and is reported, as nobody hears
// of the request again for 24 hours.
func (s *Service) notify(ctx context.Context, req db.OrgJoinRequest, tenant db.Tenant, user db.User) {
	who := projectevents.PersonWithEmail(user)
	portal := req.Kind == auth.JoinKindPortal
	admins, err := s.q.ListTenantAdminContacts(ctx, req.TenantID)
	if err != nil {
		// The platform admins still hear of it below.
		reportNoticeFailure(ctx, err, "loading the org's admins for a join request failed")
	}
	if s.bells != nil && len(admins) > 0 {
		ids := make([]int64, len(admins))
		for i, a := range admins {
			ids[i] = a.ID
		}
		e := notif.Event{
			Type: notif.EventJoinRequested, TenantID: req.TenantID,
			ActorID: user.ID, ActorName: projectevents.PersonName(user),
			JoinRequestID: req.ID, JoinPortal: portal, MemberName: who, LinkPath: TeamRequestsPath,
		}
		if err := s.bells.SendBells(ctx, e, ids); err != nil {
			reportNoticeFailure(ctx, err, "ringing the bells of a join request failed")
		}
	}
	if s.sender == nil {
		return
	}
	// An organization still waiting for approval or for its trial opens no
	// Team list yet: its email says so and links to the app's start instead.
	active := tenant.Status == "approved"
	link := teamRequestsLink(tenant.ID)
	if !active {
		link = "/"
	}
	subject, content := AdminEmail(who, tenant.Name, emaillayout.AppURL(s.baseURL, link), active, portal)
	emailed := make(map[string]bool, len(admins))
	for _, a := range admins {
		s.send(ctx, a.Email, subject, content)
		emailed[strings.ToLower(a.Email)] = true
	}
	if portal {
		return
	}
	// A platform admin who is also an admin of the org has the admins' email,
	// with the invite link: one email each.
	subject, content = OperatorEmail(who, tenant.Name, emaillayout.AppURL(s.baseURL, "/platform/orgs"))
	for _, to := range s.platformAdmins {
		if !emailed[strings.ToLower(to)] {
			s.send(ctx, to, subject, content)
		}
	}
}

// reportNoticeFailure logs a notice that did not go out and reports it to
// error tracking, with no name or address.
func reportNoticeFailure(ctx context.Context, err error, msg string) {
	logging.Error(ctx, err, msg, "join-request-notice-failed")
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class:     errtrack.ClassStateWriteFailed,
		Message:   msg,
		Subsystem: "join-request",
		Event:     "join-request-notice-failed",
	})
}

func (s *Service) send(ctx context.Context, to, subject string, content emaillayout.Content) {
	body, err := emaillayout.Render(s.baseURL, content)
	if err == nil {
		err = s.sender.SendEmail(ctx, to, subject, body)
	}
	if err == nil {
		return
	}
	// The address goes in the log only, never in the notice.
	logging.Error(ctx, err, "join request email failed", "join-request-email-failed")
	errtrack.Capture(ctx, errtrack.SendFailure(err, to), errtrack.CaptureOptions{
		Class:     errtrack.ClassEmailSendFailed,
		Message:   "failed to send join request email",
		Subsystem: "email",
		Event:     "join-request",
	})
}

// AdminEmail is the email an owner or admin gets when someone asks to join,
// or, with portal, to use the organization's translation portal.
// While the organization is not active yet (waiting for approval or for its
// trial), it says to invite them once it is.
func AdminEmail(who, orgName, link string, active, portal bool) (string, emaillayout.Content) {
	next := emaillayout.P("Invite them from the Team list, or dismiss the request.")
	button := &emaillayout.Button{Label: "Open join requests", URL: link}
	if !active {
		next = emaillayout.P("%s is not active yet. Once it is, invite them from the Team list.", orgName)
		button = &emaillayout.Button{Label: "Open OpenLoc", URL: link}
	}
	heading, asks := "Request to join", "asks to join %s"
	if portal {
		heading, asks = "Request for Portal access", "asks to use the translation portal of %s"
	}
	return fmt.Sprintf("%s "+asks+" on OpenLoc", who, orgName), emaillayout.Content{
		Heading: heading,
		Body: emaillayout.Join(
			emaillayout.P("%s "+asks+".", emaillayout.Strong(who), emaillayout.Strong(orgName)),
			next,
		),
		Button: button,
		Notes:  emaillayout.LinkFallback(link),
	}
}

// OperatorEmail tells the platform admins of a request, so they can help
// when the organization's admins do not answer.
func OperatorEmail(who, orgName, link string) (string, emaillayout.Content) {
	return fmt.Sprintf("Join request for %s: %s", orgName, who), emaillayout.Content{
		Heading: "Request to join an organization",
		Body:    emaillayout.P("%s asks to join %s. Its owners and admins got the request too.", emaillayout.Strong(who), emaillayout.Strong(orgName)),
		Button:  &emaillayout.Button{Label: "Open organizations", URL: link},
	}
}
