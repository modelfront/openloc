package cms

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/oauth2"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/pkg/extsdk"
)

const (
	authSignIn = "sign_in"
	// signInLife is how long a started sign-in waits for the vendor to send
	// the browser back.
	signInLife = 10 * time.Minute
	// SignInCallbackPath is the address registered with the vendors' apps.
	SignInCallbackPath = "/api/integrations/sign-in/callback"
	// msgSignInLost is the connection's last error once the vendor stopped
	// accepting its sign-in.
	msgSignInLost = "The sign-in is no longer valid. Sign in again."
	// renewWait is how long a renewal waits for the ones before it, and
	// renewTimeout bounds the whole renewal: what is left after the wait
	// outlasts the token request's own 30 seconds.
	renewWait    = time.Minute
	renewTimeout = 2 * time.Minute
	// maxRenewals is how many renewals a process runs at once. Each holds a
	// database connection while the vendor answers.
	maxRenewals = 2
)

// SignInStart is what the admin's form sends to start a sign-in: a new
// connection's fields (Draft) or, with ConnectionID, a connection to sign in
// again; an empty Login is then the one it was made with.
type SignInStart struct {
	ExtID        string          `json:"ext_id"`
	Login        string          `json:"login"`
	ConnectionID int64           `json:"connection_id"`
	Draft        ConnectionInput `json:"draft"`
}

// SignInOffer is what a connector offers for signing in on this server.
type SignInOffer struct {
	Logins []extsdk.Login `json:"logins"`
	// KeyField is the config field only a key connection fills in: the
	// client id, "" when the connector has none.
	KeyField string `json:"key_field"`
}

// SignInOffer is the connector's offer, nil when this server has none.
func (s *Service) SignInOffer(inst extension.Installed) *SignInOffer {
	if _, ok := s.signInClient(inst); !ok {
		return nil
	}
	o := &SignInOffer{Logins: inst.Manifest.SignIn.Logins}
	if a := inst.Manifest.Auth; a != nil {
		o.KeyField = a.ClientIDField
	}
	return o
}

// signInClient is the operator's client id for the integration, when it may
// use it: an integration with sign_in, pre-installed or signed by the Store,
// with no license key to ask for (a sign-in collects none). A custom upload
// gets one only in dev mode, so a look-alike zip cannot sign in as the
// operator's app on a server others use.
func (s *Service) signInClient(inst extension.Installed) (string, bool) {
	m := inst.Manifest
	trusted := inst.Server || inst.Store || inst.Custom() && extension.Custom().DevMode
	if m.SignIn == nil || !trusted || extension.HasSetting(m, extsdk.SettingLicenseKey) {
		return "", false
	}
	id, ok := s.signInClients[inst.Row.ExtID]
	return id, ok && id != ""
}

// StartSignIn checks the form, keeps it for the way back, and returns the
// vendor's sign-in address for the admin's browser.
func (s *Service) StartSignIn(ctx context.Context, tenantID, userID int64, in SignInStart) (string, error) {
	extID := in.ExtID
	var connID *int64
	if in.ConnectionID != 0 {
		cur, err := s.Get(ctx, tenantID, in.ConnectionID)
		if err != nil {
			return "", err
		}
		extID, connID = cur.ExtID, &cur.ID
		if in.Login == "" {
			in.Login = cur.SignInLogin
		}
	}
	inst, err := s.connectorExtension(ctx, tenantID, extID)
	if err != nil {
		return "", err
	}
	clientID, ok := s.signInClient(inst)
	if !ok {
		return "", inputErr("", "This connector has no sign-in on this server. Use a key instead.")
	}
	login, ok := extension.SignInLogin(inst.Manifest, in.Login)
	if !ok {
		return "", inputErr("login", "Pick where to sign in.")
	}
	draft := in.Draft
	draft.ExtID, draft.Token, draft.LicenseKey, draft.BaseURL = inst.Row.ExtID, "", nil, ""
	if connID == nil {
		if _, err := s.check(ctx, tenantID, inst, draft, true); err != nil {
			return "", err
		}
	} else {
		draft = ConnectionInput{}
	}
	if s.enc == nil {
		return "", extension.ErrNotConfigured
	}
	state, pkce := rand.Text(), oauth2.GenerateVerifier()
	verifier, err := s.enc.Encrypt(pkce)
	if err != nil {
		return "", fmt.Errorf("encrypt verifier: %w", err)
	}
	raw, err := json.Marshal(draft)
	if err != nil {
		return "", fmt.Errorf("encode draft: %w", err)
	}
	if err := s.q.CreateCMSSignInState(ctx, db.CreateCMSSignInStateParams{
		StateHash: stateHash(state), TenantID: tenantID, UserID: userID, ExtID: inst.Row.ExtID,
		ConnectionID: connID, Draft: raw, Login: login.URL, VerifierEncrypted: verifier,
		ExpiresAt: pgtype.Timestamptz{Time: time.Now().Add(signInLife), Valid: true},
	}); err != nil {
		return "", fmt.Errorf("save sign-in: %w", err)
	}
	return extension.AuthorizeURL(inst.Manifest, login.URL, clientID, s.relay.RedirectURI(SignInCallbackPath),
		s.relay.StampState(state), oauth2.S256ChallengeFromVerifier(pkce)), nil
}

// FinishSignIn takes the code the vendor sent back and makes (or signs in
// again) the connection. state is the one StartSignIn made, without a host
// stamp; only the admin who started it may finish it.
func (s *Service) FinishSignIn(ctx context.Context, tenantID, userID int64, state, code string) (db.CmsConnection, error) {
	st, err := s.q.TakeCMSSignInState(ctx, db.TakeCMSSignInStateParams{StateHash: stateHash(state), TenantID: tenantID, UserID: userID})
	if errors.Is(err, pgx.ErrNoRows) || err == nil && time.Now().After(st.ExpiresAt.Time) {
		return db.CmsConnection{}, inputErr("", "This sign-in expired or was already used. Start it again.")
	}
	if err != nil {
		return db.CmsConnection{}, fmt.Errorf("take sign-in: %w", err)
	}
	inst, err := s.connectorExtension(ctx, tenantID, st.ExtID)
	if err != nil {
		return db.CmsConnection{}, err
	}
	clientID, ok := s.signInClient(inst)
	if !ok {
		return db.CmsConnection{}, inputErr("", "This connector has no sign-in on this server. Use a key instead.")
	}
	verifier, err := s.enc.Decrypt(st.VerifierEncrypted)
	if err != nil {
		return db.CmsConnection{}, fmt.Errorf("decrypt verifier: %w", err)
	}
	tok, err := s.ext.ExchangeCode(ctx, inst, st.Login, clientID, s.relay.RedirectURI(SignInCallbackPath), code, verifier)
	if err != nil {
		return db.CmsConnection{}, signInRefusal(inst.Name(), err)
	}
	if tok.RefreshToken == "" {
		return db.CmsConnection{}, inputErr("", inst.Name()+" sent no refresh token, so the connection could not keep working. Check that the app allows refresh tokens.")
	}
	baseURL := tok.BaseURL
	if baseURL == "" {
		baseURL = strings.TrimRight(st.Login, "/")
	}
	enc, err := s.encrypt(tok.RefreshToken)
	if err != nil {
		return db.CmsConnection{}, err
	}
	sign := db.SetCMSConnectionSignInParams{TenantID: tenantID, TokenEncrypted: enc, SignInLogin: st.Login, BaseUrl: baseURL}
	if st.ConnectionID != nil {
		return s.signInAgain(ctx, tenantID, *st.ConnectionID, inst, tok, sign)
	}
	var in ConnectionInput
	if err := json.Unmarshal(st.Draft, &in); err != nil {
		return db.CmsConnection{}, fmt.Errorf("decode draft: %w", err)
	}
	v, err := s.check(ctx, tenantID, inst, in, true)
	if err != nil {
		return db.CmsConnection{}, err
	}
	v.baseURL = baseURL
	if err := s.checkKeyWith(ctx, tenantID, inst, staticTokens(tok.AccessToken), v); err != nil {
		return db.CmsConnection{}, err
	}
	config, err := json.Marshal(v.config)
	if err != nil {
		return db.CmsConnection{}, fmt.Errorf("encode config: %w", err)
	}
	var c db.CmsConnection
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		var err error
		c, err = q.CreateCMSConnection(ctx, db.CreateCMSConnectionParams{
			TenantID: tenantID, ExtID: inst.Row.ExtID, Name: v.name, TokenEncrypted: enc,
			BaseUrl: baseURL, Config: config, TemplateID: &v.template, SourceLanguage: v.source,
			TargetLanguages: v.targets, SyncIntervalMinutes: v.interval, NextSyncAt: nextSync(v.interval),
			CreatedBy: &userID,
		})
		if err != nil {
			return err
		}
		sign.ID = c.ID
		return q.SetCMSConnectionSignIn(ctx, sign)
	})
	if httputil.IsUniqueViolation(err) {
		return db.CmsConnection{}, inputErr("name", "A connection with this name already exists")
	}
	if err != nil {
		return db.CmsConnection{}, err
	}
	s.tokens.Put(c.ID, tok.AccessToken, tok.Expires)
	return s.Get(ctx, tenantID, c.ID)
}

// signInAgain saves a new sign-in on an existing connection, after the
// connector accepted it with the connection's settings, and retries the
// deliveries that failed.
func (s *Service) signInAgain(ctx context.Context, tenantID, id int64, inst extension.Installed, tok extension.SignInTokens, sign db.SetCMSConnectionSignInParams) (db.CmsConnection, error) {
	cur, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return db.CmsConnection{}, err
	}
	if cur.ExtID != inst.Row.ExtID {
		return db.CmsConnection{}, ErrNotFound
	}
	var config map[string]string
	if err := json.Unmarshal(cur.Config, &config); err != nil {
		return db.CmsConnection{}, fmt.Errorf("decode config of connection %d: %w", cur.ID, err)
	}
	v := checked{baseURL: sign.BaseUrl, source: cur.SourceLanguage, config: config}
	if err := s.checkKeyWith(ctx, tenantID, inst, staticTokens(tok.AccessToken), v); err != nil {
		return db.CmsConnection{}, err
	}
	sign.ID = id
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		if err := q.SetCMSConnectionSignIn(ctx, sign); err != nil {
			return err
		}
		return q.RearmFailedCMSDeliveries(ctx, db.RearmFailedCMSDeliveriesParams{TenantID: tenantID, ConnectionID: id})
	})
	if err != nil {
		return db.CmsConnection{}, err
	}
	s.tokens.Put(id, tok.AccessToken, tok.Expires)
	return s.Get(ctx, tenantID, id)
}

// signInRefusal is a failed code exchange as a message for the admin.
func signInRefusal(name string, err error) error {
	if errors.Is(err, extension.ErrSignInLost) {
		return inputErr("", name+" did not accept this sign-in. Start it again.")
	}
	var ce *extension.CallError
	if errors.As(err, &ce) {
		return inputErr("", connectorSays(name, ce.Msg))
	}
	return err
}

// tokensFor is the token source of a signed-in connection, nil for a key
// connection.
func (s *Service) tokensFor(conn db.CmsConnection, inst extension.Installed) (extension.TokenSource, error) {
	if conn.AuthKind != authSignIn {
		return nil, nil
	}
	clientID, ok := s.signInClient(inst)
	if !ok {
		return nil, inputErr("", "This server no longer offers sign-in for this connector. Connect it with a key instead.")
	}
	return &connTokens{s: s, tenantID: conn.TenantID, id: conn.ID, inst: inst, login: conn.SignInLogin, clientID: clientID}, nil
}

// connTokens renews one signed-in connection's access token.
type connTokens struct {
	s        *Service
	tenantID int64
	id       int64
	inst     extension.Installed
	login    string
	clientID string
}

func (t *connTokens) Token(ctx context.Context, renew bool) (string, error) {
	if !renew {
		if tok, ok := t.s.tokens.Get(t.id); ok {
			return tok, nil
		}
	}
	tok, err := t.s.renewToken(ctx, t.tenantID, t.id, t.inst, t.login, t.clientID)
	if err != nil {
		return "", err
	}
	return tok, nil
}

func (t *connTokens) LimitKey() string { return strconv.FormatInt(t.id, 10) }

// renewToken trades the connection's refresh token for a new access token
// while holding the connection's row, and saves a rotated refresh token in
// the same transaction: the vendor accepts each refresh token once, so two
// renewals at once must not both use it, and a caller that goes away must not
// stop the save. A refused refresh token marks the connection's sign-in lost.
func (s *Service) renewToken(ctx context.Context, tenantID, id int64, inst extension.Installed, login, clientID string) (string, error) {
	wait, stopWait := context.WithTimeout(ctx, renewWait)
	defer stopWait()
	release, err := s.renewing.Take(wait, login, s.renewAll)
	if err != nil {
		return "", fmt.Errorf("wait to renew the sign-in of connection %d: %w", id, err)
	}
	defer release()
	run, cancel := context.WithTimeout(context.WithoutCancel(ctx), renewTimeout)
	defer cancel()
	var tok extension.SignInTokens
	lost := false
	err = database.InTx(run, s.pool, func(_ pgx.Tx, q db.Querier) error {
		row, err := q.LockCMSConnectionToken(wait, db.LockCMSConnectionTokenParams{TenantID: tenantID, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return err
		}
		if row.SignInLostAt.Valid {
			lost = true
			return nil
		}
		refresh, err := s.enc.Decrypt(row.TokenEncrypted)
		if err != nil {
			return fmt.Errorf("decrypt refresh token of connection %d: %w", id, err)
		}
		tok, err = s.ext.RefreshToken(run, inst, row.SignInLogin, clientID, refresh)
		if errors.Is(err, extension.ErrSignInLost) {
			lost = true
			return q.MarkCMSConnectionSignInLost(run, db.MarkCMSConnectionSignInLostParams{TenantID: tenantID, ID: id, LastError: msgSignInLost})
		}
		if err != nil {
			return err
		}
		next := tok.RefreshToken
		if next == "" {
			next = refresh // the vendor keeps the old one
		}
		enc, err := s.encrypt(next)
		if err != nil {
			return err
		}
		return q.SaveCMSConnectionToken(run, db.SaveCMSConnectionTokenParams{TenantID: tenantID, ID: id, TokenEncrypted: enc})
	})
	if err != nil {
		return "", err
	}
	if lost {
		s.tokens.Drop(id)
		return "", inputErr("", msgSignInLost)
	}
	s.tokens.Put(id, tok.AccessToken, tok.Expires)
	return tok.AccessToken, nil
}

// staticTokens is one access token, for the key check right after a
// sign-in; it cannot renew.
type staticTokens string

func (t staticTokens) Token(context.Context, bool) (string, error) { return string(t), nil }

func (t staticTokens) LimitKey() string { return string(t) }

func stateHash(state string) string {
	sum := sha256.Sum256([]byte(state))
	return hex.EncodeToString(sum[:])
}
