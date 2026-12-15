package appstore

import (
	"context"
	"errors"

	"openloc/internal/errtrack"
	"openloc/internal/extension"
	"openloc/internal/logging"
	"openloc/pkg/storeapi"
)

// preinstalledUpdates installs the Store's current versions of pre-installed
// integrations (WithPreinstalledUpdates).
type preinstalledUpdates struct {
	ext *extension.Service
	// dir holds the image's lock: no update goes below its versions.
	dir string
}

// WithPreinstalledUpdates makes every heartbeat install the current versions
// of pre-installed integrations the Store's answer lists. Without it, a new
// version comes only with a new image (EXTENSION_UPDATES=off). Returns s for
// chaining.
func (s *Service) WithPreinstalledUpdates(ext *extension.Service, dir string) *Service {
	s.updates = &preinstalledUpdates{ext: ext, dir: dir}
	return s
}

// updatePreinstalled installs each listed version the server should take.
// A failure is logged and the next heartbeat tries again; it never fails
// the report, which is already saved.
func (s *Service) updatePreinstalled(ctx context.Context, list []storeapi.Preinstalled) {
	if s.updates == nil {
		return
	}
	for _, u := range list {
		download := func(ctx context.Context) ([]byte, error) {
			return s.client.DownloadPreinstalled(ctx, u.ID, u.Version, extension.MaxZipBytes)
		}
		done, err := s.updates.ext.UpdatePreinstalled(ctx, s.updates.dir, u, download)
		var held *extension.UpdateHeldError
		switch {
		case errors.As(err, &held):
			updateNotice(ctx, err, u, "Pre-installed integration update held", "extension-update-held")
		case err != nil:
			updateNotice(ctx, err, u, "Pre-installed integration update failed", "extension-update-failed")
		case done:
			logging.Info(ctx, "Pre-installed integration updated from the Store", "extension-updated",
				logging.Label("extension_id", u.ID), logging.Label("extension_version", u.Version))
		}
	}
}

// updateNotice logs an update that did not happen and sends a notice: the
// server keeps running the older version, so nothing else shows it.
func updateNotice(ctx context.Context, err error, u storeapi.Preinstalled, message, event string) {
	logging.Warn(ctx, err, message, event,
		logging.Label("extension_id", u.ID), logging.Label("extension_version", u.Version))
	errtrack.Capture(ctx, err, errtrack.CaptureOptions{
		Class: errtrack.ClassDependencyDegraded, Message: message, Subsystem: "appstore", Event: event,
		Extra: map[string]any{"extension_id": u.ID, "extension_version": u.Version},
	})
}
