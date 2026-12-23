package cms

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/langcode"
	"openloc/pkg/extsdk"
)

const (
	maxNameLen      = 100
	minIntervalMins = 15
	maxIntervalMins = 7 * 24 * 60
)

// ConnectionInput is a connection as the admin saves it. On an update an
// empty Token keeps the saved one, and ExtID cannot change. LicenseKey is
// only for a connector whose manifest asks for one: absent keeps the saved
// one, "" clears it.
type ConnectionInput struct {
	ExtID               string            `json:"ext_id"`
	Name                string            `json:"name"`
	Token               string            `json:"token"`
	LicenseKey          *string           `json:"license_key"`
	BaseURL             string            `json:"base_url"`
	Config              map[string]string `json:"config"`
	TemplateID          int64             `json:"template_id"`
	SourceLanguage      string            `json:"source_language"`
	TargetLanguages     []string          `json:"target_languages"`
	SyncIntervalMinutes int32             `json:"sync_interval_minutes"`
}

// checked is a ConnectionInput after validation.
type checked struct {
	name     string
	baseURL  string
	config   map[string]string
	template int64
	source   string
	targets  []string
	interval int32
}

// Get returns a live connection, or ErrNotFound.
func (s *Service) Get(ctx context.Context, tenantID, id int64) (db.CmsConnection, error) {
	c, err := s.q.GetCMSConnection(ctx, db.GetCMSConnectionParams{TenantID: tenantID, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.CmsConnection{}, ErrNotFound
	}
	return c, err
}

// Create checks a new connection with the connector (check_key) and saves
// it. userID is the admin saving it; syncs run as them.
func (s *Service) Create(ctx context.Context, tenantID, userID int64, in ConnectionInput) (db.CmsConnection, error) {
	inst, err := s.connectorExtension(ctx, tenantID, in.ExtID)
	if err != nil {
		return db.CmsConnection{}, err
	}
	v, err := s.check(ctx, tenantID, inst, in, false)
	if err != nil {
		return db.CmsConnection{}, err
	}
	token := strings.TrimSpace(in.Token)
	if token == "" {
		return db.CmsConnection{}, inputErr("token", "Enter the "+tokenNoun(inst.Manifest)+".")
	}
	license, licenseEnc, err := s.licenseKey(inst, in.LicenseKey, nil)
	if err != nil {
		return db.CmsConnection{}, err
	}
	if err := s.checkKey(ctx, tenantID, inst, extension.Secrets{Token: token, LicenseKey: license}, v); err != nil {
		return db.CmsConnection{}, err
	}
	enc, err := s.encrypt(token)
	if err != nil {
		return db.CmsConnection{}, err
	}
	config, err := json.Marshal(v.config)
	if err != nil {
		return db.CmsConnection{}, fmt.Errorf("encode config: %w", err)
	}
	c, err := s.q.CreateCMSConnection(ctx, db.CreateCMSConnectionParams{
		TenantID: tenantID, ExtID: inst.Row.ExtID, Name: v.name, TokenEncrypted: enc, KeyLast4: last4(token),
		BaseUrl: v.baseURL, Config: config, TemplateID: &v.template, SourceLanguage: v.source,
		TargetLanguages: v.targets, SyncIntervalMinutes: v.interval, NextSyncAt: nextSync(v.interval),
		CreatedBy: &userID, LicenseKeyEncrypted: licenseEnc,
	})
	if httputil.IsUniqueViolation(err) {
		return db.CmsConnection{}, inputErr("name", "A connection with this name already exists")
	}
	return c, err
}

// Update re-checks and saves a connection. An empty token keeps the saved
// one; the check then runs with it.
func (s *Service) Update(ctx context.Context, tenantID, userID, id int64, in ConnectionInput) (db.CmsConnection, error) {
	cur, err := s.Get(ctx, tenantID, id)
	if err != nil {
		return db.CmsConnection{}, err
	}
	inst, err := s.connectorExtension(ctx, tenantID, cur.ExtID)
	if err != nil {
		return db.CmsConnection{}, err
	}
	token := strings.TrimSpace(in.Token)
	signedIn := cur.AuthKind == authSignIn && token == ""
	v, err := s.check(ctx, tenantID, inst, in, signedIn)
	if err != nil {
		return db.CmsConnection{}, err
	}
	if signedIn {
		v.baseURL = cur.BaseUrl // the sign-in's account address
	}
	params := db.UpdateCMSConnectionParams{
		TenantID: tenantID, ID: id, CreatedBy: &userID, Name: v.name, BaseUrl: v.baseURL,
		TemplateID: &v.template, SourceLanguage: v.source, TargetLanguages: v.targets,
		SyncIntervalMinutes: v.interval, NextSyncAt: nextSync(v.interval),
	}
	var tokens extension.TokenSource
	switch {
	case signedIn:
		if tokens, err = s.tokensFor(cur, inst); err != nil {
			return db.CmsConnection{}, err
		}
	case token == "":
		if token, err = s.decrypt(cur); err != nil {
			return db.CmsConnection{}, err
		}
	default:
		enc, err := s.encrypt(token)
		if err != nil {
			return db.CmsConnection{}, err
		}
		l4 := last4(token)
		params.TokenEncrypted, params.KeyLast4 = &enc, &l4
	}
	license, licenseEnc, err := s.licenseKey(inst, in.LicenseKey, &cur)
	if err != nil {
		return db.CmsConnection{}, err
	}
	params.LicenseKeyEncrypted = licenseEnc
	if err := s.checkConnection(ctx, tenantID, inst, extension.Secrets{Token: token, LicenseKey: license}, tokens, v); err != nil {
		return db.CmsConnection{}, err
	}
	if params.Config, err = json.Marshal(v.config); err != nil {
		return db.CmsConnection{}, fmt.Errorf("encode config: %w", err)
	}
	// The admin may have fixed what made pushes fail: the save retries them,
	// in the same transaction.
	var c db.CmsConnection
	err = database.InTx(ctx, s.pool, func(_ pgx.Tx, q db.Querier) error {
		var err error
		if c, err = q.UpdateCMSConnection(ctx, params); err != nil {
			return err
		}
		return q.RearmFailedCMSDeliveries(ctx, db.RearmFailedCMSDeliveriesParams{TenantID: tenantID, ConnectionID: id})
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return db.CmsConnection{}, ErrNotFound
	}
	if httputil.IsUniqueViolation(err) {
		return db.CmsConnection{}, inputErr("name", "A connection with this name already exists")
	}
	return c, err
}

// Delete soft-deletes a connection and clears its saved secrets. Its history
// stays; syncs and deliveries stop.
func (s *Service) Delete(ctx context.Context, tenantID, id int64) error {
	n, err := s.q.DeleteCMSConnection(ctx, db.DeleteCMSConnectionParams{TenantID: tenantID, ID: id})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotFound
	}
	s.tokens.Drop(id)
	return nil
}

// Connectors returns the tenant's installed content connectors.
func (s *Service) Connectors(ctx context.Context, tenantID int64) ([]extension.Installed, error) {
	all, err := s.ext.List(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]extension.Installed, 0, len(all))
	for _, e := range all {
		if extension.IsConnector(e.Manifest) {
			out = append(out, e)
		}
	}
	return out, nil
}

func (s *Service) connectorExtension(ctx context.Context, tenantID int64, extID string) (extension.Installed, error) {
	inst, err := s.ext.Get(ctx, tenantID, extID)
	if errors.Is(err, extension.ErrNotInstalled) {
		return extension.Installed{}, inputErr("ext_id", "This integration is not added")
	}
	if err != nil {
		return extension.Installed{}, err
	}
	if !extension.IsConnector(inst.Manifest) {
		return extension.Installed{}, inputErr("ext_id", "This integration is not a content connector")
	}
	return inst, nil
}

// check validates everything but the token. A signed-in connection gets its
// address from the sign-in and has no client id field to fill.
func (s *Service) check(ctx context.Context, tenantID int64, inst extension.Installed, in ConnectionInput, signedIn bool) (checked, error) {
	v := checked{name: strings.TrimSpace(in.Name), baseURL: strings.TrimSpace(in.BaseURL), interval: in.SyncIntervalMinutes}
	if v.name == "" || len(v.name) > maxNameLen {
		return v, inputErr("name", fmt.Sprintf("The name must be 1 to %d characters", maxNameLen))
	}
	m := inst.Manifest
	if signedIn {
		m, v.baseURL = withoutClientIDField(m), ""
	}
	if v.baseURL == "" && !signedIn && needsBaseURL(m) {
		return v, inputErr("base_url", "Enter the address.")
	}
	if v.baseURL != "" {
		if !extension.HasSetting(inst.Manifest, extsdk.SettingBaseURL) {
			return v, inputErr("base_url", "This connector has no endpoint setting")
		}
		if u, err := url.Parse(v.baseURL); err != nil || u.Scheme != "https" || u.Host == "" {
			return v, inputErr("base_url", "The endpoint must be an https address")
		}
	}
	config, err := extension.ResolveConfig(m, in.Config)
	var ce *extension.ConfigError
	if errors.As(err, &ce) {
		return v, inputErr("config."+ce.Field, ce.Msg)
	}
	if err != nil {
		return v, err
	}
	v.config = config
	if in.TemplateID == 0 {
		return v, inputErr("template_id", "Pick the project template new projects are created from")
	}
	if _, err := s.q.GetTemplate(ctx, db.GetTemplateParams{ID: in.TemplateID, TenantID: tenantID}); errors.Is(err, pgx.ErrNoRows) {
		return v, inputErr("template_id", "Template not found")
	} else if err != nil {
		return v, fmt.Errorf("get template: %w", err)
	}
	v.template = in.TemplateID
	if v.source = langcode.Normalize(in.SourceLanguage); v.source == "" {
		return v, inputErr("source_language", "The source language is required")
	}
	for _, t := range langcode.NormalizeAll(in.TargetLanguages) {
		if t != "" && t != v.source && !slices.Contains(v.targets, t) {
			v.targets = append(v.targets, t)
		}
	}
	if len(v.targets) == 0 {
		return v, inputErr("target_languages", "Pick at least one target language other than the source")
	}
	if v.interval != 0 && (v.interval < minIntervalMins || v.interval > maxIntervalMins) {
		return v, inputErr("sync_interval_minutes",
			fmt.Sprintf("Sync every %d minutes to 7 days, or only on request", minIntervalMins))
	}
	return v, nil
}

// checkKey asks the connector whether the token reaches the configured
// place. A refusal is the admin's to fix.
func (s *Service) checkKey(ctx context.Context, tenantID int64, inst extension.Installed, sec extension.Secrets, v checked) error {
	return s.checkConnection(ctx, tenantID, inst, sec, nil, v)
}

// checkKeyWith is checkKey for a signed-in connection's access tokens.
func (s *Service) checkKeyWith(ctx context.Context, tenantID int64, inst extension.Installed, tokens extension.TokenSource, v checked) error {
	return s.checkConnection(ctx, tenantID, inst, extension.Secrets{}, tokens, v)
}

func (s *Service) checkConnection(ctx context.Context, tenantID int64, inst extension.Installed, sec extension.Secrets, tokens extension.TokenSource, v checked) error {
	c, err := s.ext.Connector(ctx, tenantID, extension.ConnectorParams{
		ExtID: inst.Row.ExtID, Secrets: sec, BaseURL: v.baseURL, SourceLang: v.source, Config: v.config, Tokens: tokens,
	})
	if err != nil {
		return err
	}
	return keyRefusal(c.Name(), inst.Manifest.Config, v.baseURL, c.CheckKey(ctx))
}

// tokenNoun is what the connector calls its token field, in lowercase:
// "consumer secret", or "access token" when its manifest gives no label.
func tokenNoun(m extsdk.Manifest) string {
	for _, st := range m.Settings {
		if st.Key == extsdk.SettingToken && st.Label != "" {
			return strings.ToLower(st.Label)
		}
	}
	return "access token"
}

// withoutClientIDField drops manifest auth's client id field from the config
// fields: a signed-in connection uses the operator's client id.
func withoutClientIDField(m extsdk.Manifest) extsdk.Manifest {
	if m.Auth == nil {
		return m
	}
	fields := make([]extsdk.ConfigField, 0, len(m.Config))
	for _, f := range m.Config {
		if f.Key != m.Auth.ClientIDField {
			fields = append(fields, f)
		}
	}
	m.Config = fields
	return m
}

// needsBaseURL reports whether a connection must set the address: the
// connector reaches no host but the one the user sets (and its sign-in's),
// and has no default.
func needsBaseURL(m extsdk.Manifest) bool {
	if !extension.HasSetting(m, extsdk.SettingBaseURL) || extension.DefaultBaseURL(m) != "" || len(m.AllowedHosts) == 0 {
		return false
	}
	for _, h := range m.AllowedHosts {
		if h != extension.BaseURLHost && !extension.IsSignInHost(m, h) {
			return false
		}
	}
	return true
}

// keyRefusal is a failed key check as a form error, when the admin can act
// on it: the connector refused, or Store access stopped. Nothing answering
// at the address the admin set, or no token server there, belongs to the
// address. A connector's
// message that starts with one of its config field labels ("Files: …",
// "Files, line 2: …") belongs to that field; any other to the token. A
// stopped Store belongs to no field: the token is not at fault.
func keyRefusal(name string, fields []extsdk.ConfigField, baseURL string, err error) error {
	var ce *extension.CallError
	if errors.As(err, &ce) {
		if ce.VendorUnreachable && baseURL != "" {
			return inputErr("base_url", "Nothing answered at this address. Check it.")
		}
		if ce.WrongAddress {
			return inputErr("base_url", "This address answered, but not as expected. Check it.")
		}
		if key, rest, ok := fieldRefusal(fields, ce.Msg); ok {
			return inputErr("config."+key, sentence(rest))
		}
		return inputErr("token", connectorSays(name, ce.Msg))
	}
	if msg, ok := extension.Refusal(err); ok {
		return inputErr("", msg)
	}
	return err
}

func (s *Service) encrypt(token string) (string, error) {
	if s.enc == nil {
		return "", extension.ErrNotConfigured
	}
	return s.enc.Encrypt(token)
}

func (s *Service) decrypt(c db.CmsConnection) (string, error) {
	if s.enc == nil {
		return "", extension.ErrNotConfigured
	}
	token, err := s.enc.Decrypt(c.TokenEncrypted)
	if err != nil {
		return "", inputErr("token", "The saved access token cannot be read. Enter it again.")
	}
	return token, nil
}

// licenseKey resolves the license key to save: in nil keeps cur's (none on
// create), "" clears it, anything else replaces it. It returns the plain key
// for the check and the ciphertext to store (nil: none).
func (s *Service) licenseKey(inst extension.Installed, in *string, cur *db.CmsConnection) (string, *string, error) {
	if in == nil {
		if cur == nil || cur.LicenseKeyEncrypted == nil {
			return "", nil, nil
		}
		plain, err := s.decryptLicense(*cur)
		return plain, cur.LicenseKeyEncrypted, err
	}
	plain := strings.TrimSpace(*in)
	if plain == "" {
		return "", nil, nil
	}
	if !extension.HasSetting(inst.Manifest, extsdk.SettingLicenseKey) {
		return "", nil, inputErr("license_key", "This connector does not ask for a license key")
	}
	enc, err := s.encrypt(plain)
	if err != nil {
		return "", nil, err
	}
	return plain, &enc, nil
}

// decryptLicense returns the connection's license key, "" when none is saved.
func (s *Service) decryptLicense(c db.CmsConnection) (string, error) {
	if c.LicenseKeyEncrypted == nil {
		return "", nil
	}
	if s.enc == nil {
		return "", extension.ErrNotConfigured
	}
	plain, err := s.enc.Decrypt(*c.LicenseKeyEncrypted)
	if err != nil {
		return "", inputErr("license_key", "The saved license key cannot be read. Enter it again.")
	}
	return plain, nil
}

func nextSync(interval int32) pgtype.Timestamptz {
	if interval == 0 {
		return pgtype.Timestamptz{}
	}
	return pgtype.Timestamptz{Time: time.Now().Add(time.Duration(interval) * time.Minute), Valid: true}
}

func last4(token string) string {
	if len(token) <= 4 {
		return ""
	}
	return token[len(token)-4:]
}

// fieldRefusal finds the config field a connector's message starts with:
// its label, then ": " or ", ". rest is the message after it.
func fieldRefusal(fields []extsdk.ConfigField, msg string) (key, rest string, ok bool) {
	for _, f := range fields {
		for _, sep := range []string{": ", ", "} {
			if f.Label != "" && strings.HasPrefix(msg, f.Label+sep) {
				return f.Key, strings.TrimPrefix(msg, f.Label+sep), true
			}
		}
	}
	return "", "", false
}
