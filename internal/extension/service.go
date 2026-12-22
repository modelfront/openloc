package extension

import (
	"bytes"
	"context"
	"crypto/ed25519"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension/extkey"
	"openloc/internal/llmdebug"
	"openloc/internal/ptr"
	"openloc/internal/secrets"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// Store is the object storage holding uploaded zips.
type Store interface {
	Put(ctx context.Context, key string, body io.Reader) error
	Download(ctx context.Context, key string) (io.ReadCloser, error)
}

// ErrNotInstalled means the tenant has no live extension with that id.
var ErrNotInstalled = errors.New("integration not installed")

// ErrNoIcon means an integration from a zip has no icon.
var ErrNoIcon = errors.New("integration has no icon")

// ErrCannotReview means the extension has neither the qe nor the ape
// capability.
var ErrCannotReview = errors.New("integration cannot review translations")

// ErrNotConfigured means the server has no secrets key, so no extension key
// can be read.
var ErrNotConfigured = errors.New("integrations are not configured on this server")

// ErrModuleDamaged means the stored module does not match the digest recorded
// at upload.
var ErrModuleDamaged = errors.New("stored integration module does not match its digest")

// ErrKeyUnreadable means a saved key cannot be decrypted, usually because
// the server's secrets key changed. The key has to be entered again.
var ErrKeyUnreadable = errors.New("integration key cannot be decrypted")

// InvalidPackageError is a zip, manifest or upload field the admin must fix.
// Its message is safe to show. Field names the upload form's field; empty is
// the zip itself.
type InvalidPackageError struct{ Field, Msg string }

func (e *InvalidPackageError) Error() string { return e.Msg }

// FormField is the upload form's field the error belongs to.
func (e *InvalidPackageError) FormField() string {
	if e.Field == "" {
		return "file"
	}
	return e.Field
}

// Installed is a live extension with its decoded manifest.
type Installed struct {
	Row      db.Extension
	Manifest extsdk.Manifest
	// Server marks a pre-installed integration (ServerInstalled).
	Server bool
	// Store: the zip carries the Store's signature and no pre-installed
	// mark, so it runs only while the server's Store access holds
	// (StoreGate). Whatever its trust level shows: a zip of an old level
	// reads as Custom and still counts.
	Store bool
}

// Provider is the AI vendor provider string of the extension.
func (i Installed) Provider() string { return Provider(i.Row.ExtID) }

// Name is the name people see (Details).
func (i Installed) Name() string { return i.Row.Name }

// Editable: an owner or admin may change its details here. One from the
// Store, or pre-installed, has the Store's.
func (i Installed) Editable() bool { return !i.Server && !i.Row.StoreSigned }

// Service installs, lists and runs a tenant's extensions.
type Service struct {
	q       db.Querier
	store   Store
	enc     *secrets.Encryptor
	rt      *Runtime
	trusted map[string]ed25519.PublicKey
}

// NewService wires the extension service.
func NewService(q db.Querier, store Store, enc *secrets.Encryptor, rt *Runtime) *Service {
	return &Service{q: q, store: store, enc: enc, rt: rt}
}

// Install validates a zip, checks its signature against the tenant's policy,
// stores it and records the extension. A zip with an id that is already
// installed replaces it; keys and engines keep working. When the installed
// one is signed, the new zip must carry the same developer key. given are
// the details a person gives with a hand upload; empty fields fall back as
// resolveDetails says, and a name must come from somewhere. A zip the Store
// signed for this organization ignores them: the Store's listing names it.
func (s *Service) Install(ctx context.Context, tenantID int64, userID *int64, zip []byte, given Details) (Installed, error) {
	given, err := checkDetails(given)
	if err != nil {
		return Installed{}, err
	}
	return s.install(ctx, tenantID, userID, zip, given, false)
}

// InstallListed installs the zip of app from the Store, named and described
// as its catalog entry says (CatalogDetails).
func (s *Service) InstallListed(ctx context.Context, tenantID int64, userID *int64, zip []byte, app storeapi.CatalogApp) (Installed, error) {
	return s.install(ctx, tenantID, userID, zip, CatalogDetails(app), true)
}

func (s *Service) install(ctx context.Context, tenantID int64, userID *int64, zip []byte, given Details, fromCatalog bool) (Installed, error) {
	pkg, trust, err := s.check(ctx, tenantID, zip)
	if err != nil {
		return Installed{}, err
	}
	if fromStore(trust) && !fromCatalog {
		given = Details{}
	}
	listing := listingOf(ctx, pkg.Manifest.ID, trust)
	saved, err := s.savedDetails(ctx, tenantID, pkg.Manifest.ID)
	if err != nil {
		return Installed{}, err
	}
	details := resolveDetails(given, listing, saved, pkg.Manifest, pkg.Icon)
	if details.Name == "" {
		return Installed{}, &InvalidPackageError{Field: "name", Msg: errNameNeeded}
	}
	key := extkey.TenantZip(tenantID, pkg.Manifest.ID, pkg.SHA256)
	if err := s.store.Put(ctx, key, bytes.NewReader(zip)); err != nil {
		return Installed{}, fmt.Errorf("store integration: %w", err)
	}
	manifest, err := json.Marshal(pkg.Manifest)
	if err != nil {
		return Installed{}, fmt.Errorf("encode manifest: %w", err)
	}
	row, err := s.q.UpsertExtension(ctx, db.UpsertExtensionParams{
		TenantID: tenantID, ExtID: pkg.Manifest.ID, Name: details.Name, Description: details.Description,
		Version: pkg.Manifest.Version, ApiVersion: int32(pkg.Manifest.APIVersion), Capabilities: pkg.Manifest.Capabilities,
		Manifest: manifest, StorageKey: key, Sha256: pkg.SHA256, CreatedBy: userID, Icon: details.Icon,
		Tier: trust.Tier, DeveloperKey: ptr.NilIfZero(trust.DeveloperKey),
		StoreSigned: fromStore(trust),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return Installed{}, &InvalidPackageError{Msg: errKeyChanged}
	}
	if err != nil {
		return Installed{}, fmt.Errorf("save integration: %w", err)
	}
	return Installed{Row: row, Manifest: pkg.Manifest, Store: storeSigned(row)}, nil
}

// fromStore: the Store signed the zip for organizations (not one this
// server pre-installs), so its listing names it.
func fromStore(trust extsign.Result) bool { return trust.Marketplace && !trust.Preinstalled }

// check reads a zip and checks it as an organization's install does: the
// manifest, the id, the signature and the tenant's policy.
func (s *Service) check(ctx context.Context, tenantID int64, zip []byte) (Package, extsign.Result, error) {
	pkg, err := ReadPackage(zip)
	if err != nil {
		return pkg, extsign.Result{}, &InvalidPackageError{Msg: err.Error()}
	}
	if DeploymentAddress(pkg.Manifest) {
		return pkg, extsign.Result{}, &InvalidPackageError{Msg: "only a pre-installed integration may use an address the server's deployment sets"}
	}
	if ReservedID(pkg.Manifest.ID) {
		return pkg, extsign.Result{}, &InvalidPackageError{Msg: fmt.Sprintf("id %q is reserved; choose another id", pkg.Manifest.ID)}
	}
	if taken, err := s.serverIDTaken(ctx, pkg.Manifest.ID); err != nil {
		return pkg, extsign.Result{}, err
	} else if taken {
		return pkg, extsign.Result{}, &InvalidPackageError{Msg: fmt.Sprintf("id %q is taken by an integration this server installs for every organization; choose another id", pkg.Manifest.ID)}
	}
	trust, err := s.trust(ctx, tenantID, pkg)
	return pkg, trust, err
}

// List returns the tenant's live extensions.
func (s *Service) List(ctx context.Context, tenantID int64) ([]Installed, error) {
	return listOwn(ctx, s.q, tenantID)
}

func listOwn(ctx context.Context, q db.Querier, tenantID int64) ([]Installed, error) {
	rows, err := q.ListExtensions(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	out := make([]Installed, 0, len(rows))
	for _, r := range rows {
		inst, err := decode(r)
		if err != nil {
			return nil, err
		}
		out = append(out, inst)
	}
	return out, nil
}

// Get returns one live extension, or ErrNotInstalled.
func (s *Service) Get(ctx context.Context, tenantID int64, extID string) (Installed, error) {
	row, err := s.q.GetExtension(ctx, db.GetExtensionParams{TenantID: tenantID, ExtID: extID})
	if errors.Is(err, pgx.ErrNoRows) {
		return Installed{}, ErrNotInstalled
	}
	if err != nil {
		return Installed{}, err
	}
	return decode(row)
}

// IconSource is where an integration's icon comes from. An integration the
// Store signed (pre-installed, or added from the Store) has its icon on the
// Store, at its Version: the Store is the one source of the logos it lists.
// One that is not installed has only the Store's icon of its newest version
// (no Version, no PNG). Any other has only the PNG in its zip.
type IconSource struct {
	Store   bool
	Version string
	PNG     []byte
}

// Icon says where the icon of the tenant's extension or of the pre-installed
// integration with that id is, or ErrNoIcon when one from a zip has none.
func (s *Service) Icon(ctx context.Context, tenantID int64, extID string) (IconSource, error) {
	row, err := s.q.GetExtensionIcon(ctx, db.GetExtensionIconParams{TenantID: tenantID, ExtID: extID})
	if err == nil {
		src := IconSource{Store: row.StoreSigned, Version: row.Version, PNG: row.Icon}
		if !src.Store && len(src.PNG) == 0 {
			return IconSource{}, ErrNoIcon
		}
		return src, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return IconSource{}, err
	}
	server, err := s.serverRow(ctx, extID)
	if err != nil {
		return IconSource{}, err
	}
	if server == nil {
		return IconSource{Store: true}, nil
	}
	return IconSource{Store: true, Version: server.Version, PNG: server.Icon}, nil
}

// GetByProvider returns the extension behind an "ext:" provider.
func (s *Service) GetByProvider(ctx context.Context, tenantID int64, provider string) (Installed, error) {
	id, ok := IDFromProvider(provider)
	if !ok {
		return Installed{}, ErrNotInstalled
	}
	return s.Get(ctx, tenantID, id)
}

// Delete soft-deletes an extension and deletes its keys and endpoints.
// Engines that used them read as having no key.
func (s *Service) Delete(ctx context.Context, tenantID int64, extID string) error {
	n, err := s.q.RemoveExtension(ctx, db.RemoveExtensionParams{TenantID: tenantID, ExtID: extID})
	if err != nil {
		return err
	}
	if n == 0 {
		return ErrNotInstalled
	}
	return nil
}

func decode(row db.Extension) (Installed, error) {
	var m extsdk.Manifest
	if err := json.Unmarshal(row.Manifest, &m); err != nil {
		return Installed{}, fmt.Errorf("decode manifest of integration %d: %w", row.ID, err)
	}
	row.Tier = TierOf(row.Tier)
	return Installed{Row: row, Manifest: m, Store: storeSigned(row)}, nil
}

// Secrets are the values the host fills in for an extension's placeholders.
// They reach the host's http_request only, never the module.
type Secrets struct {
	// Token fills {{secret.token}}.
	Token string
	// LicenseKey fills {{secret.license_key}}; "" when none is saved.
	LicenseKey string
}

func (sec Secrets) trimmed() Secrets {
	return Secrets{Token: strings.TrimSpace(sec.Token), LicenseKey: strings.TrimSpace(sec.LicenseKey)}
}

// CheckKey runs the extension's check_key with a key that is not saved yet.
// Extensions without check_key accept any non-empty key.
func (s *Service) CheckKey(ctx context.Context, tenantID int64, provider string, sec Secrets, baseURL string) error {
	inst, err := s.GetByProvider(ctx, tenantID, provider)
	if err != nil {
		return err
	}
	baseURL = s.baseURL(inst, baseURL)
	sec = sec.trimmed()
	err = s.rt.Invoke(ctx, s.call(inst, extsdk.FuncCheckKey, sec, baseURL,
		extsdk.CheckKeyRequest{Context: keyContext(inst, sec, baseURL)}), nil)
	if errors.Is(err, ErrNoFunction) {
		return nil
	}
	return err
}

// BatchPredictor scores batches with one extension and one key. Implemented
// by *Predictor; the pipeline depends on this so tests can fake it.
type BatchPredictor interface {
	// Name is the extension's display name; Provider its "ext:" vendor.
	Name() string
	Provider() string
	BatchSize() int
	APE() bool
	// KeyCiphertext is the stored key as loaded, so a caller can record what
	// the vendor said about that key and not a newer one.
	KeyCiphertext() string
	Predict(ctx context.Context, sourceLang, targetLang string, meta extsdk.PredictMeta, rows []extsdk.PredictRow) (extsdk.PredictResponse, error)
}

// Predictor is one extension bound to one key, ready to score batches.
type Predictor struct {
	svc     *Service
	inst    Installed
	secrets Secrets
	baseURL string
	keyEnc  string
}

// Name is the extension's display name.
func (p *Predictor) Name() string { return p.inst.Name() }

// Provider is the extension's AI vendor provider.
func (p *Predictor) Provider() string { return p.inst.Provider() }

// BatchSize is the most rows Predict accepts.
func (p *Predictor) BatchSize() int { return p.inst.Manifest.Limits.BatchSize }

// APE reports whether the extension may post-edit.
func (p *Predictor) APE() bool { return HasCapability(p.inst.Manifest, extsdk.CapabilityAPE) }

// KeyCiphertext is the predictor's stored key, encrypted, as loaded.
func (p *Predictor) KeyCiphertext() string { return p.keyEnc }

// Predict scores one batch.
func (p *Predictor) Predict(ctx context.Context, sourceLang, targetLang string, meta extsdk.PredictMeta, rows []extsdk.PredictRow) (extsdk.PredictResponse, error) {
	var out extsdk.PredictResponse
	if len(rows) > p.BatchSize() {
		return out, fmt.Errorf("batch of %d rows exceeds the integration's limit of %d", len(rows), p.BatchSize())
	}
	err := p.svc.rt.Invoke(ctx, p.svc.call(p.inst, extsdk.FuncPredict, p.secrets, p.baseURL, extsdk.PredictRequest{
		Context: callContext(sourceLang, targetLang, p.baseURL), Meta: meta, Rows: rows,
	}), &out)
	return out, err
}

// PredictorForToken resolves the extension behind a saved key. The key must
// belong to the tenant and to an installed extension with the qe capability.
func (s *Service) PredictorForToken(ctx context.Context, tenantID, tokenID int64) (BatchPredictor, error) {
	tok, err := s.q.GetEngineVendorToken(ctx, db.GetEngineVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		return nil, fmt.Errorf("get key %d: %w", tokenID, err)
	}
	inst, err := s.GetByProvider(ctx, tenantID, tok.Provider)
	if err != nil {
		return nil, err
	}
	if !HasCapability(inst.Manifest, extsdk.CapabilityQE) && !HasCapability(inst.Manifest, extsdk.CapabilityAPE) {
		return nil, fmt.Errorf("integration %s: %w", inst.Row.ExtID, ErrCannotReview)
	}
	if s.enc == nil {
		return nil, ErrNotConfigured
	}
	token, err := s.enc.Decrypt(tok.ApiKeyEncrypted)
	if err != nil {
		return nil, fmt.Errorf("decrypt key %d: %w (%v)", tokenID, ErrKeyUnreadable, err)
	}
	sec := Secrets{Token: token}
	if tok.LicenseKeyEncrypted != nil {
		if sec.LicenseKey, err = s.enc.Decrypt(*tok.LicenseKeyEncrypted); err != nil {
			return nil, fmt.Errorf("decrypt license key of key %d: %w (%v)", tokenID, ErrKeyUnreadable, err)
		}
	}
	return &Predictor{svc: s, inst: inst, secrets: sec.trimmed(), baseURL: s.baseURL(inst, tok.BaseUrl), keyEnc: tok.ApiKeyEncrypted}, nil
}

// baseURL is the connection's URL, or the manifest default.
func (s *Service) baseURL(inst Installed, connURL string) string {
	if strings.TrimSpace(connURL) != "" {
		return strings.TrimSpace(connURL)
	}
	return DefaultBaseURL(inst.Manifest)
}

func (s *Service) call(inst Installed, fn string, sec Secrets, baseURL string, input any) Call {
	c := Call{
		TenantID: inst.Row.TenantID, Store: inst.Store, Custom: inst.Custom(),
		Manifest: inst.Manifest, SHA256: inst.Row.Sha256, Function: fn,
		Token: sec.Token, LicenseKey: sec.LicenseKey, BaseURL: baseURL, Input: input,
		Deployment: inst.Server && DeploymentAddress(inst.Manifest),
		Wasm:       func(ctx context.Context) ([]byte, error) { return s.loadWasm(ctx, inst) },
	}
	// A pre-installed integration logs under its plain provider id, not
	// ext:<id>.
	if inst.Server {
		c.Log = llmdebug.Entry{Kind: llmdebug.KindExtension, Provider: inst.Row.ExtID}
	}
	return c
}

// keyHint is the context's key_hint for inst: the key's last 4 characters,
// for a pre-installed integration only, so no part of a key reaches another
// developer's code.
func keyHint(inst Installed, sec Secrets) string {
	if !inst.Server {
		return ""
	}
	r := []rune(sec.Token)
	if len(r) <= 4 {
		return ""
	}
	return string(r[len(r)-4:])
}

// loadWasm downloads the zip and returns its verified module.
func (s *Service) loadWasm(ctx context.Context, inst Installed) ([]byte, error) {
	data, err := s.readZip(ctx, inst.Row.StorageKey)
	if err != nil {
		return nil, fmt.Errorf("integration %s: %w", inst.Row.ExtID, err)
	}
	pkg, err := ReadPackage(data)
	if err != nil {
		return nil, fmt.Errorf("integration %s: %w", inst.Row.ExtID, err)
	}
	if pkg.SHA256 != inst.Row.Sha256 {
		return nil, fmt.Errorf("integration %s: %w", inst.Row.ExtID, ErrModuleDamaged)
	}
	return pkg.Wasm, nil
}

// readZip reads a stored integration zip.
func (s *Service) readZip(ctx context.Context, key string) ([]byte, error) {
	rc, err := s.store.Download(ctx, key)
	if err != nil {
		return nil, fmt.Errorf("download: %w", err)
	}
	defer rc.Close()
	data, err := io.ReadAll(io.LimitReader(rc, MaxZipBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read: %w", err)
	}
	return data, nil
}

// keyContext is the context of a call that only tests a key (check_key,
// languages, models): no languages, and the key hint a translation gets.
func keyContext(inst Installed, sec Secrets, baseURL string) extsdk.Context {
	c := callContext("", "", baseURL)
	c.KeyHint = keyHint(inst, sec)
	return c
}

func callContext(sl, tl, baseURL string) extsdk.Context {
	c := extsdk.Context{SourceLang: sl, TargetLang: tl}
	if baseURL != "" {
		c.Settings = map[string]string{extsdk.SettingBaseURL: baseURL}
	}
	return c
}

// storeSigned reads the Store mark. A mark decided for another zip, or not
// at all, runs as custom until MarkStoreSigned decides it.
func storeSigned(row db.Extension) bool {
	return row.StoreSigned && row.StoreSignedSha256 != nil && *row.StoreSignedSha256 == row.Sha256
}
