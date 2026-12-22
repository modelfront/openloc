package ai

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"time"

	"openloc/internal/auth"
	db "openloc/internal/database/sqlcgen"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
)

// Extensions is the tenant's installed extensions, as AI vendors
// (implemented by *extension.Service).
type Extensions interface {
	List(ctx context.Context, tenantID int64) ([]extension.Installed, error)
	GetByProvider(ctx context.Context, tenantID int64, provider string) (extension.Installed, error)
	CheckKey(ctx context.Context, tenantID int64, provider string, sec extension.Secrets, baseURL string) error
	ListServerExtensions(ctx context.Context) ([]extension.ServerInstalled, error)
	StoreRefusal(ctx context.Context, tenantID int64) (string, error)
}

// serverSettings maps each pre-installed integration's id to its manifest
// settings: the fields of a built-in vendor's key and endpoint forms.
func (h *Handler) serverSettings(ctx context.Context) (map[string][]extsdk.Setting, error) {
	out := map[string][]extsdk.Setting{}
	if h.ext == nil {
		return out, nil
	}
	exts, err := h.ext.ListServerExtensions(ctx)
	if err != nil {
		return nil, err
	}
	for _, e := range exts {
		out[e.Row.ExtID] = e.Manifest.Settings
	}
	return out, nil
}

// WithExtensions lists installed extensions as vendors and checks their keys
// with the extension's check_key. Returns h for chaining.
func (h *Handler) WithExtensions(e Extensions) *Handler {
	h.ext = e
	return h
}

// extensionInfo describes an extension-backed vendor to the client.
type extensionInfo struct {
	ID           string           `json:"id"`
	Version      string           `json:"version"`
	Capabilities []string         `json:"capabilities"`
	Settings     []extsdk.Setting `json:"settings"`
	AllowedHosts []string         `json:"allowed_hosts"`
	// Tier is the trust level: verified or sideloaded.
	Tier string `json:"tier"`
	// Stopped is why an integration from the Store does not run now; empty
	// while it runs (extension.Response.Stopped).
	Stopped     string `json:"stopped,omitempty"`
	Description string `json:"description,omitempty"`
	// Editable: an owner or admin may change its name, description and
	// logo here, as for one uploaded by hand.
	Editable bool `json:"editable"`
	// UpdatedAt changes when its details or version do; the page puts it in
	// the logo's address, so a new logo shows at once.
	UpdatedAt string `json:"updated_at"`
}

func extensionInfoOf(inst extension.Installed) *extensionInfo {
	return &extensionInfo{
		ID: inst.Row.ExtID, Version: inst.Row.Version, Capabilities: inst.Manifest.Capabilities,
		Settings: inst.Manifest.Settings, AllowedHosts: inst.Manifest.AllowedHosts, Tier: inst.Row.Tier,
		Description: inst.Row.Description, Editable: inst.Editable(),
		UpdatedAt: inst.Row.UpdatedAt.Time.Format(time.RFC3339),
	}
}

// installedExtension returns the extension behind an "ext:" provider. ok is
// false when the provider is not one, is not installed or is not an AI
// vendor (a content connector); err is a lookup failure, which is neither.
func (h *Handler) installedExtension(r *http.Request, provider string) (inst extension.Installed, ok bool, err error) {
	if h.ext == nil {
		return extension.Installed{}, false, nil
	}
	if _, isExt := extension.IDFromProvider(provider); !isExt {
		return extension.Installed{}, false, nil
	}
	inst, err = h.ext.GetByProvider(r.Context(), auth.TenantIDFromContext(r.Context()), provider)
	if errors.Is(err, extension.ErrNotInstalled) {
		return extension.Installed{}, false, nil
	}
	if err != nil {
		return extension.Installed{}, false, err
	}
	if !extension.IsAIVendor(inst.Manifest) {
		return extension.Installed{}, false, nil
	}
	return inst, true, nil
}

// requireProvider accepts a built-in vendor or an installed extension. It
// answers 400 for an unknown provider and 500 for a failed lookup, and
// reports whether the caller may go on.
func (h *Handler) requireProvider(w http.ResponseWriter, r *http.Request, provider string) bool {
	if !providerOpen(r.Context(), provider) {
		httputil.BadRequest(w, vendorOrgKeysMessage())
		return false
	}
	if ValidProvider(provider) {
		return true
	}
	_, ok, err := h.installedExtension(r, provider)
	if err != nil {
		logging.Error(r.Context(), err, "integration lookup failed", "ai-extension-lookup-failed", logging.Provider(provider))
		httputil.ServerError(w, "look up", "provider")
		return false
	}
	if !ok {
		httputil.BadRequest(w, "unknown provider")
		return false
	}
	return true
}

// displayName is the vendor name users see; for an extension, its name
// (extension.Details).
func (h *Handler) displayName(r *http.Request, provider string) string {
	if inst, ok, _ := h.installedExtension(r, provider); ok {
		return inst.Name()
	}
	return DisplayName(provider)
}

// testKey checks a key live: an AI vendor through its integration's
// check_key, an MT vendor through the tester, an extension through its
// check_key, with the license key when it has one. An assistant key must then
// also get an answer from one of its models.
func (h *Handler) testKey(r *http.Request, provider, purpose, apiKey, licenseKey string, conn db.GetAIConnectionRow) error {
	tenantID := auth.TenantIDFromContext(r.Context())
	baseURL := conn.BaseUrl
	if _, ok := extension.IDFromProvider(provider); ok && h.ext != nil {
		return h.ext.CheckKey(r.Context(), tenantID, provider,
			extension.Secrets{Token: apiKey, LicenseKey: licenseKey}, baseURL)
	}
	if IsLLMProvider(provider) {
		if err := h.catalog.CheckKey(r.Context(), tenantID, provider, apiKey, baseURL); err != nil {
			return err
		}
		if purpose != PurposeAssistant || h.checkAssistant == nil {
			return nil
		}
		return h.checkAssistant(r.Context(), AssistantKey{
			TenantID: tenantID, Provider: provider, APIKey: apiKey, BaseURL: baseURL, ConnectionID: conn.ID,
		})
	}
	return h.tester.Test(r.Context(), provider, apiKey, baseURL)
}

// extensionKeyReason is the message for a failed extension key check.
func extensionKeyReason(name string, err error) string {
	var ce *extension.CallError
	if errors.As(err, &ce) {
		return fmt.Sprintf("%s did not accept this key: %s", name, ce.Msg)
	}
	if msg, ok := extension.Refusal(err); ok {
		return msg
	}
	return fmt.Sprintf("Could not check this key with %s. Check the endpoint address and try again.", name)
}
