package appstore

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/storeterms"
	"openloc/pkg/storeapi"
)

// A server we host and share: the Store keeps a trial and a plan per
// organization. A new organization's owner or admin asks for its trial
// (StartSignupTrial); each report's answer brings every organization's state (saveOrganizations)
// and the trials staff gave that wait for an owner or admin to start them
// (StartWaitingTrial).
// An expired, revoked or refused one is read-only (the tenant gate), its admins hear
// of the trial's end and of the delete, and its data goes on its delete date
// (SharedPass).

// HostedPapers is the list of papers the Store gives a server it shares
// (storeterms.PaperSource); shared is false on any other server. It reads
// the state StoreGate keeps, so the sign-in gate costs no read of it per
// request.
func (s *Service) HostedPapers(ctx context.Context) (papers []storeapi.Paper, shared bool, err error) {
	a, err := s.gateAccess(ctx, time.Now())
	if err != nil {
		return nil, false, err
	}
	if !s.isShared(a) {
		return nil, false, nil
	}
	if a.conn == nil || a.conn.Papers == nil {
		return nil, true, nil
	}
	if err := json.Unmarshal(a.conn.Papers, &papers); err != nil {
		return nil, true, fmt.Errorf("read the Store's papers: %w", err)
	}
	return papers, true, nil
}

// Shared reports whether the Store shares this server (HostedPapers).
func (s *Service) Shared(ctx context.Context) (bool, error) {
	_, shared, err := s.HostedPapers(ctx)
	return shared, err
}

// SharedNow is Shared from the state StoreGate keeps, without reading the
// papers: cheap enough for every request. A server that can never be shared
// reads nothing.
func (s *Service) SharedNow(ctx context.Context) (bool, error) {
	if !s.MayShare() {
		return false, nil
	}
	a, err := s.gateAccess(ctx, time.Now())
	if err != nil {
		return false, err
	}
	return s.isShared(a), nil
}

// MayShare reports whether the Store can ever share this server: one we
// host, by deployment or by the Store's hosted plan.
func (s *Service) MayShare() bool { return s.cfg.Hosted != nil || s.cfg.PlatformAdmins }

// SignupPapers is what the creator of a new organization ticks: the list on
// a server the Store shares, nil on any other server. A shared server with
// no list yet asks the Store for a sync and answers
// storeterms.ErrPapersNotLoaded.
func (s *Service) SignupPapers(ctx context.Context) ([]storeapi.Paper, error) {
	return s.signupPapers(ctx, time.Now())
}

func (s *Service) signupPapers(ctx context.Context, now time.Time) ([]storeapi.Paper, error) {
	papers, shared, err := s.HostedPapers(ctx)
	if err != nil || !shared || len(papers) > 0 {
		return papers, err
	}
	if err := s.requestPapersSync(ctx, now); err != nil {
		logging.Warn(ctx, err, "Store sync for the papers not queued", "app-store-papers-sync-failed")
	}
	return nil, storeterms.ErrPapersNotLoaded
}

// AcceptPapers records the creator's tick on q (storeterms.AcceptPapers) and
// that the trial waits for StartSignupTrial.
func (s *Service) AcceptPapers(ctx context.Context, q db.Querier, tenantID, userID int64, list []storeapi.Paper, shown []storeapi.AcceptedPaper) error {
	if _, err := storeterms.AcceptPapers(ctx, q, tenantID, userID, list, shown); err != nil {
		return err
	}
	if err := q.SetSignupTrialWaits(ctx, db.SetSignupTrialWaitsParams{TenantID: tenantID, Waits: true}); err != nil {
		return fmt.Errorf("record the waiting trial: %w", err)
	}
	return nil
}

// StartSignupTrial asks the Store for the trial of a new organization that
// waits for it, with the creator's tick, and approves the organization when
// the trial runs. Once the Store answered, the trial no longer waits: a
// refused organization waits for approval. On an error the trial still
// waits, and asking again is safe: the Store answers the same organization
// the same. It goes on when the person leaves the page: the trial may already
// run in the Store. When the Store's answer is saved but the approval fails,
// RetrySignups approves the organization.
func (s *Service) StartSignupTrial(ctx context.Context, tenantID int64) (auth.TrialOutcome, error) {
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), startSignupTrialTimeout)
	defer cancel()
	waits, err := s.q.SignupTrialWaits(ctx, tenantID)
	if err != nil {
		return auth.TrialOutcome{}, fmt.Errorf("read the waiting trial: %w", err)
	}
	if !waits {
		return auth.TrialOutcome{}, auth.ErrNoTrialWaits
	}
	tenant, err := s.q.GetTenant(ctx, tenantID)
	if err != nil {
		return auth.TrialOutcome{}, fmt.Errorf("read the organization: %w", err)
	}
	papers, err := s.tickOf(ctx, tenantID)
	if err != nil {
		return auth.TrialOutcome{}, err
	}
	call, cancelCall := context.WithTimeout(ctx, waitingTrialTimeout)
	defer cancelCall()
	out, err := s.SignUpOrganization(call, tenantID, ptr.Deref(tenant.Domain), tenant.Name, papers)
	if err != nil {
		return auth.TrialOutcome{}, err
	}
	if out.Started {
		if _, err := s.q.ApproveWaitingSharedTenant(ctx, tenantID); err != nil {
			return auth.TrialOutcome{}, fmt.Errorf("approve the organization: %w", err)
		}
	}
	if err := s.q.SetSignupTrialWaits(ctx, db.SetSignupTrialWaitsParams{TenantID: tenantID, Waits: false}); err != nil {
		return auth.TrialOutcome{}, fmt.Errorf("end the waiting trial: %w", err)
	}
	return out, nil
}

// SignUpOrganization asks the Store for the trial of a new organization
// whose creator ticked the papers (SignupPapers), which only a server the
// Store shares asks for. Without the tick, or on a server the Store does not
// share, it starts nothing and refuses nothing: the organization waits for
// approval as usual. A refusal (a used trial, a blocked company, a personal
// email domain) keeps it waiting with the Store's message. ctx bounds the
// Store call; the answer is saved also when ctx ends right after it.
func (s *Service) SignUpOrganization(ctx context.Context, tenantID int64, emailDomain, company string, papers []storeapi.AcceptedPaper) (auth.TrialOutcome, error) {
	if len(papers) == 0 {
		return auth.TrialOutcome{}, nil
	}
	c, err := s.credentials(ctx)
	if err != nil {
		return auth.TrialOutcome{}, err
	}
	org, err := s.client.Signup(ctx, storeapi.SignupRequest{InstanceID: c.id, Secret: c.secret,
		Organization: strconv.FormatInt(tenantID, 10), EmailDomain: cutText(emailDomain, storeapi.MaxReportText), Company: cutText(company, storeapi.MaxReportText),
		TermsAccepted: true, Papers: papers})
	save, cancel := context.WithTimeout(context.WithoutCancel(ctx), saveAnswerTimeout)
	defer cancel()
	var se *StoreError
	switch {
	case errors.As(err, &se) && se.Code == storeapi.ErrNotShared:
		return auth.TrialOutcome{}, nil
	case errors.As(err, &se) && (se.Code == storeapi.ErrTrialUsed || se.Code == storeapi.ErrBlocked || se.Code == storeapi.ErrInvalidReport):
		// Also a request this server built wrong: keep it visible.
		if se.Code == storeapi.ErrInvalidReport {
			logging.Warn(ctx, se, "Store refused a sign-up as invalid", "app-store-signup-invalid", logging.TenantID(tenantID))
		}
		refused := storeapi.OrganizationAccess{Access: storeapi.Access{State: auth.SharedStateTrialRefused, Reason: se.Message}}
		if err := s.saveOrganization(save, tenantID, refused); err != nil {
			return auth.TrialOutcome{}, err
		}
		return auth.TrialOutcome{Refusal: se.Message}, nil
	case err != nil:
		return auth.TrialOutcome{}, err
	}
	if err := s.saveOrganization(save, tenantID, org); err != nil {
		return auth.TrialOutcome{}, err
	}
	return auth.TrialOutcome{Started: usableState(org.Access.State)}, nil
}

// waitingTrialTimeout bounds the Store call that starts a trial: an owner or
// admin waits for it on a page.
const waitingTrialTimeout = 5 * time.Second

const saveAnswerTimeout = 5 * time.Second

const startSignupTrialTimeout = waitingTrialTimeout + 2*saveAnswerTimeout

// StartWaitingTrial starts the trial staff gave tenantID in the Store, once
// the organization accepted the Store Terms. It does nothing when no trial
// waits or the Terms are not accepted. A refusal from the Store drops the mark and sends a
// notice; when the Store cannot be reached, or asks to wait, the mark stays
// and it returns storeterms.ErrTrialNotStarted.
func (s *Service) StartWaitingTrial(ctx context.Context, tenantID int64) error {
	ready, err := s.q.SharedTrialReady(ctx, tenantID)
	if err != nil {
		return fmt.Errorf("read waiting trial: %w", err)
	}
	if !ready {
		return nil
	}
	// A server we do not host never takes an organization's state from the
	// Store.
	hosted, err := s.hosted(ctx)
	if err != nil {
		return err
	}
	if !hosted {
		return s.dropWaitingTrial(ctx, tenantID)
	}
	c, err := s.credentials(ctx)
	if err != nil {
		return err
	}
	call, cancel := context.WithTimeout(ctx, waitingTrialTimeout)
	defer cancel()
	papers, err := s.tickOf(ctx, tenantID)
	if err != nil {
		return err
	}
	org, err := s.client.Signup(call, storeapi.SignupRequest{InstanceID: c.id, Secret: c.secret,
		Organization: strconv.FormatInt(tenantID, 10), TermsAccepted: true, Waiting: true, Papers: papers})
	var se *StoreError
	switch {
	case errors.As(err, &se) && se.Status/100 == 4 && se.Status != http.StatusRequestTimeout && se.Status != http.StatusTooManyRequests:
		// The trial is gone or replaced in the Store: the page goes away.
		const message, event = "Store refused to start a waiting trial", "app-store-waiting-trial-refused"
		logging.Warn(ctx, se, message, event, logging.TenantID(tenantID))
		errtrack.Capture(ctx, se, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "appstore", Event: event,
			Extra: map[string]any{"tenant_id": tenantID, "code": se.Code},
		})
		return s.dropWaitingTrial(ctx, tenantID)
	case err != nil:
		logging.Warn(ctx, err, "waiting trial did not start", "app-store-waiting-trial-failed", logging.TenantID(tenantID))
		return storeterms.ErrTrialNotStarted
	}
	if err := s.saveOrganization(ctx, tenantID, org); err != nil {
		return err
	}
	logging.Info(ctx, "waiting trial started", "app-store-waiting-trial-started", logging.TenantID(tenantID))
	return s.dropWaitingTrial(ctx, tenantID)
}

// papersJSON is the Store's list as app_store_connection keeps it; nil when
// none.
func papersJSON(p []storeapi.Paper) []byte {
	if len(p) == 0 {
		return nil
	}
	data, err := json.Marshal(p)
	if err != nil {
		return nil // a struct of strings and a bool always marshals
	}
	return data
}

// tickOf is tenantID's tick on the hosted papers, nil when none.
func (s *Service) tickOf(ctx context.Context, tenantID int64) ([]storeapi.AcceptedPaper, error) {
	row, err := s.q.GetHostedPapers(ctx, tenantID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read the hosted papers: %w", err)
	}
	return storeterms.AcceptedPapers(row.Papers, row.AcceptedAt.Time)
}

func (s *Service) dropWaitingTrial(ctx context.Context, tenantID int64) error {
	if err := s.q.DeleteSharedTrialWaiting(ctx, tenantID); err != nil {
		return fmt.Errorf("drop waiting trial: %w", err)
	}
	return nil
}

// saveTrialsWaiting keeps the organizations whose trial waits, from a
// report's answer; only a server we host that the Store shares keeps any.
func (s *Service) saveTrialsWaiting(ctx context.Context, resp storeapi.HeartbeatResponse) error {
	hosted, err := s.hosted(ctx)
	if err != nil {
		return err
	}
	waiting := []int64{}
	if hosted && resp.Shared {
		for _, o := range resp.TrialsWaiting {
			id, err := strconv.ParseInt(o, 10, 64)
			if err != nil {
				logging.Warn(ctx, err, "Store named an unknown organization", "app-store-org-unknown")
				continue
			}
			waiting = append(waiting, id)
		}
	}
	if err := s.q.ReplaceSharedTrialsWaiting(ctx, waiting); err != nil {
		return fmt.Errorf("save waiting trials: %w", err)
	}
	return nil
}

// usableState: the organization may work.
func usableState(state string) bool {
	return state == storeapi.StateTrial || state == storeapi.StateActive
}

// saveOrganizations keeps the state of every organization a report's answer
// lists. An id that is not a number of this server is skipped. On a server we
// host, an organization the answer leaves out has no access, unless it was
// saved after the report was sent (askedAt). Any other server keeps only the
// organizations it saved while it was shared: an answer never gives an
// organization a state, emails or a delete date on a server that never
// shared it.
func (s *Service) saveOrganizations(ctx context.Context, orgs []storeapi.OrganizationAccess, askedAt time.Time) error {
	hosted, err := s.hosted(ctx)
	if err != nil {
		return err
	}
	listed := make([]int64, 0, len(orgs))
	for _, o := range orgs {
		id, err := strconv.ParseInt(o.ID, 10, 64)
		if err != nil {
			logging.Warn(ctx, err, "Store named an unknown organization", "app-store-org-unknown")
			continue
		}
		if !hosted {
			_, err := s.q.GetSharedOrgAccess(ctx, id)
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("read organization %d access: %w", id, err)
			}
		}
		if err := s.saveOrganization(ctx, id, o); err != nil {
			return err
		}
		listed = append(listed, id)
		// A company that bought after its trial was refused: the Store now
		// lets it work, so it no longer waits for approval.
		if usableState(o.Access.State) {
			if _, err := s.q.ApproveWaitingSharedTenant(ctx, id); err != nil {
				return fmt.Errorf("approve organization %d: %w", id, err)
			}
		}
	}
	if hosted {
		if err := s.q.MarkUnlistedSharedOrgs(ctx, db.MarkUnlistedSharedOrgsParams{Listed: listed, AskedAt: tsOf(&askedAt)}); err != nil {
			return fmt.Errorf("mark unlisted organizations: %w", err)
		}
	}
	return nil
}

func (s *Service) saveOrganization(ctx context.Context, tenantID int64, o storeapi.OrganizationAccess) error {
	defer s.gate.forget()
	a := o.Access
	err := s.q.SaveSharedOrgAccess(ctx, db.SaveSharedOrgAccessParams{TenantID: tenantID, Plan: cutText(o.Plan, storeapi.MaxReportText),
		Limits: limitsJSON(a.Limits), State: a.State, Reason: cutText(a.Reason, maxReasonBytes), Since: tsOf(a.Since),
		LicenseEndsAt: tsOf(a.LicenseEndsAt), AccessEndsAt: tsOf(a.AccessEndsAt), DeleteAt: tsOf(o.DeleteAt),
		AiCreditCents: max(o.AICreditCents, 0), AiCreditTranslationCents: translationCreditCents(o.AICreditTranslationCents)})
	if err != nil {
		return fmt.Errorf("save organization %d access: %w", tenantID, err)
	}
	return nil
}

// Trial emails, in order; each is sent once per trial end.
const (
	noticeWeek  = "7_days"
	noticeTwo   = "2_days"
	noticeEnded = "ended"
)

// License emails, in order, by how long before the license ends; each is
// sent once per license end, and noticeEnded once it ended.
var licenseNotices = []struct {
	notice       string
	months, days int
}{{"3_months", 3, 0}, {"2_months", 2, 0}, {"1_month", 1, 0}, {"7_days", 0, 7}}

// deleteWarning is how long before its delete date an organization's admins
// are told.
const deleteWarning = 7 * 24 * time.Hour

// SharedPass is the daily pass over the organizations with a Store answer
// of their own, which only a server that shares them saves; it goes on after
// the Store takes the mark away, so those organizations still end as their
// answer says. It emails the admins of an organization whose trial ends in 7 days,
// in 2 days and at its end, whose license ends in 3, 2 and 1 months, in 7
// days and at its end, and 7 days before its data goes; on the delete
// date, once they were told, it closes the organization, and tenantdelete
// removes its data. Without a mailer nobody is told, so nothing is deleted.
// An organization that fails is reported and tried again the next day; only
// a failed list fails the pass.
func (s *Service) SharedPass(ctx context.Context, now time.Time) error {
	if s.mail == nil {
		return nil
	}
	rows, err := s.q.ListSharedOrgsToNotify(ctx)
	if err != nil {
		return fmt.Errorf("list shared organizations: %w", err)
	}
	for _, r := range rows {
		if err := s.sharedOrg(ctx, r, now); err != nil {
			logging.Warn(ctx, err, "shared-hosting organization pass failed", "shared-org-pass-failed", logging.TenantID(r.TenantID))
			class := errtrack.ClassStateWriteFailed
			if errors.Is(err, errNoAdminMailed) {
				class = errtrack.ClassEmailSendFailed
			}
			errtrack.Capture(ctx, err, errtrack.CaptureOptions{Class: class, Message: "shared-hosting organization skipped today",
				Subsystem: "worker", Event: "shared-org-pass"})
		}
	}
	return nil
}

func (s *Service) sharedOrg(ctx context.Context, r db.ListSharedOrgsToNotifyRow, now time.Time) error {
	if r.AccessEndsAt.Valid && !r.LicenseEndsAt.Valid {
		if notice := trialNotice(r.State, r.TrialNotice, r.AccessEndsAt.Time, now); notice != "" {
			if err := s.mailAdmins(ctx, r.TenantID, trialEmail(s.cfg.BaseURL, r.Name, notice, r.AccessEndsAt.Time)); err != nil {
				return err
			}
			if err := s.q.SetSharedTrialNotice(ctx, db.SetSharedTrialNoticeParams{TenantID: r.TenantID, Notice: notice}); err != nil {
				return err
			}
		}
	}
	if r.LicenseEndsAt.Valid {
		if notice := licenseNotice(r.State, r.LicenseNotice, r.LicenseEndsAt.Time, now); notice != "" {
			if err := s.mailAdmins(ctx, r.TenantID, licenseEmail(s.cfg.BaseURL, r.Name, notice, r.LicenseEndsAt.Time)); err != nil {
				return err
			}
			if err := s.q.SetSharedLicenseNotice(ctx, db.SetSharedLicenseNoticeParams{TenantID: r.TenantID, Notice: notice}); err != nil {
				return err
			}
		}
	}
	if !r.DeleteAt.Valid || usableState(r.State) {
		return nil
	}
	if !r.DeleteWarnedAt.Valid {
		if now.Before(r.DeleteAt.Time.Add(-deleteWarning)) {
			return nil
		}
		if err := s.mailAdmins(ctx, r.TenantID, deleteEmail(r.Name, r.DeleteAt.Time, r.LicenseEndsAt.Valid)); err != nil {
			return err
		}
		return s.q.SetSharedDeleteWarned(ctx, r.TenantID)
	}
	// A store that did not answer today may know of a purchase: an old
	// delete date never closes an organization.
	if now.Before(r.DeleteAt.Time) || !r.Fresh {
		return nil
	}
	if s.closer == nil {
		return errNoCloser
	}
	people, err := s.closer.Close(ctx, r.TenantID)
	if err != nil {
		return fmt.Errorf("close organization: %w", err)
	}
	logging.Info(ctx, "shared-hosting organization closed after its trial", "shared-org-deleted",
		logging.TenantID(r.TenantID), logging.Count(int(people)))
	return nil
}

// OrgCloser closes an organization for its delete, with the accounts of its
// people who belong to no other organization (tenantdelete.Closer).
type OrgCloser interface {
	Close(ctx context.Context, tenantID int64) (people int64, err error)
}

// SetOrgCloser lets the daily pass close an organization on its delete date.
func (s *Service) SetOrgCloser(c OrgCloser) { s.closer = c }

// errNoCloser: the daily pass reached a delete date with no SetOrgCloser.
var errNoCloser = errors.New("no organization closer set: the organization stays until one is")

// trialNotice is the trial email due now, "" when none: the next one after
// sent, by the days left to end. A trial that ended (or a state past the
// trial) gets only the last one.
func trialNotice(state, sent string, end, now time.Time) string {
	if sent == noticeEnded {
		return ""
	}
	if !now.Before(end) || state != storeapi.StateTrial {
		if state == storeapi.StateExpired || state == storeapi.StateTrial {
			return noticeEnded
		}
		return ""
	}
	left := end.Sub(now)
	switch {
	case left <= 2*24*time.Hour && sent != noticeTwo:
		return noticeTwo
	case left <= 7*24*time.Hour && sent == "":
		return noticeWeek
	}
	return ""
}

// licenseNotice is the license email due now, "" when none: the latest one
// whose time has come, when it comes after sent, and noticeEnded once the
// store says the license expired.
func licenseNotice(state, sent string, end, now time.Time) string {
	if sent == noticeEnded {
		return ""
	}
	if state == storeapi.StateExpired {
		return noticeEnded
	}
	if !now.Before(end) || state != storeapi.StateActive {
		return ""
	}
	due, sentAt := -1, -1
	for i, n := range licenseNotices {
		if !now.Before(end.AddDate(0, -n.months, -n.days)) {
			due = i
		}
		if n.notice == sent {
			sentAt = i
		}
	}
	if due <= sentAt {
		return ""
	}
	return licenseNotices[due].notice
}

// translationCreditCents is the translation budget's limit to save: nil when
// the Store names none, so the assistant's limit applies; never below 0.
func translationCreditCents(cents *int64) *int64 {
	if cents == nil {
		return nil
	}
	return ptr.To(max(*cents, 0))
}
