package extension

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/extsdk"
	"openloc/pkg/storeapi"
)

// storeAnswer names the heartbeat answer in errors.
const storeAnswer = "the Store's answer"

// UpdateHeldError is a version from the Store that is not installed by
// itself, because it can do more than the installed one. It comes with the
// next image.
type UpdateHeldError struct{ Msg string }

func (e *UpdateHeldError) Error() string { return e.Msg }

// UpdatePreinstalled installs, for the whole server, the version of a
// pre-installed integration that the Store's heartbeat answer names as
// current, also an older one, but never one below the version dir's lock
// pins. Only an integration the server already has is updated: a new one
// comes with an image. download fetches the signed zip; it is called only
// when the version is to be installed. A version that adds an allowed host,
// a capability or an address the deployment sets is held (*UpdateHeldError).
// A version that needs a higher SDK level than the installed one, or than
// this server's, is skipped: it comes with an image, through `server
// migrate`, so the pods of a rollout or a canary never share a row the older
// ones cannot run.
func (s *Service) UpdatePreinstalled(ctx context.Context, dir string, u storeapi.Preinstalled, download func(context.Context) ([]byte, error)) (bool, error) {
	e := LockEntry{ID: u.ID, Version: u.Version, SHA256: u.SHA256}
	if err := e.validate(); err != nil {
		return false, fmt.Errorf("the Store's version: %w", err)
	}
	floor := ""
	pinned, err := ReadLock(dir)
	if err != nil {
		return false, err
	}
	for _, p := range pinned {
		if p.ID == u.ID {
			floor = p.Version
		}
	}
	// The Store's answer decides the download; the zip's own manifest, once
	// read, decides the install.
	level := max(u.SDKLevel, 1)
	want := func(row *db.ServerExtension) bool {
		return row != nil && row.ZipSha256 != u.SHA256 && (floor == "" || compareVersions(u.Version, floor) >= 0) &&
			level <= rowLevel(*row) && CanRunLevel(level)
	}
	row, err := s.serverRow(ctx, u.ID)
	if err != nil || !want(row) {
		return false, err
	}
	zip, err := download(ctx)
	if err != nil {
		return false, err
	}
	if !zipMatches(zip, e) {
		return false, fmt.Errorf("the zip's SHA-256 does not match %s", storeAnswer)
	}
	pkg, trust, err := s.checkPreinstalledZip(zip, e, storeAnswer)
	if err != nil {
		return false, err
	}
	if level = max(pkg.Manifest.SDKLevel, 1); !want(row) {
		return false, nil
	}
	var installed extsdk.Manifest
	if err := json.Unmarshal(row.Manifest, &installed); err != nil {
		return false, fmt.Errorf("decode manifest of pre-installed integration %s: %w", row.ExtID, err)
	}
	if added := widens(installed, pkg.Manifest); added != "" {
		return false, &UpdateHeldError{Msg: fmt.Sprintf("%s %s adds %s, so it comes with the next image", u.ID, u.Version, added)}
	}
	return s.installServer(ctx, row, e, zip, pkg, trust, want)
}

// widens names what next may do that cur may not: an allowed host, a
// capability or an address the deployment sets (http and internal hosts);
// "" when nothing. A token exchange needs no check of its own: its host is
// an allowed host.
func widens(cur, next extsdk.Manifest) string {
	for _, h := range next.AllowedHosts {
		if !slices.Contains(cur.AllowedHosts, h) {
			return fmt.Sprintf("the allowed host %q", h)
		}
	}
	for _, c := range next.Capabilities {
		if !slices.Contains(cur.Capabilities, c) {
			return fmt.Sprintf("the capability %q", c)
		}
	}
	if DeploymentAddress(next) && !DeploymentAddress(cur) {
		return "an address the deployment sets"
	}
	return ""
}
