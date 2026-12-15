package extension

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/ptr"
	"openloc/internal/sliceutil"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
	"openloc/pkg/storeapi"
)

// Handler serves /api/ai/extensions. Listing is for managers and up;
// uploading and deleting are owner/admin (gated in api.go).
type Handler struct {
	svc *Service
	// storeURL is the Store's origin, "" when this server has no Store.
	storeURL string
}

// NewHandler returns the HTTP handler.
func NewHandler(svc *Service) *Handler { return &Handler{svc: svc} }

// WithStoreURL names the Store whose public icon links the icons of the
// integrations it signed point to.
func (h *Handler) WithStoreURL(storeURL string) *Handler {
	h.storeURL = strings.TrimSuffix(storeURL, "/")
	return h
}

// Response describes an installed extension to the client.
type Response struct {
	ID           string           `json:"id"`
	Name         string           `json:"name"`
	Version      string           `json:"version"`
	Description  string           `json:"description,omitempty"`
	Provider     string           `json:"provider"`
	Capabilities []string         `json:"capabilities"`
	Settings     []extsdk.Setting `json:"settings"`
	AllowedHosts []string         `json:"allowed_hosts"`
	// Config are a connector's connection fields; empty for other
	// extensions.
	Config []extsdk.ConfigField `json:"config"`
	// Tier is the trust level: verified or sideloaded.
	Tier string `json:"tier"`
	// Developer is the fingerprint of the key that signed the zip; empty
	// when unsigned.
	Developer string `json:"developer,omitempty"`
	// Preinstalled marks an integration the server installs for every
	// organization; DeveloperName is then the legal name the Store signed.
	Preinstalled  bool   `json:"preinstalled,omitempty"`
	DeveloperName string `json:"developer_name,omitempty"`
	// Stopped is why an integration from the Store does not run now (its
	// Store access stopped); empty while it runs, and on every other one.
	Stopped   string `json:"stopped,omitempty"`
	CreatedAt string `json:"created_at"`
	UpdatedAt string `json:"updated_at"`
}

// ResponseOf is the client view of an installed extension.
func ResponseOf(i Installed) Response {
	return Response{
		ID: i.Row.ExtID, Name: i.Manifest.Name, Version: i.Manifest.Version, Description: i.Manifest.Description,
		Provider: i.Provider(), Capabilities: i.Manifest.Capabilities, Settings: i.Manifest.Settings,
		AllowedHosts: i.Manifest.AllowedHosts, Config: sliceutil.NonNil(i.Manifest.Config),
		Tier: i.Row.Tier, Developer: extsign.Fingerprint(ptr.Deref(i.Row.DeveloperKey)),
		CreatedAt: i.Row.CreatedAt.Time.Format(time.RFC3339),
		UpdatedAt: i.Row.UpdatedAt.Time.Format(time.RFC3339),
	}
}

// Responses are the client views of tenantID's list: one from the Store
// says why it stopped while Store access has stopped. The state is read
// once, and only when the list has one from the Store.
func (s *Service) Responses(ctx context.Context, tenantID int64, list []Installed) ([]Response, error) {
	out := make([]Response, 0, len(list))
	stopped, read := "", false
	for _, i := range list {
		r := ResponseOf(i)
		if i.Store {
			if !read {
				var err error
				if stopped, err = s.StoreRefusal(ctx, tenantID); err != nil {
					return nil, fmt.Errorf("store access: %w", err)
				}
				read = true
			}
			r.Stopped = stopped
		}
		out = append(out, r)
	}
	return out, nil
}

// ServerResponseOf is the client view of a pre-installed integration. Its
// provider is its id.
func ServerResponseOf(si ServerInstalled) Response {
	r := ResponseOf(si.installed())
	r.Provider, r.Preinstalled, r.DeveloperName = si.Row.ExtID, true, si.Row.DeveloperName
	r.CreatedAt = si.Row.InstalledAt.Time.Format(time.RFC3339)
	r.UpdatedAt = si.Row.UpdatedAt.Time.Format(time.RFC3339)
	return r
}

// HandleListPreinstalled is GET /api/ai/extensions/preinstalled: the
// integrations this server installs for every organization.
func (h *Handler) HandleListPreinstalled(w http.ResponseWriter, r *http.Request) {
	list, err := h.svc.ListServerExtensions(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "pre-installed integration list failed", "extension-preinstalled-list-failed")
		httputil.ServerError(w, "list", "pre-installed integrations")
		return
	}
	out := make([]Response, 0, len(list))
	for _, si := range list {
		out = append(out, ServerResponseOf(si))
	}
	httputil.Data(w, out)
}

// HandleList is GET /api/ai/extensions.
func (h *Handler) HandleList(w http.ResponseWriter, r *http.Request) {
	tenantID := auth.TenantIDFromContext(r.Context())
	list, err := h.svc.List(r.Context(), tenantID)
	var out []Response
	if err == nil {
		out, err = h.svc.Responses(r.Context(), tenantID, list)
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration list failed", "extension-list-failed")
		httputil.ServerError(w, "list", "integrations")
		return
	}
	httputil.Data(w, out)
}

// HandleUpload is POST /api/ai/extensions, a multipart form with the zip in
// "file". An extension with the same id is replaced.
func (h *Handler) HandleUpload(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, MaxZipBytes+1<<20)
	if err := r.ParseMultipartForm(8 << 20); err != nil {
		httputil.BadRequest(w, "file too large or invalid form")
		return
	}
	f, _, err := r.FormFile("file")
	if err != nil {
		httputil.BadRequest(w, "missing file field")
		return
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, MaxZipBytes+1))
	if err != nil {
		httputil.BadRequest(w, "could not read the file")
		return
	}
	userID := auth.UserIDFromContext(r.Context())
	inst, err := h.svc.Install(r.Context(), auth.TenantIDFromContext(r.Context()), &userID, data)
	var invalid *InvalidPackageError
	if errors.As(err, &invalid) {
		httputil.FieldError(w, http.StatusBadRequest, "file", invalid.Msg)
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration install failed", "extension-install-failed")
		httputil.ServerError(w, "install", "integration")
		return
	}
	logging.Info(r.Context(), "integration installed", "extension-installed",
		logging.Label("extension_id", inst.Row.ExtID), logging.Label("extension_version", inst.Row.Version),
		logging.Label("extension_tier", inst.Row.Tier))
	httputil.Created(w, ResponseOf(inst))
}

// HandleDelete is DELETE /api/ai/extensions/{extID}. The extension's keys
// and endpoints are deleted with it; engines that used them read as having
// no key.
func (h *Handler) HandleDelete(w http.ResponseWriter, r *http.Request) {
	err := h.svc.Delete(r.Context(), auth.TenantIDFromContext(r.Context()), chi.URLParam(r, "extID"))
	if errors.Is(err, ErrNotInstalled) {
		httputil.NotFound(w, "integration")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration delete failed", "extension-delete-failed")
		httputil.ServerError(w, "delete", "integration")
		return
	}
	httputil.NoContent(w)
}

// HandleIcon is GET /api/ai/extensions/{extID}/icon, open to every member:
// the icon shows wherever the provider does. An integration the Store signed
// redirects to the Store's public icon of its version, and one that is not
// installed to the Store's icon of its newest version, so the app shows the
// logo the Store shows; without a Store, for an integration from a zip, and
// with ?from=zip (the page asks for it when the Store's image fails to load),
// it serves the PNG from the zip, which was checked at upload or install.
func (h *Handler) HandleIcon(w http.ResponseWriter, r *http.Request) {
	extID := chi.URLParam(r, "extID")
	src, err := h.svc.Icon(r.Context(), auth.TenantIDFromContext(r.Context()), extID)
	if errors.Is(err, ErrNoIcon) {
		httputil.NotFound(w, "icon")
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration icon failed", "extension-icon-failed")
		httputil.ServerError(w, "load", "icon")
		return
	}
	// Revalidate every time, so a replaced or updated integration shows its new icon.
	w.Header().Set("Cache-Control", "private, no-cache")
	if src.Store && h.storeURL != "" && r.URL.Query().Get("from") != "zip" {
		target := storeapi.LatestIconPath(extID)
		if src.Version != "" {
			target = storeapi.IconPath(extID, src.Version)
		}
		http.Redirect(w, r, h.storeURL+target, http.StatusFound)
		return
	}
	icon := src.PNG
	if len(icon) == 0 {
		httputil.NotFound(w, "icon")
		return
	}
	sum := sha256.Sum256(icon)
	etag := `"` + hex.EncodeToString(sum[:16]) + `"`
	w.Header().Set("ETag", etag)
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Content-Security-Policy", "default-src 'none'")
	if r.Header.Get("If-None-Match") == etag {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	w.Header().Set("Content-Type", "image/png")
	if _, err := w.Write(icon); err != nil {
		logging.Warn(r.Context(), err, "integration icon write failed", "extension-icon-write-failed")
	}
}

type policyRequest struct {
	AllowedTiers []string `json:"allowed_tiers"`
}

type policyResponse struct {
	AllowedTiers []string `json:"allowed_tiers"`
	// Tiers lists every trust level, most trusted first.
	Tiers []string `json:"tiers"`
}

// HandleGetPolicy is GET /api/ai/extensions/policy: the trust levels the
// organization may install.
func (h *Handler) HandleGetPolicy(w http.ResponseWriter, r *http.Request) {
	tiers, err := h.svc.AllowedTiers(r.Context(), auth.TenantIDFromContext(r.Context()))
	if err != nil {
		logging.Error(r.Context(), err, "integration policy load failed", "extension-policy-load-failed")
		httputil.ServerError(w, "load", "integration policy")
		return
	}
	httputil.Data(w, policyResponse{AllowedTiers: tiers, Tiers: extsign.Tiers})
}

// HandlePutPolicy is PUT /api/ai/extensions/policy. It decides future
// installs; installed extensions keep working.
func (h *Handler) HandlePutPolicy(w http.ResponseWriter, r *http.Request) {
	var req policyRequest
	if err := httputil.Decode(r, &req); err != nil || req.AllowedTiers == nil {
		httputil.BadRequest(w, "allowed_tiers is required")
		return
	}
	userID := auth.UserIDFromContext(r.Context())
	tiers, err := h.svc.SetAllowedTiers(r.Context(), auth.TenantIDFromContext(r.Context()), &userID, req.AllowedTiers)
	var invalid *InvalidPolicyError
	if errors.As(err, &invalid) {
		httputil.FieldError(w, http.StatusBadRequest, "allowed_tiers", invalid.Msg)
		return
	}
	if err != nil {
		logging.Error(r.Context(), err, "integration policy save failed", "extension-policy-save-failed")
		httputil.ServerError(w, "save", "integration policy")
		return
	}
	logging.Info(r.Context(), "integration policy changed", "extension-policy-changed",
		logging.Label("allowed_tiers", strings.Join(tiers, ",")))
	httputil.Data(w, policyResponse{AllowedTiers: tiers, Tiers: extsign.Tiers})
}
