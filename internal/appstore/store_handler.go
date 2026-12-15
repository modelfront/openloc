package appstore

import (
	"errors"
	"net/http"

	"github.com/go-chi/chi/v5"

	"openloc/internal/auth"
	"openloc/internal/extension"
	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/internal/storeterms"
	"openloc/pkg/extsdk"
	"openloc/pkg/storeapi"
)

// StoreHandler serves /api/app-store, the store tab of Integrations and AI
// settings. The catalog is for managers and up, installing is owner/admin
// (gated in api.go), like listing and uploading extensions.
type StoreHandler struct {
	svc   *Service
	ext   *extension.Service
	terms *storeterms.Service
}

// NewStoreHandler returns a StoreHandler.
func NewStoreHandler(svc *Service, ext *extension.Service) *StoreHandler {
	return &StoreHandler{svc: svc, ext: ext}
}

// WithStoreTerms asks for the Store Terms at the organization's first
// install. Returns h for chaining.
func (h *StoreHandler) WithStoreTerms(t *storeterms.Service) *StoreHandler {
	h.terms = t
	return h
}

// CatalogResponse is the store tab. With no store access State says why and
// Apps is empty; it is never an error, and uploads keep working.
type CatalogResponse struct {
	State   string `json:"state"`
	Message string `json:"message,omitempty"`
	// DeveloperURL is the store's developer platform, where an integration
	// is published for every server; empty when this server names no store.
	DeveloperURL string `json:"developer_url,omitempty"`
	// StoreURL is the Store's public list, where people see every
	// integration, the ones not built yet too; empty when this server names
	// no store.
	StoreURL string `json:"store_url,omitempty"`
	// SDKLevel is this server's (extsdk.Level): an app whose sdk_level is
	// higher needs a newer OpenLoc.
	SDKLevel int        `json:"sdk_level"`
	Apps     []StoreApp `json:"apps"`
}

// StoreApp is a listed integration and what this organization has installed of it.
type StoreApp struct {
	storeapi.CatalogApp
	// InstalledVersion is the organization's version; empty when not
	// installed.
	InstalledVersion string `json:"installed_version,omitempty"`
	// UpdateAvailable: installed, and the store lists another version this
	// server can run. The store's version is its newest approved upload.
	UpdateAvailable bool `json:"update_available"`
	// NeedsNewerOpenLoc: the store's version needs a higher SDK level than
	// this server's, so it cannot be installed here. An installed older
	// version keeps working.
	NeedsNewerOpenLoc bool `json:"needs_newer_openloc"`
	// StorePageURL is the app's public page on the store, where its full
	// description is: OpenLoc shows only the summary.
	StorePageURL string `json:"store_page_url,omitempty"`
}

// HandleCatalog is GET /api/app-store/catalog.
func (h *StoreHandler) HandleCatalog(w http.ResponseWriter, r *http.Request) {
	l, err := h.svc.Catalog(r.Context())
	if err != nil {
		logging.Error(r.Context(), err, "Store catalog failed", "app-store-catalog-failed")
		httputil.ServerError(w, "load", "the Store")
		return
	}
	out := CatalogResponse{State: l.State, Message: l.Message, DeveloperURL: h.svc.DeveloperURL(), StoreURL: h.svc.URL(), SDKLevel: extsdk.Level, Apps: []StoreApp{}}
	if len(l.Apps) > 0 {
		installed, err := h.ext.List(r.Context(), auth.TenantIDFromContext(r.Context()))
		if err != nil {
			logging.Error(r.Context(), err, "integration list failed", "extension-list-failed")
			httputil.ServerError(w, "load", "the Store")
			return
		}
		versions := make(map[string]string, len(installed))
		for _, i := range installed {
			versions[i.Row.ExtID] = i.Row.Version
		}
		for _, a := range l.Apps {
			v := versions[a.ID]
			a.Tier = extension.TierOf(a.Tier)
			held := !extension.CanRunLevel(a.SDKLevel)
			out.Apps = append(out.Apps, StoreApp{CatalogApp: a, InstalledVersion: v,
				UpdateAvailable: v != "" && v != a.Version && !held, NeedsNewerOpenLoc: held, StorePageURL: h.svc.ListingURL(a.ID)})
		}
	}
	httputil.Data(w, out)
}

// HandleInstall is POST /api/app-store/apps/{appID}/install: it installs the
// store's current version through the same path as an upload, so the
// signature, the trust level, the organization's policy and the developer
// key rule apply. Installing over an installed version updates it. The
// organization's first install needs `accept_store_terms` while the Store
// Terms are not accepted.
func (h *StoreHandler) HandleInstall(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.acceptTerms(w, r) {
		return
	}
	appID := chi.URLParam(r, "appID")
	app, ok, err := h.svc.App(ctx, appID)
	var nc *NotConnectedError
	if errors.As(err, &nc) {
		httputil.ErrorCode(w, http.StatusConflict, "app_store_"+nc.State, nc.Msg)
		return
	}
	if err != nil {
		logging.Error(ctx, err, "Store catalog failed", "app-store-catalog-failed")
		httputil.ServerError(w, "load", "the Store")
		return
	}
	if !ok {
		httputil.NotFound(w, "integration")
		return
	}
	if !extension.CanRunLevel(app.SDKLevel) {
		httputil.ErrorCode(w, http.StatusConflict, "needs_newer_openloc", (&extension.LevelError{Needs: app.SDKLevel}).Error())
		return
	}
	zip, err := h.svc.Download(ctx, app.ID, app.Version, extension.MaxZipBytes)
	if errors.As(err, &nc) {
		httputil.ErrorCode(w, http.StatusConflict, "app_store_"+nc.State, nc.Msg)
		return
	}
	if err != nil {
		logging.Warn(ctx, err, "Store download failed", "app-store-download-failed", logging.Label("extension_id", app.ID))
		httputil.ErrorCode(w, http.StatusBadGateway, "app_store_unavailable", msgUnavailable)
		return
	}
	// The zip must be the listed integration: a store mix-up never installs
	// something else under the admin's click.
	pkg, err := extension.ReadPackage(zip)
	if err == nil && (pkg.Manifest.ID != app.ID || pkg.Manifest.Version != app.Version) {
		err = errors.New("the downloaded zip is not the listed version")
	}
	if err != nil {
		logging.Warn(ctx, err, "Store zip mismatch", "app-store-zip-invalid", logging.Label("extension_id", app.ID))
		httputil.ErrorCode(w, http.StatusBadGateway, "app_store_invalid_zip", "The Store sent a file that does not match this integration. Try again later.")
		return
	}
	userID := auth.UserIDFromContext(ctx)
	inst, err := h.ext.Install(ctx, auth.TenantIDFromContext(ctx), &userID, zip)
	var invalid *extension.InvalidPackageError
	if errors.As(err, &invalid) {
		httputil.BadRequest(w, invalid.Msg)
		return
	}
	if err != nil {
		logging.Error(ctx, err, "integration install failed", "extension-install-failed")
		httputil.ServerError(w, "install", "integration")
		return
	}
	logging.Info(ctx, "integration installed from the Store", "extension-installed",
		logging.Label("extension_id", inst.Row.ExtID), logging.Label("extension_version", inst.Row.Version),
		logging.Label("extension_tier", inst.Row.Tier), logging.Label("extension_source", "app_store"))
	httputil.Created(w, extension.ResponseOf(inst))
}

// acceptTerms records the organization's yes to the Store Terms when it has
// not accepted them yet, before the install. It returns false when it wrote
// a refusal (storeterms.Service.CheckInstall).
func (h *StoreHandler) acceptTerms(w http.ResponseWriter, r *http.Request) bool {
	var body struct {
		AcceptStoreTerms bool `json:"accept_store_terms"`
	}
	if r.ContentLength != 0 {
		if err := httputil.Decode(r, &body); err != nil {
			httputil.BadRequest(w, "the request body is not valid JSON")
			return false
		}
	}
	accept, ok := h.terms.CheckInstall(w, r, body.AcceptStoreTerms)
	if !accept {
		return ok
	}
	ctx := r.Context()
	if err := h.terms.Accept(ctx, auth.TenantIDFromContext(ctx), auth.UserIDFromContext(ctx)); err != nil {
		logging.Error(ctx, err, "Store Terms accept failed", "store-terms-accept-failed")
		httputil.ServerError(w, "accept", "the Store Terms")
		return false
	}
	logging.Info(ctx, "Store Terms accepted with a Store install", "store-terms-accepted")
	return true
}
