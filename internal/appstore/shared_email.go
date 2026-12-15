package appstore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"openloc/internal/emaillayout"
	"openloc/internal/logging"
)

// Mailer sends one email.
type Mailer interface {
	SendEmail(ctx context.Context, to, subject string, body emaillayout.Email) error
}

// SetMailer lets the daily pass email organization admins.
func (s *Service) SetMailer(m Mailer) { s.mail = m }

// sharedEmail is one email to an organization's admins.
type sharedEmail struct {
	subject string
	content emaillayout.Content
}

// errNoAdminMailed: none of the organization's owners and admins got the
// email. It carries no mail-server text, which may quote an address.
var errNoAdminMailed = errors.New("no admin got the email")

// mailAdmins sends e to every owner and admin of the organization; each
// failed send is logged. It fails when no one got it, so the pass tries
// again the next day.
func (s *Service) mailAdmins(ctx context.Context, tenantID int64, e sharedEmail) error {
	to, err := s.q.ListTenantAdminEmails(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("list admins: %w", err)
	}
	body, err := emaillayout.Render(s.cfg.BaseURL, e.content)
	if err != nil {
		return err
	}
	sent := 0
	for _, addr := range to {
		if err := s.mail.SendEmail(ctx, addr, e.subject, body); err != nil {
			logging.Warn(ctx, err, "shared-hosting email failed", "shared-org-email-failed", logging.TenantID(tenantID))
			continue
		}
		sent++
	}
	if sent == 0 {
		return errNoAdminMailed
	}
	return nil
}

// emailDay is a date as the emails write it, in UTC like the Store.
func emailDay(t time.Time) string { return t.UTC().Format("January 2, 2006") }

func trialEmail(baseURL, org, notice string, end time.Time) sharedEmail {
	usage := &emaillayout.Button{Label: "See your usage", URL: emaillayout.AppURL(baseURL, usagePath)}
	switch notice {
	case noticeEnded:
		return sharedEmail{
			subject: fmt.Sprintf("The trial of %q ended", org),
			content: emaillayout.Content{
				Heading: "Your trial ended",
				Body: emaillayout.Join(
					emaillayout.P("The OpenLoc trial of %s ended on %s. The organization is now read-only.", emaillayout.Strong(org), emailDay(end)),
					emaillayout.P("You can still export or delete your data. To keep working, write to support@openloc.com."),
				),
				Button: usage,
			},
		}
	default:
		return sharedEmail{
			subject: fmt.Sprintf("The trial of %q ends on %s", org, emailDay(end)),
			content: emaillayout.Content{
				Heading: "Your trial ends soon",
				Body: emaillayout.Join(
					emaillayout.P("The OpenLoc trial of %s ends on %s. After that, the organization is read-only.", emaillayout.Strong(org), emailDay(end)),
					emaillayout.P("To keep working, write to support@openloc.com. The Usage page shows which plan fits."),
				),
				Button: usage,
			},
		}
	}
}

func licenseEmail(baseURL, org, notice string, end time.Time) sharedEmail {
	usage := &emaillayout.Button{Label: "See your usage", URL: emaillayout.AppURL(baseURL, usagePath)}
	if notice == noticeEnded {
		return sharedEmail{
			subject: fmt.Sprintf("The license of %q ended", org),
			content: emaillayout.Content{
				Heading: "Your license ended",
				Body: emaillayout.Join(
					emaillayout.P("The OpenLoc license of %s ended on %s. The organization is now read-only.", emaillayout.Strong(org), emailDay(end)),
					emaillayout.P("You can still export or delete your data. To renew it, write to support@openloc.com."),
				),
				Button: usage,
			},
		}
	}
	return sharedEmail{
		subject: fmt.Sprintf("The license of %q ends on %s", org, emailDay(end)),
		content: emaillayout.Content{
			Heading: "Your license ends soon",
			Body: emaillayout.Join(
				emaillayout.P("The OpenLoc license of %s ends on %s. Without a renewal, the organization becomes read-only after that.", emaillayout.Strong(org), emailDay(end)),
				emaillayout.P("To renew it, write to support@openloc.com."),
			),
			Button: usage,
		},
	}
}

// paid: a paid plan ended, not a trial.
func deleteEmail(org string, at time.Time, paid bool) sharedEmail {
	ended := "The trial of %s ended with no purchase."
	if paid {
		ended = "The license of %s ended and was not renewed."
	}
	return sharedEmail{
		subject: fmt.Sprintf("The data of %q will be deleted on %s", org, emailDay(at)),
		content: emaillayout.Content{
			Heading: "Your data will be deleted",
			Body: emaillayout.Join(
				emaillayout.P(ended+" On %s we delete the organization and all its data.", emaillayout.Strong(org), emailDay(at)),
				emaillayout.P("Export what you want to keep before then. To keep the organization, write to support@openloc.com."),
			),
		},
	}
}

// approvedEmail tells the owners and admins that the trial of an
// organization that waited for its Store answer started.
func approvedEmail(baseURL, org string) sharedEmail {
	return sharedEmail{
		subject: fmt.Sprintf("Your organization %q is approved", org),
		content: emaillayout.Content{
			Heading: "Your organization is approved",
			Body: emaillayout.Join(
				emaillayout.P("The OpenLoc trial of %s started. You can now sign in, invite your team, and set up your organization.", emaillayout.Strong(org)),
			),
			Button: &emaillayout.Button{Label: "Sign in", URL: emaillayout.AppURL(baseURL, "/")},
		},
	}
}
