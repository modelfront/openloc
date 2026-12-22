package appstore

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"errors"
	"fmt"
	"net/url"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"github.com/jackc/pgx/v5/pgxpool"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/logging"
	"openloc/internal/secrets"
	"openloc/pkg/storeapi"
)

// developerPath is the store's developer platform, where developers publish.
const developerPath = "/developer"

// URL is the store's origin, "" for a nil Service.
func (s *Service) URL() string {
	if s == nil {
		return ""
	}
	return s.cfg.StoreURL
}

// DeveloperURL is the address of the store's developer platform, or "" when
// this server names no store or the Service is nil.
func (s *Service) DeveloperURL() string {
	if s == nil {
		return ""
	}
	return DeveloperURL(s.cfg.StoreURL)
}

// DeveloperURL is the developer platform of the store at storeURL, or "" when
// storeURL is empty.
func DeveloperURL(storeURL string) string {
	if storeURL == "" {
		return ""
	}
	return strings.TrimSuffix(storeURL, "/") + developerPath
}

// ListingURL is the address of an app's public page on the store, or ""
// when this server names no store.
func (s *Service) ListingURL(appID string) string {
	if s.cfg.StoreURL == "" {
		return ""
	}
	return strings.TrimSuffix(s.cfg.StoreURL, "/") + storeapi.ListingPath(appID)
}

// CallbackPath is where the store sends the admin back.
const CallbackPath = "/api/platform/app-store/callback"

// Config is the deployment's Store settings.
type Config struct {
	// StoreURL is the store's origin.
	StoreURL string
	// BaseURL is this server's origin; the store redirects to it.
	BaseURL string
	// Revision is this server's version, sent in the report.
	Revision string
	// Hosted, when set, are credentials from the deployment: an instance we
	// host. It needs no connect step. A server connected with Connect is one
	// we host too while the Store gives it the hosted plan and PlatformAdmins
	// is set (Service.hosted).
	Hosted *HostedCredentials
	// PlatformAdmins: the deployment names platform admins
	// (PLATFORM_ADMIN_EMAILS). Without them every organization's owner is an
	// instance admin, so the Store's hosted plan does not make the server
	// shared.
	PlatformAdmins bool
	// StoreKeys are the Store keys a knock (storeapi.PathSyncRequest) must
	// be signed with: extension.TrustedKeys. None refuses every knock.
	StoreKeys map[string]ed25519.PublicKey
	// CatalogTTL is how long a fetched catalog is reused; 0 means 5 minutes.
	CatalogTTL time.Duration
}

// HostedCredentials come from APP_STORE_INSTANCE_ID and _SECRET.
type HostedCredentials struct {
	InstanceID, Secret, Company, AdminEmail string
}

// msgMarkIgnored is the Store page's line when the Store's mark is ignored
// for want of platform admins.
const msgMarkIgnored = "The Store marked this server shared, but its deployment names no platform admins (PLATFORM_ADMIN_EMAILS), so it shares nothing."

// msgHostedConnection refuses Connect and Disconnect on a server we host.
const msgHostedConnection = "This server is hosted by OpenLoc, so its Store connection cannot be changed here."

// UserError is a refusal the admin sees as is.
type UserError struct{ Msg string }

func (e *UserError) Error() string { return e.Msg }

// ErrStoreNotUp: the store does not answer its health check (not launched
// yet, or down), so there is no page to send the admin to.
var ErrStoreNotUp = errors.New("the Store is not up")

// Service holds the connection logic.
type Service struct {
	// now is the heartbeat's clock; nil is time.Now.
	now    func() time.Time
	q      db.Querier
	enc    *secrets.Encryptor
	client *Client
	cfg    Config
	cache  catalogCache
	// mail emails organization admins on a server we host and share; nil
	// sends nothing.
	mail Mailer
	// closer closes an organization on its delete date; nil closes none.
	closer OrgCloser
	gate   gateCache
	// featureUse keeps the feature use setting (CountsFeatureUse).
	featureUse featureUseCache
	// updates is nil when pre-installed integrations are not updated from
	// the Store.
	updates *preinstalledUpdates
	// queue runs a sync the Store asks for; nil queues none. pool holds
	// the lock that runs one such sync at a time.
	queue TaskQueue
	pool  *pgxpool.Pool
	// reports keeps the last report a sync may send again.
	reports reportCache
}

// NewService returns a Service. enc may be nil when AI_SECRETS_KEY is unset;
// connecting is then refused.
func NewService(q db.Querier, enc *secrets.Encryptor, cfg Config) *Service {
	return &Service{q: q, enc: enc, client: NewClient(cfg.StoreURL), cfg: cfg}
}

// Pending is a started connection: the admin's browser keeps State and
// Verifier in a cookie until the store sends them back.
type Pending struct {
	RedirectURL string
	State       string
	Verifier    string
}

// Start returns the store page to send the admin to, or ErrStoreNotUp.
// email is the admin's OpenLoc login: the store connects only a Store account
// with the same email.
func (s *Service) Start(ctx context.Context, email string) (Pending, error) {
	if err := s.refuseHosted(ctx); err != nil {
		return Pending{}, err
	}
	if s.enc == nil {
		return Pending{}, &UserError{Msg: "Set AI_SECRETS_KEY on this server before connecting the Store."}
	}
	if err := s.client.Health(ctx); err != nil {
		return Pending{}, fmt.Errorf("%w: %w", ErrStoreNotUp, err)
	}
	state, err := random()
	if err != nil {
		return Pending{}, err
	}
	verifier, err := random()
	if err != nil {
		return Pending{}, err
	}
	q := url.Values{
		"redirect_uri":      {s.callbackURL()},
		"state":             {state},
		"code_challenge":    {storeapi.CodeChallenge(verifier)},
		storeapi.QueryEmail: {email},
	}
	return Pending{RedirectURL: s.cfg.StoreURL + storeapi.PathConnect + "?" + q.Encode(), State: state, Verifier: verifier}, nil
}

// Admin is who connected the server; the report names them.
type Admin struct {
	UserID  int64
	Email   string
	Company string
}

// Finish exchanges the code the store sent back and saves the credentials.
func (s *Service) Finish(ctx context.Context, admin Admin, code, verifier string) error {
	if err := s.refuseHosted(ctx); err != nil {
		return err
	}
	creds, err := s.client.Exchange(ctx, storeapi.ExchangeRequest{Code: code, RedirectURI: s.callbackURL(), CodeVerifier: verifier})
	if err != nil {
		return err
	}
	if creds.Access == nil {
		return errNoAccess
	}
	secret, err := s.enc.Encrypt(creds.Secret)
	if err != nil {
		return fmt.Errorf("encrypt Store secret: %w", err)
	}
	if err := s.q.SaveAppStoreConnection(ctx, db.SaveAppStoreConnectionParams{
		InstanceID: creds.InstanceID, SecretEncrypted: secret, Plan: creds.Plan, Limits: limitsJSON(creds.Access.Limits),
		InstanceKey: creds.Key, KeyExpiresAt: ts(creds.KeyExpiresAt),
		Company: admin.Company, AdminEmail: admin.Email, ConnectedBy: &admin.UserID,
	}); err != nil {
		return err
	}
	return s.recordAccess(ctx, creds.InstanceID, creds.Access)
}

// errNoAccess is a 2xx store answer without the connection's state: a bug in
// the store.
var errNoAccess = errors.New("the Store: the answer carries no access state")

// disconnectTimeout bounds telling the Store of a disconnect: the admin
// waits for it.
const disconnectTimeout = 10 * time.Second

// Disconnect tells the Store, then forgets the credentials. The Store then
// frees the server host, so the next connect needs no "Disconnect the old
// server" there. A Store that cannot be told (down, unreachable, too old
// to know the call) does not stop the disconnect: told is false, and the
// Store's connect page still offers to disconnect the old server. A Store
// that no longer knows the credentials has nothing to free: told is true.
// A Store that answers hosted keeps the connection: the server's agreement
// decides when it stops, also before this server has synced that plan.
//
// It runs on a context the request cannot cancel: once the Store has
// cleared the secret, the local delete must happen too.
func (s *Service) Disconnect(ctx context.Context) (told bool, err error) {
	if err := s.refuseHosted(ctx); err != nil {
		return false, err
	}
	ctx = context.WithoutCancel(ctx)
	defer s.gate.forget()
	told = true
	c, err := s.credentials(ctx)
	switch {
	case errors.Is(err, errNotConnected):
	case err != nil:
		told = false
		logging.Warn(ctx, err, "Store not told of the disconnect", "app-store-disconnect-not-told")
	default:
		tctx, cancel := context.WithTimeout(ctx, disconnectTimeout)
		err := s.client.Disconnect(tctx, storeapi.DisconnectRequest{InstanceID: c.id, Secret: c.secret})
		cancel()
		var se *StoreError
		isStore := errors.As(err, &se)
		switch {
		case err == nil, isStore && se.Code == storeapi.ErrUnknown:
		case isStore && se.Code == storeapi.ErrHosted:
			return false, &UserError{Msg: msgHostedConnection}
		default:
			told = false
			logging.Warn(ctx, err, "Store not told of the disconnect", "app-store-disconnect-not-told")
		}
	}
	if err := s.q.DeleteAppStoreConnection(ctx); err != nil {
		return false, err
	}
	return told, nil
}

// Heartbeat records the usage numbers, sends the daily report and saves the
// renewed key and the state. A refusal by the store is not retried: one that
// carries the state is recorded as that state, an unknown instance as
// StateUnknownInstance, any other one is kept for the admin. With no
// connection it does nothing.
func (s *Service) Heartbeat(ctx context.Context) error {
	return s.heartbeat(ctx, 0)
}

// heartbeat is Heartbeat; it sends again a report built less than reuse ago
// on the same day.
func (s *Service) heartbeat(ctx context.Context, reuse time.Duration) error {
	// The Usage page reads the recorded days, also on a server that is not
	// connected.
	now := time.Now()
	if s.now != nil {
		now = s.now()
	}
	// Whatever the Store answers, no active person is kept past the day
	// before the usage day.
	s.forgetActiveUsersBefore(ctx, reportDay(now).AddDate(0, 0, -1))
	s.forgetFeatureUseWhileOff(ctx)
	if err := s.recordUsage(ctx, now); err != nil {
		return err
	}
	c, err := s.credentials(ctx)
	if errors.Is(err, errNotConnected) {
		return nil
	}
	if err != nil {
		return err
	}
	listed, err := s.q.ListReportOrganizationIDs(ctx)
	if err != nil {
		return fmt.Errorf("list the organizations to report: %w", err)
	}
	report, err := s.reports.get(c.company, c.adminEmail, listed, now, reuse, func() (storeapi.Report, error) {
		return s.Report(ctx, c.company, c.adminEmail, now)
	})
	if err != nil {
		return err
	}
	req, err := fitRequest(storeapi.HeartbeatRequest{InstanceID: c.id, Secret: c.secret, Report: report},
		storeapi.MaxReportOrganizations, storeapi.MaxReportBytes)
	if err != nil {
		return err
	}
	resp, err := s.client.Heartbeat(ctx, req)
	var se *StoreError
	if errors.As(err, &se) && se.Status/100 == 4 {
		switch {
		case se.Access != nil || se.Code == storeapi.ErrUnknown:
			st := se.Access
			if st == nil {
				st = &storeapi.Access{State: StateUnknownInstance}
			}
			if err := s.recordAccess(ctx, c.id, st); err != nil {
				return err
			}
			if c.saved {
				return s.q.SetAppStoreError(ctx, db.SetAppStoreErrorParams{LastError: nil, InstanceID: c.id})
			}
			return nil
		case c.saved:
			msg := se.Message
			return s.q.SetAppStoreError(ctx, db.SetAppStoreErrorParams{LastError: &msg, InstanceID: c.id})
		}
	}
	if err != nil {
		return err
	}
	if resp.Access == nil {
		return errNoAccess
	}
	s.forgetActiveUsersBefore(ctx, reportDay(now))
	if !c.saved {
		// A hosted server's first report: keep the key where a connected
		// server keeps it. Its secret stays in the deployment.
		err = s.q.SaveAppStoreConnection(ctx, db.SaveAppStoreConnectionParams{
			InstanceID: c.id, Plan: resp.Plan, Limits: limitsJSON(resp.Access.Limits), InstanceKey: resp.Key,
			KeyExpiresAt: ts(resp.KeyExpiresAt), Company: c.company, AdminEmail: c.adminEmail, Shared: resp.Shared,
			Papers: papersJSON(resp.Papers),
		})
	} else {
		err = s.q.RenewAppStoreKey(ctx, db.RenewAppStoreKeyParams{
			InstanceKey: resp.Key, KeyExpiresAt: ts(resp.KeyExpiresAt), Plan: resp.Plan, InstanceID: c.id,
			Limits: limitsJSON(resp.Access.Limits), Shared: resp.Shared, Papers: papersJSON(resp.Papers),
		})
	}
	if err != nil {
		return err
	}
	if resp.Shared && len(resp.Papers) == 0 {
		// Sign-ups on this server wait for the list.
		const message, event = "Store papers missing", "app-store-papers-missing"
		err := errors.New("the Store shares this server but gives no papers")
		logging.Error(ctx, err, message, event)
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "appstore", Event: event,
		})
	}
	if resp.Plan == storeapi.PlanHosted && s.cfg.Hosted == nil && !s.cfg.PlatformAdmins {
		logging.Warn(ctx, errors.New("the hosted plan needs PLATFORM_ADMIN_EMAILS"), msgMarkIgnored,
			"app-store-hosted-without-platform-admins")
	}
	if err := s.saveOrganizations(ctx, resp.Organizations, now); err != nil {
		return err
	}
	if err := s.saveTrialsWaiting(ctx, resp); err != nil {
		return err
	}
	if err := s.recordAccess(ctx, c.id, resp.Access); err != nil {
		return err
	}
	s.updatePreinstalled(ctx, resp.Preinstalled)
	if err := s.reportDeleted(ctx, c, resp.OrganizationRecords); err != nil {
		// The next report's answer lists them again.
		const message, event = "Store not told which organizations are deleted", "app-store-organizations-deleted-failed"
		logging.Warn(ctx, err, message, event)
		errtrack.Capture(ctx, err, errtrack.CaptureOptions{
			Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "appstore", Event: event,
		})
	}
	return nil
}

var errNotConnected = errors.New("not connected")

// hosted: this is a server we host, which shares its organizations. Its
// deployment names its Store credentials, or the Store gives its saved
// connection the hosted plan and the deployment names platform admins: staff
// mark it in the Store, and the next sync brings the mark, or takes it away.
func (s *Service) hosted(ctx context.Context) (bool, error) {
	if s.cfg.Hosted != nil {
		return true, nil
	}
	a, err := s.access(ctx, time.Now())
	if err != nil {
		return false, err
	}
	return s.isHosted(a), nil
}

// isHosted is hosted for a connection already read. A connection the Store
// no longer knows is not marked.
func (s *Service) isHosted(a access) bool {
	return s.cfg.Hosted != nil ||
		s.cfg.PlatformAdmins && a.conn != nil && a.conn.Plan == storeapi.PlanHosted && a.state != StateUnknownInstance
}

// shared: a server we host that the Store shares, so a new organization
// gets a trial. A server with deployment credentials is shared until its
// first report brings the Store's answer.
func (s *Service) shared(ctx context.Context) (bool, error) {
	a, err := s.access(ctx, time.Now())
	if err != nil {
		return false, err
	}
	return s.isShared(a), nil
}

// isShared is shared for a connection already read.
func (s *Service) isShared(a access) bool {
	return s.isHosted(a) && (a.conn == nil || a.conn.Shared)
}

// refuseHosted refuses a change of the Store connection on a server we host.
func (s *Service) refuseHosted(ctx context.Context) error {
	hosted, err := s.hosted(ctx)
	if err != nil {
		return err
	}
	if hosted {
		return &UserError{Msg: msgHostedConnection}
	}
	return nil
}

type creds struct {
	id, secret, company, adminEmail string
	// saved: the connection row is this instance's.
	saved bool
}

// credentials returns the instance id and secret: the deployment's for a
// hosted server, else the saved connection's.
func (s *Service) credentials(ctx context.Context) (creds, error) {
	conn, err := s.q.GetAppStoreConnection(ctx)
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return creds{}, fmt.Errorf("get Store connection: %w", err)
	}
	found := err == nil
	if h := s.cfg.Hosted; h != nil {
		return creds{id: h.InstanceID, secret: h.Secret, company: h.Company, adminEmail: h.AdminEmail,
			saved: found && conn.InstanceID == h.InstanceID}, nil
	}
	if !found {
		return creds{}, errNotConnected
	}
	if s.enc == nil {
		return creds{}, errors.New("the Store: AI_SECRETS_KEY is not set")
	}
	secret, err := s.enc.Decrypt(conn.SecretEncrypted)
	if err != nil {
		return creds{}, fmt.Errorf("decrypt Store secret: %w", err)
	}
	return creds{id: conn.InstanceID, secret: secret, company: conn.Company, adminEmail: conn.AdminEmail, saved: true}, nil
}

// host is this server's public host[:port], lower case, as in the
// redirect_uri the Store keeps: what a knock is signed for.
func (s *Service) host() string {
	u, err := url.Parse(s.cfg.BaseURL)
	if err != nil {
		return ""
	}
	return strings.ToLower(u.Host)
}

func (s *Service) callbackURL() string {
	return strings.TrimRight(s.cfg.BaseURL, "/") + CallbackPath
}

func random() (string, error) {
	b := make([]byte, 32)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("random: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b), nil
}

func ts(t time.Time) pgtype.Timestamptz { return pgtype.Timestamptz{Time: t, Valid: true} }
