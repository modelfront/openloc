// Package ai is the HTTP handler for the AI vendor registry.
// Tenants connect OpenAI / Claude / installed extensions by adding one or more named API
// tokens; each token's key is verified with a live connection test, then stored
// encrypted at rest (AES-256-GCM via internal/secrets).
//
// Hard rule: API keys and license keys are NEVER returned to the client. The
// list endpoint emits only token metadata (id, name, connection_id, base_url,
// key_last4, purpose, has_license_key, created_at, and rejected_at /
// rejected_reason when the vendor refused the key). Write endpoints are
// owner/admin-only (wired in api.go).
package ai

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"
	"github.com/jackc/pgx/v5/pgtype"

	"openloc/internal/aiusage"
	"openloc/internal/auth"
	"openloc/internal/database"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/errtrack"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/secrets"
	"openloc/internal/sliceutil"
	"openloc/pkg/extsdk"
)

type Handler struct {
	queries db.Querier
	pool    database.TxBeginner
	enc     *secrets.Encryptor
	tester  ConnectionTester
	catalog *Catalog
	ext     Extensions       // nil = no extensions
	limits  *aiusage.Limiter // nil = no cached key limits to forget
	// checkAssistant asks a new assistant key for an answer; nil = the
	// assistant is off on this server.
	checkAssistant func(ctx context.Context, k AssistantKey) error
	// engineKeyAdded runs after an engine key, or the deployments it runs,
	// are saved; nil = nothing does.
	engineKeyAdded func(ctx context.Context, tenantID int64) error
}

// AssistantKey is an assistant key that is not saved yet, with the connection
// it goes on.
type AssistantKey struct {
	TenantID     int64
	Provider     string
	APIKey       string
	BaseURL      string
	ConnectionID int64
}

// WithAssistantCheck makes check the last step of a new assistant key's live
// check. Returns h.
func (h *Handler) WithAssistantCheck(check func(ctx context.Context, k AssistantKey) error) *Handler {
	h.checkAssistant = check
	return h
}

// WithEngineKeyAdded runs f after an engine key, or the deployments it runs,
// are saved. Returns h.
func (h *Handler) WithEngineKeyAdded(f func(ctx context.Context, tenantID int64) error) *Handler {
	h.engineKeyAdded = f
	return h
}

// runEngineKeyAdded runs the hook on a context that outlives the request. What
// was saved stays saved when it fails.
func (h *Handler) runEngineKeyAdded(ctx context.Context, tenantID int64, provider string) {
	if h.engineKeyAdded == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), engineKeyAddedTimeout)
	defer cancel()
	if err := h.engineKeyAdded(ctx, tenantID); err != nil {
		logging.Warn(ctx, err, "AI translation not set up on the new key yet", "ai-engine-key-added-failed", logging.Provider(provider))
	}
}

// engineKeyAddedTimeout covers asking the vendor for its models.
const engineKeyAddedTimeout = 10 * time.Second

func NewHandler(q db.Querier, pool database.TxBeginner, enc *secrets.Encryptor, tester ConnectionTester, catalog *Catalog) *Handler {
	return &Handler{queries: q, pool: pool, enc: enc, tester: tester, catalog: catalog}
}

// vendorStatus is the ONLY shape returned to the client — no secrets, ever. A
// vendor is "connected" when it has an engine key (hasEngineKey). Models is the vendor's
// selectable catalog (empty for an extension); each entry carries its own tunable
// parameters, because those differ per model within a vendor
type vendorStatus struct {
	Provider string `json:"provider"`
	// DisplayName is the vendor name users see.
	DisplayName string `json:"display_name"`
	// Extension is set for a vendor backed by an installed extension.
	Extension *extensionInfo `json:"extension,omitempty"`
	// Settings are the fields of the vendor's key and endpoint forms, from
	// its integration's manifest; empty when the integration is not
	// installed.
	Settings  []extsdk.Setting `json:"settings"`
	Connected bool             `json:"connected"`
	Tokens    []tokenStatus    `json:"tokens"`
	// Connections this vendor can be reached through. Sent
	// alongside the tokens so the settings page renders both lists from one GET
	// and a token's endpoint is resolvable client-side.
	Connections []connectionStatus `json:"connections"`
	Models      []Model            `json:"models"`
	// Why the model list is empty, when it is empty because a fetch failed.
	// Client-safe: it never quotes the provider's response.
	// Empty means "nothing failed" — including the honest case of a key that can
	// reach no models at all.
	ModelsError string `json:"models_error,omitempty"`
}

type tokenStatus struct {
	ID   int64  `json:"id"`
	Name string `json:"name"`
	// The endpoint lives on the token's CONNECTION.
	// Echoed here read-only so a token row can show where it points without a
	// second lookup; writes go through the connection.
	ConnectionID int64  `json:"connection_id"`
	BaseURL      string `json:"base_url,omitempty"`
	KeyLast4     string `json:"key_last4"`
	// Purpose: "engine" (runs engines) or "assistant" (serves the built-in
	// chat). Set on create, never changed.
	Purpose string `json:"purpose"`
	// HasLicenseKey: an extension's license key is saved on this token. The
	// key itself is write-only.
	HasLicenseKey bool   `json:"has_license_key"`
	CreatedAt     string `json:"created_at"`
	// RejectedAt is when the vendor last refused this key (401/403); absent
	// while the key works. RejectedReason is client-safe: it never quotes the
	// vendor's response.
	RejectedAt     string `json:"rejected_at,omitempty"`
	RejectedReason string `json:"rejected_reason,omitempty"`
}

// rejectedAt formats a key's rejection time, "" when it has none.
func rejectedAt(t pgtype.Timestamptz) string {
	if !t.Valid {
		return ""
	}
	return t.Time.Format(time.RFC3339)
}

// keyHint returns the last 4 characters of an API key — a non-secret hint shown
// in the edit UI so a user can tell which stored key is which. Short keys yield
// whatever they have (still only a fragment for anything real).
func keyHint(apiKey string) string {
	r := []rune(apiKey)
	if len(r) <= 4 {
		return string(r)
	}
	return string(r[len(r)-4:])
}

// maskKey shows the first and last 4 characters and the length: enough to tell
// which key was pasted, never enough to use it. A key under 16 characters shows
// only its length, so at least half of any key stays hidden.
func maskKey(apiKey string) string {
	r := []rune(apiKey)
	if len(r) < 16 {
		return fmt.Sprintf("(%d chars)", len(r))
	}
	return fmt.Sprintf("%s…%s (%d chars)", string(r[:4]), string(r[len(r)-4:]), len(r))
}

// HandleList returns every known vendor with its tokens for the caller's tenant.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	// Models first: a fetch records what the vendor said about each key it
	// tried, and the tokens read below must carry that.
	var open []string
	for _, p := range KnownProviders {
		if providerOpen(r.Context(), p) {
			open = append(open, p)
		}
	}
	// The connections' deployment models come from the Azure integration:
	// read them while the vendors' lists are fetched.
	var (
		conns    []connectionStatus
		connsErr error
	)
	connsDone := make(chan struct{})
	go func() {
		defer errtrack.Monitor(r.Context(), "ai", "vendor-list-fanout")
		defer close(connsDone)
		conns, connsErr = h.connectionStatuses(r.Context(), tenantID)
	}()
	catalogs := h.catalogViews(r.Context(), tenantID, open)
	<-connsDone
	tokens, err := h.queries.ListVendorTokens(r.Context(), tenantID)
	if err != nil {
		httputil.ServerError(w, "list", "ai vendors")
		return
	}
	byProvider := make(map[string][]tokenStatus)
	for _, t := range tokens {
		// NOTE: tokenStatus is built here and in the create/update handlers
		// below. A field added to only some of them half-lands silently, so
		// keep all three in step.
		byProvider[t.Provider] = append(byProvider[t.Provider], tokenStatus{
			ID: t.ID, Name: t.Name, ConnectionID: t.ConnectionID, BaseURL: t.BaseUrl,
			KeyLast4: t.KeyLast4, Purpose: t.Purpose, HasLicenseKey: t.HasLicenseKey,
			CreatedAt:  t.CreatedAt.Time.Format(time.RFC3339),
			RejectedAt: rejectedAt(t.RejectedAt), RejectedReason: t.RejectedReason,
		})
	}
	if connsErr != nil {
		logging.Error(r.Context(), connsErr, "list AI connections", "ai-connections-list-failed")
		httputil.ServerError(w, "list", "connections")
		return
	}
	connByProvider := make(map[string][]connectionStatus)
	for _, c := range conns {
		connByProvider[c.Provider] = append(connByProvider[c.Provider], c)
	}
	settings, err := h.serverSettings(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "Pre-installed integration settings failed", "ai-vendor-settings-failed")
		httputil.ServerError(w, "list", "integrations")
		return
	}
	out := make([]vendorStatus, 0, len(KnownProviders))
	for _, p := range KnownProviders {
		if !providerOpen(r.Context(), p) {
			continue
		}
		// Emit an empty slice, never nil — a JSON `null` would break the FE's
		// token iteration.
		toks := sliceutil.NonNil(byProvider[p])
		cs := sliceutil.NonNil(connByProvider[p])
		out = append(out, vendorStatus{
			Provider: p, DisplayName: DisplayName(p), Settings: sliceutil.NonNil(settings[p]),
			Connected: hasEngineKey(toks), Tokens: toks, Connections: cs,
			Models:      catalogs[p].models,
			ModelsError: catalogs[p].err,
		})
	}
	if _, vendor := auth.VendorOrgFromContext(r.Context()); h.ext != nil && !vendor {
		exts, err := h.ext.List(r.Context(), tenantID)
		if err != nil {
			httputil.ServerError(w, "list", "custom providers")
			return
		}
		var own []string
		for _, e := range exts {
			if extension.IsAIVendor(e.Manifest) && extension.HasCapability(e.Manifest, extsdk.CapabilityAI) {
				own = append(own, e.Provider())
			}
		}
		ownCatalogs := h.catalogViews(r.Context(), tenantID, own)
		stopped, read := "", false
		for _, e := range exts {
			if !extension.IsAIVendor(e.Manifest) {
				continue
			}
			info := extensionInfoOf(e)
			if e.Store {
				if !read {
					if stopped, err = h.ext.StoreRefusal(r.Context(), tenantID); err != nil {
						logging.Error(r.Context(), err, "store access read failed", "ai-vendor-store-access-failed")
						httputil.ServerError(w, "list", "custom providers")
						return
					}
					read = true
				}
				info.Stopped = stopped
			}
			p := e.Provider()
			toks := sliceutil.NonNil(byProvider[p])
			cs := sliceutil.NonNil(connByProvider[p])
			// An own language model lists its models like a pre-installed
			// one; a reviewer has none.
			models, modelsErr := []Model{}, ""
			if v, ok := ownCatalogs[p]; ok {
				models, modelsErr = sliceutil.NonNil(v.models), v.err
			}
			out = append(out, vendorStatus{
				Provider: p, DisplayName: e.Name(), Extension: info, Settings: sliceutil.NonNil(e.Manifest.Settings),
				Connected: hasEngineKey(toks), Tokens: toks, Connections: cs, Models: models, ModelsError: modelsErr,
			})
		}
	}
	httputil.Data(w, out)
}

// logKeyTestFailure logs a failed live key check with the key masked (maskKey),
// so support can tell which key was pasted without the log holding a usable
// key.
func logKeyTestFailure(ctx context.Context, err error, provider, apiKey, baseURL string, connID int64) {
	logging.Warn(ctx, err, "api key check failed", "ai-key-test-failed",
		logging.Provider(provider),
		logging.Debugf("api_key", maskKey(apiKey)),
		logging.Debugf("base_url", baseURL),
		logging.Debugf("connection_id", connID))
}

// keyCheckFailed logs a failed key check and answers 400 with the
// plain-language reason, tagged as the API key field's error unless the key
// is not at fault (keyCheckField).
func (h *Handler) keyCheckFailed(w http.ResponseWriter, r *http.Request, err error, provider, apiKey, baseURL string, connID int64) {
	logKeyTestFailure(r.Context(), err, provider, apiKey, baseURL, connID)
	reason := keyCheckReason(provider, err)
	if inst, ok, _ := h.installedExtension(r, provider); ok {
		reason = extensionKeyReason(inst.Name(), err)
	}
	httputil.FieldError(w, http.StatusBadRequest, keyCheckField(err), reason)
}

// keyCheckField is the field a failed key check belongs to: the API key,
// or none when the server refused to run the integration at all (Store
// access stopped, a newer SDK needed), which no other key fixes.
func keyCheckField(err error) string {
	if _, ok := extension.Refusal(err); ok {
		return ""
	}
	return "api_key"
}

// duplicateKeyName is the Name field's error when the vendor already has a key
// by that name.
func duplicateKeyName(name, vendorName string) string {
	return fmt.Sprintf("A key named %q already exists for %s. Choose another name.", name, vendorName)
}

// HandleCreateToken verifies + stores a new API token for a vendor. Owner/admin.
// Body: { name, api_key (required), base_url (optional) }. On a failed live test
// it returns 400; only on success is the (encrypted) key persisted.
func (h *Handler) HandleCreateToken(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	if !h.requireProvider(w, r, provider) {
		return
	}
	var req struct {
		Name   string `json:"name"`
		APIKey string `json:"api_key"`
		// Which connection this key authenticates. Required: a token has no
		// endpoint of its own.
		ConnectionID int64 `json:"connection_id"`
		// "engine" (the default) or "assistant", for a provider with an
		// Assistant integration.
		Purpose string `json:"purpose"`
		// Only for an extension whose manifest declares license_key.
		LicenseKey *string `json:"license_key"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "api_key is required")
		return
	}
	name := strings.TrimSpace(req.Name)
	apiKey := strings.TrimSpace(req.APIKey)
	if name == "" {
		name = DefaultTokenName
	}
	if apiKey == "" {
		httputil.BadRequest(w, "api_key is required")
		return
	}
	purpose := req.Purpose
	// A vendor org runs no engines: its keys serve the assistant.
	_, vendorOrg := auth.VendorOrgFromContext(r.Context())
	switch {
	case vendorOrg && purpose == PurposeEngine:
		httputil.FieldError(w, http.StatusBadRequest, "purpose", "A vendor organization’s keys serve the assistant only.")
		return
	case purpose == "" && vendorOrg:
		purpose = PurposeAssistant
	case purpose == "":
		purpose = PurposeEngine
	case purpose == PurposeAssistant && !HasAssistant(provider):
		httputil.FieldError(w, http.StatusBadRequest, "purpose", h.displayName(r, provider)+" has no assistant integration.")
		return
	case purpose != PurposeEngine && purpose != PurposeAssistant:
		httputil.FieldError(w, http.StatusBadRequest, "purpose", `purpose must be "engine" or "assistant"`)
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	conn, err := h.connectionFor(r, tenantID, req.ConnectionID, provider)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	license, licenseEnc, _, refusal, err := h.licenseKey(r, provider, req.LicenseKey, nil)
	if err != nil {
		logging.Error(r.Context(), err, "save license key", "ai-token-license-failed", logging.Provider(provider))
		httputil.ServerError(w, "save", "license key")
		return
	}
	if refusal != "" {
		httputil.FieldError(w, http.StatusBadRequest, "license_key", refusal)
		return
	}
	// Test against the CONNECTION's endpoint — the same URL the runtime will use.
	if err := h.testKey(r, provider, purpose, apiKey, license, conn); err != nil {
		h.keyCheckFailed(w, r, err, provider, apiKey, conn.BaseUrl, conn.ID)
		return
	}
	encrypted, err := h.enc.Encrypt(apiKey)
	if err != nil {
		httputil.ServerError(w, "encrypt", "api key")
		return
	}
	tok, err := h.queries.CreateVendorToken(r.Context(), db.CreateVendorTokenParams{
		VendorID: conn.VendorID, Name: name, ApiKeyEncrypted: encrypted, ConnectionID: conn.ID, KeyLast4: keyHint(apiKey),
		LicenseKeyEncrypted: licenseEnc, Purpose: purpose,
	})
	if err != nil {
		if httputil.IsUniqueViolation(err) {
			httputil.FieldError(w, http.StatusConflict, "name", duplicateKeyName(name, h.displayName(r, provider)))
			return
		}
		httputil.ServerError(w, "save", "token")
		return
	}
	h.catalog.Forget(tenantID, provider)
	if purpose == PurposeEngine {
		h.runEngineKeyAdded(r.Context(), tenantID, provider)
	}
	httputil.Created(w, tokenStatus{
		ID: tok.ID, Name: tok.Name, ConnectionID: tok.ConnectionID, BaseURL: conn.BaseUrl,
		KeyLast4: tok.KeyLast4, Purpose: tok.Purpose, HasLicenseKey: tok.LicenseKeyEncrypted != nil,
		CreatedAt: tok.CreatedAt.Time.Format(time.RFC3339),
	})
}

// HandleUpdateToken edits a token's name and connection, and optionally
// rotates the key or the license key. The app has no UI for it: a key is
// removed and added again there; API callers may still use it. Its purpose never changes.
// Body: { name, api_key (optional — blank keeps the stored key), connection_id,
// license_key (optional — absent keeps it, "" clears it) }.
func (h *Handler) HandleUpdateToken(w http.ResponseWriter, r *http.Request) {
	provider := chi.URLParam(r, "provider")
	if !h.requireProvider(w, r, provider) {
		return
	}
	tokenID, err := httputil.ParseID(r, "tokenID")
	if err != nil {
		httputil.BadRequest(w, "invalid token ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	cur, err := h.queries.GetVendorToken(r.Context(), db.GetVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		if httputil.DBError(w, err, "token") {
			return
		}
	}
	var req struct {
		Name   string `json:"name"`
		APIKey string `json:"api_key"`
		// Pointer, not value: an ABSENT connection_id keeps the token where it
		// is, while an explicit id moves it. An edit that doesn't resend the
		// field must not silently repoint the token.
		ConnectionID *int64 `json:"connection_id"`
		// Pointer: absent keeps the saved license key, "" clears it.
		LicenseKey *string `json:"license_key"`
	}
	if err := httputil.Decode(r, &req); err != nil {
		httputil.BadRequest(w, "invalid request body")
		return
	}
	name := strings.TrimSpace(req.Name)
	if name == "" {
		name = DefaultTokenName
	}
	connID := cur.ConnectionID
	if req.ConnectionID != nil {
		connID = *req.ConnectionID
	}
	conn, err := h.connectionFor(r, cur.TenantID, connID, provider)
	if err != nil {
		httputil.BadRequest(w, err.Error())
		return
	}
	// An Azure engine names a deployment of its key's connection, so the key
	// moves only to a connection that lists every deployment its engines run.
	if provider == ProviderAzure && conn.ID != cur.ConnectionID {
		missing, err := h.engineDeploymentMissingOn(r.Context(), tenantID, tokenID, conn.ID)
		if err != nil {
			logging.Error(r.Context(), err, "checking a key's engine deployments failed", "ai-token-move-check-failed", logging.Provider(provider))
			httputil.ServerError(w, "check", "engine deployments")
			return
		}
		if missing != "" {
			httputil.FieldError(w, http.StatusConflict, "connection_id",
				fmt.Sprintf("An AI engine on this key runs deployment %q, which %s does not list. Add it there first.", missing, conn.Name))
			return
		}
	}
	baseURL := conn.BaseUrl
	encrypted := cur.ApiKeyEncrypted
	last4 := cur.KeyLast4
	license, licenseEnc, licenseChanged, refusal, err := h.licenseKey(r, provider, req.LicenseKey, cur.LicenseKeyEncrypted)
	if err != nil {
		logging.Error(r.Context(), err, "save license key", "ai-token-license-failed", logging.Provider(provider))
		httputil.ServerError(w, "save", "license key")
		return
	}
	if refusal != "" {
		httputil.FieldError(w, http.StatusBadRequest, "license_key", refusal)
		return
	}
	apiKey := strings.TrimSpace(req.APIKey)
	// A new key or license key is checked live, the other one as saved.
	keyChecked := apiKey != "" || licenseChanged && license != ""
	if keyChecked {
		testKey := apiKey
		if testKey == "" {
			if testKey, err = h.enc.Decrypt(cur.ApiKeyEncrypted); err != nil {
				logging.Error(r.Context(), err, "decrypt api key", "ai-token-decrypt-failed", logging.Provider(provider))
				httputil.ServerError(w, "decrypt", "api key")
				return
			}
		}
		if err := h.testKey(r, provider, cur.Purpose, testKey, license, conn); err != nil {
			h.keyCheckFailed(w, r, err, provider, testKey, baseURL, conn.ID)
			return
		}
	}
	if apiKey != "" {
		if encrypted, err = h.enc.Encrypt(apiKey); err != nil {
			httputil.ServerError(w, "encrypt", "api key")
			return
		}
		last4 = keyHint(apiKey)
	}
	tok, err := h.queries.UpdateVendorToken(r.Context(), db.UpdateVendorTokenParams{
		ID: tokenID, VendorID: cur.VendorID, Name: name, ApiKeyEncrypted: encrypted, ConnectionID: conn.ID, KeyLast4: last4,
		// A key moved to another connection meets another endpoint, so the
		// last verdict is stale, as on an endpoint change.
		LicenseKeyEncrypted: licenseEnc, KeyChecked: keyChecked || conn.ID != cur.ConnectionID,
	})
	if err != nil {
		if httputil.IsUniqueViolation(err) {
			httputil.FieldError(w, http.StatusConflict, "name", duplicateKeyName(name, h.displayName(r, provider)))
			return
		}
		httputil.ServerError(w, "update", "token")
		return
	}
	h.catalog.Forget(tenantID, provider)
	httputil.Data(w, tokenStatus{
		ID: tok.ID, Name: tok.Name, ConnectionID: tok.ConnectionID, BaseURL: baseURL,
		KeyLast4: tok.KeyLast4, Purpose: tok.Purpose, HasLicenseKey: tok.LicenseKeyEncrypted != nil,
		CreatedAt:  tok.CreatedAt.Time.Format(time.RFC3339),
		RejectedAt: rejectedAt(tok.RejectedAt), RejectedReason: tok.RejectedReason,
	})
}

// HandleDeleteToken removes a token; engines that spend it keep their config
// and report unusable.
func (h *Handler) HandleDeleteToken(w http.ResponseWriter, r *http.Request) {
	tokenID, err := httputil.ParseID(r, "tokenID")
	if err != nil {
		httputil.BadRequest(w, "invalid token ID")
		return
	}
	tenantID := auth.TenantIDFromContext(r.Context())
	cur, err := h.queries.GetVendorToken(r.Context(), db.GetVendorTokenParams{ID: tokenID, TenantID: tenantID})
	if err != nil {
		if httputil.DBError(w, err, "token") {
			return
		}
	}
	// Engines that spend this key are NOT a reason to refuse.
	// Both FKs are ON DELETE SET NULL, so each one keeps its name, options and
	// routes and goes "unusable — no API key", which every surface flags.
	if err := h.queries.DeleteVendorToken(r.Context(), db.DeleteVendorTokenParams{ID: tokenID, VendorID: cur.VendorID}); err != nil {
		httputil.ServerError(w, "delete", "token")
		return
	}
	h.catalog.Forget(tenantID, chi.URLParam(r, "provider"))
	httputil.NoContent(w)
}

// hasEngineKey reports whether a provider can run engines: it has an engine
// key. Its assistant keys serve only the built-in chat.
func hasEngineKey(toks []tokenStatus) bool {
	for _, t := range toks {
		if t.Purpose == PurposeEngine {
			return true
		}
	}
	return false
}
