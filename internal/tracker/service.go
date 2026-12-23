package tracker

import (
	"bytes"
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"openloc/internal/appstore"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/emaillayout"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/portalhost"
	"openloc/internal/signedtoken"
	"openloc/pkg/trackerapi"
)

// KeySource is where the instance key comes from: the Store connection
// (*appstore.Service). A server without usable store access answers an
// *appstore.NotConnectedError.
type KeySource interface {
	InstanceKey(ctx context.Context) (string, error)
}

// Why the tracker is off, as Access reports it.
const (
	OffNoTracker    = "no_tracker"
	OffNotConnected = "not_connected"
	OffRefused      = "refused"
)

const (
	msgNoTracker    = "This server does not send issue reports anywhere."
	msgNotConnected = "Issue reports need this server's Store connection. Ask your platform admin to connect it."
	msgRefused      = "Issue reports are not available: the Store no longer allows this server. Ask your platform admin to check the Store connection."
	msgUnreachable  = "The issue tracker is not reachable right now. Try again later."
)

// UnavailableError is a call this server cannot make: it has no tracker, no
// store access, or the tracker refused its key. Message is safe to show.
type UnavailableError struct {
	Reason  string
	Message string
}

func (e *UnavailableError) Error() string { return "tracker unavailable: " + e.Reason }

// Access is whether the server reaches the tracker now.
type Access struct {
	On      bool
	Reason  string
	Message string
}

// Service is the tracker as this server uses it.
type Service struct {
	client    *Client
	q         db.Querier
	keys      KeySource
	hosts     portalhost.Hosts
	verifyKey []byte
	teamView  bool
	now       func() time.Time
}

// NewService builds the service. trackerURL "" turns the tracker off;
// hosts are this server's origins; the one a request came to may frame the
// embedded pages. verifyKey signs the assistant's checks (DeriveVerificationKey); nil
// picks a random one, good on this process only.
func NewService(q db.Querier, keys KeySource, trackerURL string, hosts portalhost.Hosts, verifyKey []byte) *Service {
	if verifyKey == nil {
		verifyKey = signedtoken.RandomKey()
	}
	return &Service{client: NewClient(strings.TrimRight(trackerURL, "/")), q: q, keys: keys,
		hosts: hosts, verifyKey: verifyKey, now: time.Now}
}

// WithTeamView turns the support team's view on or off (TRACKER_TEAM_VIEW)
// and returns the service. Set it before the server takes requests.
func (s *Service) WithTeamView(on bool) *Service {
	s.teamView = on
	return s
}

// TeamView reports whether this server offers its platform admins the
// support team's view of Reported issues, every org's issues. Only a server
// the tracker names gets it there, so it is off unless the deployment turns
// it on.
func (s *Service) TeamView() bool { return s.Configured() && s.teamView }

// Configured reports whether the server names a tracker at all.
func (s *Service) Configured() bool { return s != nil && s.client.baseURL != "" }

// URL is the tracker's origin, "" for none.
func (s *Service) URL() string {
	if !s.Configured() {
		return ""
	}
	return s.client.baseURL
}

// Access reports whether the tracker may be used now: a tracker URL, a store
// instance key that has not run out, and no refusal of that key on record. A
// tracker that does not answer leaves it on: the pages say so themselves.
func (s *Service) Access(ctx context.Context) (Access, error) {
	_, err := s.key(ctx, false)
	var ue *UnavailableError
	if errors.As(err, &ue) {
		return Access{Reason: ue.Reason, Message: ue.Message}, nil
	}
	if err != nil {
		return Access{}, err
	}
	return Access{On: true}, nil
}

// Enabled is Access as a yes or no; a failure to tell reads as no.
func (s *Service) Enabled(ctx context.Context) bool {
	a, err := s.Access(ctx)
	if err != nil {
		logging.Error(ctx, err, "checking the issue tracker access failed", "tracker-access-failed")
		return false
	}
	return a.On
}

// key is the instance key to call with. ignoreRefusal lets the sync task ask
// again with a refused key, so a server the store allows again gets its
// tracker back.
func (s *Service) key(ctx context.Context, ignoreRefusal bool) (string, error) {
	if !s.Configured() {
		return "", &UnavailableError{Reason: OffNoTracker, Message: msgNoTracker}
	}
	key, err := s.keys.InstanceKey(ctx)
	var nc *appstore.NotConnectedError
	if errors.As(err, &nc) {
		if nc.State == appstore.StateNotConnected {
			return "", &UnavailableError{Reason: OffNotConnected, Message: msgNotConnected}
		}
		return "", &UnavailableError{Reason: OffRefused, Message: msgRefused}
	}
	if err != nil {
		return "", err
	}
	if ignoreRefusal {
		return key, nil
	}
	st, err := s.q.GetTrackerClientState(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return "", fmt.Errorf("get tracker state: %w", err)
	}
	if err == nil && st.RefusedKeySha256 != nil && bytes.Equal(st.RefusedKeySha256, keyHash(key)) {
		return "", &UnavailableError{Reason: OffRefused, Message: msgRefused}
	}
	return key, nil
}

func keyHash(key string) []byte {
	sum := sha256.Sum256([]byte(key))
	return sum[:]
}

// call sends req with the instance key. A refusal of the key is recorded, so
// the feature turns off for every replica, and answered as unavailable.
func (s *Service) call(ctx context.Context, req request, out any) error {
	return s.callWith(ctx, req, out, false)
}

func (s *Service) callWith(ctx context.Context, req request, out any, ignoreRefusal bool) error {
	key, err := s.key(ctx, ignoreRefusal)
	if err != nil {
		return err
	}
	req.key = key
	err = s.client.do(ctx, req, out)
	var te *Error
	if errors.As(err, &te) && te.Refused() {
		logging.Warn(ctx, err, "the issue tracker refused this server's instance key", "tracker-key-refused",
			logging.Label("tracker.code", te.Code))
		if serr := s.q.SetTrackerRefusal(ctx, db.SetTrackerRefusalParams{KeySha256: keyHash(key), Code: &te.Code}); serr != nil {
			return fmt.Errorf("record tracker refusal: %w", serr)
		}
		return &UnavailableError{Reason: OffRefused, Message: msgRefused}
	}
	if err == nil && ignoreRefusal {
		if cerr := s.q.ClearTrackerRefusal(ctx); cerr != nil {
			return fmt.Errorf("clear tracker refusal: %w", cerr)
		}
	}
	return err
}

// ErrNotMember: the caller has no live membership in the org (a platform
// operator viewing it, a disabled member). The tracker hears only of members.
var ErrNotMember = httputil.NewForbiddenError("Reported issues are open to the organization's members.")

// actor is the member as the tracker stores them: the org's and the user's
// names, the user's email and the membership's role, read now, so they follow
// renames and role changes.
func (s *Service) actor(ctx context.Context, m Member) (*trackerapi.Actor, error) {
	row, err := s.q.GetTrackerActor(ctx, db.GetTrackerActorParams{TenantID: m.TenantID, UserID: m.UserID})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, ErrNotMember
	}
	if err != nil {
		return nil, fmt.Errorf("get tracker actor: %w", err)
	}
	return &trackerapi.Actor{
		Org:  trackerapi.ActorOrg{ID: m.TenantID, Name: row.OrgName},
		User: trackerapi.ActorUser{ID: m.UserID, Name: row.UserName, Email: row.UserEmail, Role: row.Role},
	}, nil
}

// origin is this server's origin the request came to: the one page that may
// frame the embedded pages.
func (s *Service) origin(ctx context.Context) (string, error) {
	u, err := url.Parse(s.hosts.Of(ctx))
	if err != nil || u.Scheme == "" || u.Host == "" {
		return "", errors.New("BASE_URL is not an origin")
	}
	return u.Scheme + "://" + u.Host, nil
}

// link is the app's page of an issue, for the bell and the email.
func (s *Service) link(issueID int64) string {
	return emaillayout.AppURL(s.hosts.App, fmt.Sprintf("/issues/%d", issueID))
}

// IssueThread is the email thread of an issue: every email about it names
// it, so mail apps group them. The id holds the app's host and the issue's
// filing time besides its number: two servers, or one whose numbers start
// over, never share a thread.
func IssueThread(baseURL string, id int64, filed time.Time) emaillayout.Thread {
	host := "openloc"
	if u, err := url.Parse(baseURL); err == nil && u.Hostname() != "" {
		host = u.Hostname()
	}
	return emaillayout.Thread{ID: fmt.Sprintf("issue-%d-%d.%s", id, filed.UnixMicro(), host)}
}
