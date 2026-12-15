// Package about serves GET /api/about: the version, host and connections of
// this instance, for the About page. Any signed-in member may read it.
package about

import (
	"context"
	"net/http"

	"openloc/internal/httputil"
	"openloc/internal/logging"
	"openloc/pkg/extsdk"
)

// AppStore tells whether the server has a Store connection, and where.
type AppStore interface {
	Connected(ctx context.Context) (bool, error)
	URL() string
}

// Tracker tells whether members may report issues now, and where; a server
// that names no tracker answers false.
type Tracker interface {
	Enabled(ctx context.Context) bool
	URL() string
}

// Instance is the deployment's own details: VERSION, RELEASE_VERSION,
// HOST_NAME and HOST_URL.
type Instance struct {
	Version, ReleaseVersion, HostName, HostURL string
}

// Handler serves the instance's About info.
type Handler struct {
	inst    Instance
	store   AppStore
	tracker Tracker
}

// NewHandler returns a Handler.
func NewHandler(inst Instance, store AppStore, tracker Tracker) *Handler {
	return &Handler{inst: inst, store: store, tracker: tracker}
}

// HandleGet serves GET /api/about.
func (h *Handler) HandleGet(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	store, err := h.store.Connected(ctx)
	if err != nil {
		logging.Error(ctx, err, "reading the Store connection for the About page failed", "about-app-store-failed")
		httputil.ServerError(w, "get", "about info")
		return
	}
	info := Info{
		Version:           h.inst.Version,
		ReleaseVersion:    h.inst.ReleaseVersion,
		SDKLevel:          extsdk.Level,
		HostName:          h.inst.HostName,
		HostURL:           h.inst.HostURL,
		AppStoreConnected: store,
		TrackerConnected:  h.tracker.Enabled(ctx),
	}
	if info.AppStoreConnected {
		info.AppStoreURL = h.store.URL()
	}
	if info.TrackerConnected {
		info.TrackerURL = h.tracker.URL()
	}
	httputil.Data(w, info)
}
