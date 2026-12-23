package invite

import (
	"context"
	"errors"
	"fmt"
	"html/template"
	"net/http"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/errtrack"
	"openloc/internal/httputil"
	"openloc/internal/logging"
)

// Invitation emails one person may trigger: inviteEmailBurst at once, then one
// every inviteEmailRefill. Create and Resend share the budget, over REST and
// MCP alike, so a loop can't flood a mailbox or use up the shared sender's
// quota.
const (
	inviteEmailBurst  = 20
	inviteEmailRefill = time.Minute
)

// EmailLimiter is the per-user invitation email budget, keyed by user id.
type EmailLimiter = httputil.KeyedLimiter[int64]

// NewEmailLimiter builds an empty budget. User ids come from our own
// database, so the key space is bounded.
func NewEmailLimiter() *EmailLimiter {
	return httputil.NewKeyedLimiter[int64](1/inviteEmailRefill.Seconds(), inviteEmailBurst, 0, "invite")
}

// EmailSender delivers the invite email. Satisfied by notification.Sender
// (SMTPSender or GmailSender, ConsoleSender in dev) — declared locally so the
// invite package doesn't depend on the notification package.
type EmailSender interface {
	SendEmail(ctx context.Context, to, subject string, body emaillayout.Email) error
}

// inviteEmail builds the email for inv carrying token: the vendor-org email
// for a vendor-org invite, the owner email for an owner invite, the member
// email otherwise.
func (s *Service) inviteEmail(ctx context.Context, inv db.Invite, token string) (string, emaillayout.Content, error) {
	link := emaillayout.AppURL(s.origin(inv), "/invite/"+token)
	tenant, err := s.q.GetTenant(ctx, inv.TenantID)
	if err != nil {
		return "", emaillayout.Content{}, fmt.Errorf("load organization: %w", err)
	}
	if inv.Kind == auth.InviteKindVendorOrg {
		subject, content := vendorOrgInviteEmail(tenant.Name, *inv.VendorOrgName, link)
		return subject, content, nil
	}
	if inv.Role == auth.RoleOwner {
		subject, content := auth.OwnerInviteEmail(tenant.Name, link)
		return subject, content, nil
	}
	inviter, err := s.inviterName(ctx, inv.InvitedBy)
	if err != nil {
		return "", emaillayout.Content{}, err
	}
	subject, content := memberInviteEmail(tenant.Name, inviter, auth.RoleInSentence(inv.Role), link)
	return subject, content, nil
}

// inviterName is how a member invite names who sent it: name and email, or
// the email alone; "" when the user is gone.
func (s *Service) inviterName(ctx context.Context, userID int64) (string, error) {
	u, err := s.q.GetUser(ctx, userID)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("load inviter: %w", err)
	case u.Name == "":
		return u.Email, nil
	}
	return fmt.Sprintf("%s (%s)", u.Name, u.Email), nil
}

// memberInviteEmail asks the invitee to join orgName as role ("an admin"),
// saying who invites them when inviter is known, so the invitee knows it is
// real.
func memberInviteEmail(orgName, inviter, role, link string) (string, emaillayout.Content) {
	subject := fmt.Sprintf("Invite to %s on OpenLoc", orgName)
	body := emaillayout.P("You've been invited to join the %s team on OpenLoc as %s.", emaillayout.Strong(orgName), role)
	if inviter != "" {
		body = emaillayout.P("%s invited you to join the %s team on OpenLoc as %s.", inviter, emaillayout.Strong(orgName), role)
	}
	return subject, emaillayout.Content{
		Heading: "Join your team",
		Body:    body,
		Button:  &emaillayout.Button{Label: "Accept invitation", URL: link},
		Notes:   inviteNotes(link),
	}
}

// vendorOrgInviteEmail asks the invitee to set up vendorName as a vendor of
// clientName, with themselves as its admin.
func vendorOrgInviteEmail(clientName, vendorName, link string) (string, emaillayout.Content) {
	return fmt.Sprintf("Set up %s as a vendor for %s on OpenLoc", vendorName, clientName), emaillayout.Content{
		Heading: fmt.Sprintf("Set up %s on OpenLoc", vendorName),
		Body: emaillayout.P("%s invites you to set up %s as a vendor on OpenLoc. You'll be its admin.",
			emaillayout.Strong(clientName), emaillayout.Strong(vendorName)),
		Button: &emaillayout.Button{Label: "Accept invitation", URL: link},
		Notes:  inviteNotes(link),
	}
}

// inviteNotes is the small print under an invite email.
func inviteNotes(link string) template.HTML {
	return emaillayout.Join(
		emaillayout.Note("This invitation expires in 7 days."),
		emaillayout.LinkFallback(link),
	)
}

// origin is the address inv's email links to: the Portal's own host for a
// customer.
func (s *Service) origin(inv db.Invite) string {
	return s.hosts.ForCustomer(auth.NormalizeRole(inv.Role) == auth.RoleCustomer)
}

// send renders content in the shared email layout, on origin, and sends it.
func (s *Service) send(ctx context.Context, origin, to, subject string, content emaillayout.Content) error {
	body, err := emaillayout.Render(origin, content)
	if err != nil {
		return fmt.Errorf("render invite email: %w", err)
	}
	return s.sender.SendEmail(ctx, to, subject, body)
}

func emailFailed(msg string) RuleError {
	return RuleError{Status: http.StatusBadGateway, Code: "invite_email_failed", Msg: msg}
}

// emailNewInvite sends the email for a new invite. A failure is logged,
// reported and returned as a RuleError that says the invite is saved, so the
// inviter knows to fix the email settings and resend.
func (s *Service) emailNewInvite(ctx context.Context, inv db.Invite) error {
	subject, content, err := s.inviteEmail(ctx, inv, inv.Token)
	if err == nil {
		err = s.send(ctx, s.origin(inv), inv.Email, subject, content)
	}
	if err != nil {
		// The address goes in the log only: logs stay in-cluster, notices
		// leave our infrastructure, and a provider's error can quote it.
		logging.Error(ctx, err, "sending the invite email failed", "invite.email_failed",
			logging.Label("invite_email", inv.Email))
		errtrack.Capture(ctx, errtrack.SendFailure(err, inv.Email), errtrack.CaptureOptions{
			Class:     errtrack.ClassEmailSendFailed,
			Message:   "failed to send invite email",
			Subsystem: "email",
			Event:     "tenant-invite",
		})
		return emailFailed("Invite saved, but the email to " + inv.Email + " was not sent. Check the server's email settings, then resend.")
	}
	return nil
}
