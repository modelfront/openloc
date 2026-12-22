package extension

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"

	"github.com/jackc/pgx/v5"

	db "openloc/internal/database/sqlcgen"
	"openloc/pkg/extsdk"
	"openloc/pkg/extsign"
)

// ServerInstalled is a pre-installed integration: installed once for the
// whole server, under its own provider id (no "ext:" prefix).
type ServerInstalled struct {
	Row      db.ServerExtension
	Manifest extsdk.Manifest
}

// installed is the value the runtime helpers take. It never leaves the
// package: an organization's Installed has a tenant and an "ext:" provider.
func (si ServerInstalled) installed() Installed {
	return Installed{Manifest: si.Manifest, Server: true, Row: db.Extension{
		ExtID: si.Row.ExtID, Name: si.Row.Name, Description: si.Row.Description, Icon: si.Row.Icon,
		Version: si.Row.Version, ApiVersion: si.Row.ApiVersion,
		Capabilities: si.Row.Capabilities, Manifest: si.Row.Manifest, StorageKey: si.Row.StorageKey,
		Sha256: si.Row.Sha256, Tier: extsign.TierVerified, DeveloperKey: &si.Row.DeveloperKey,
	}}
}

// GetServerExtension returns the pre-installed integration with that id, or
// ErrNotInstalled.
func (s *Service) GetServerExtension(ctx context.Context, extID string) (ServerInstalled, error) {
	row, err := s.q.GetServerExtension(ctx, extID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ServerInstalled{}, ErrNotInstalled
	}
	if err != nil {
		return ServerInstalled{}, err
	}
	return decodeServer(row)
}

// ListServerExtensions returns every pre-installed integration.
func (s *Service) ListServerExtensions(ctx context.Context) ([]ServerInstalled, error) {
	return listServer(ctx, s.q)
}

func listServer(ctx context.Context, q db.Querier) ([]ServerInstalled, error) {
	rows, err := q.ListServerExtensions(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]ServerInstalled, 0, len(rows))
	for _, r := range rows {
		si, err := decodeServer(r)
		if err != nil {
			return nil, err
		}
		out = append(out, si)
	}
	return out, nil
}

func decodeServer(row db.ServerExtension) (ServerInstalled, error) {
	var m extsdk.Manifest
	if err := json.Unmarshal(row.Manifest, &m); err != nil {
		return ServerInstalled{}, fmt.Errorf("decode manifest of pre-installed integration %s: %w", row.ExtID, err)
	}
	return ServerInstalled{Row: row, Manifest: m}, nil
}

// serverIDTaken reports whether a pre-installed integration has the id, so
// no organization may install its own under it.
func (s *Service) serverIDTaken(ctx context.Context, extID string) (bool, error) {
	_, err := s.q.GetServerExtension(ctx, extID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("look up pre-installed integration: %w", err)
	}
	return true, nil
}

// InstallPreinstalled installs the integrations pinned in dir's lock. An
// integration is installed when the server has none with its id, an older
// version, or one this server cannot run (a rollback to an older OpenLoc);
// the same or a newer version it can run is kept. Each zip must match the lock
// and carry the store's signature with the pre-installed mark. Several pods
// may run it at once. A missing folder or lock installs nothing.
func (s *Service) InstallPreinstalled(ctx context.Context, dir string) (installed []string, err error) {
	entries, err := ReadLock(dir)
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		done, err := s.installPreinstalled(ctx, dir, e)
		if err != nil {
			return installed, fmt.Errorf("pre-installed integration %s %s: %w", e.ID, e.Version, err)
		}
		if done {
			installed = append(installed, e.ID+" "+e.Version)
		}
	}
	return installed, nil
}

// VerifyPinned checks every zip dir's lock pins as an install would, without
// installing: the lock's SHA-256, id and version, a trusted Store signature
// and the pre-installed mark. The first failure names its integration.
func (s *Service) VerifyPinned(dir string) error {
	entries, err := ReadLock(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		zip, err := readPinnedZip(dir, e)
		if err == nil {
			_, _, err = s.checkPreinstalledZip(zip, e, LockFile)
		}
		if err != nil {
			return fmt.Errorf("pre-installed integration %s %s: %w", e.ID, e.Version, err)
		}
	}
	return nil
}

func (s *Service) installPreinstalled(ctx context.Context, dir string, e LockEntry) (bool, error) {
	// The image's version is installed when the server has none, an older
	// one, or one it cannot run.
	want := func(row *db.ServerExtension) bool {
		return row == nil || compareVersions(row.Version, e.Version) < 0 || !rowRuns(*row)
	}
	row, err := s.serverRow(ctx, e.ID)
	if err != nil || !want(row) {
		return false, err
	}
	zip, err := readPinnedZip(dir, e)
	if err != nil {
		return false, err
	}
	pkg, trust, err := s.checkPreinstalledZip(zip, e, LockFile)
	if err != nil {
		return false, err
	}
	return s.installServer(ctx, row, e, zip, pkg, trust, want)
}

// serverRow is the pre-installed integration's row, nil when there is none.
func (s *Service) serverRow(ctx context.Context, extID string) (*db.ServerExtension, error) {
	row, err := s.q.GetServerExtension(ctx, extID)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("look up pre-installed integration: %w", err)
	}
	return &row, nil
}

// casAttempts bounds how often an install reads again after another pod
// changed the row.
const casAttempts = 5

// installServer stores a checked zip and writes its row in place of row
// (nil when there is none). Several pods may install at once: a row is
// inserted only while the id is free and replaced only while it holds the
// zip read before; after another pod's change, want decides again on what
// it wrote.
func (s *Service) installServer(ctx context.Context, row *db.ServerExtension, e LockEntry, zip []byte, pkg Package, trust extsign.Result, want func(*db.ServerExtension) bool) (bool, error) {
	key := fmt.Sprintf("server-extensions/%s/%s.zip", e.ID, e.SHA256)
	if err := s.store.Put(ctx, key, bytes.NewReader(zip)); err != nil {
		return false, fmt.Errorf("store zip: %w", err)
	}
	manifest, err := json.Marshal(pkg.Manifest)
	if err != nil {
		return false, fmt.Errorf("encode manifest: %w", err)
	}
	listing := listingOf(ctx, e.ID, trust)
	// No saved details: nobody edits a pre-installed one, and the Store
	// catalog writes its names again on its next fetch (SaveCatalog).
	d := resolveDetails(Details{}, listing, nil, pkg.Manifest, pkg.Icon)
	p := db.InsertServerExtensionParams{
		ExtID: e.ID, Name: firstNonEmpty(d.Name, e.ID), Description: d.Description, Icon: d.Icon, Version: pkg.Manifest.Version, ApiVersion: int32(pkg.Manifest.APIVersion),
		Capabilities: pkg.Manifest.Capabilities, Manifest: manifest, Sha256: pkg.SHA256, ZipSha256: e.SHA256,
		StorageKey: key, DeveloperKey: trust.DeveloperKey, DeveloperName: trust.DeveloperName,
	}
	for range casAttempts {
		if row == nil {
			_, err = s.q.InsertServerExtension(ctx, p)
		} else {
			_, err = s.q.ReplaceServerExtension(ctx, db.ReplaceServerExtensionParams{
				Name: p.Name, Version: p.Version, ApiVersion: p.ApiVersion, Capabilities: p.Capabilities,
				Manifest: p.Manifest, Sha256: p.Sha256, ZipSha256: p.ZipSha256, StorageKey: p.StorageKey,
				DeveloperKey: p.DeveloperKey, DeveloperName: p.DeveloperName, Icon: p.Icon, Description: p.Description,
				ExtID: p.ExtID, OldZipSha256: row.ZipSha256,
			})
		}
		if err == nil {
			return true, nil
		}
		if !errors.Is(err, pgx.ErrNoRows) {
			return false, fmt.Errorf("save: %w", err)
		}
		if row, err = s.serverRow(ctx, e.ID); err != nil || !want(row) {
			return false, err
		}
	}
	return false, errors.New("the row kept changing while installing; run the install again")
}

// readPinnedZip reads the zip a lock line names and checks its SHA-256.
func readPinnedZip(dir string, e LockEntry) ([]byte, error) {
	f, err := os.Open(filepath.Join(dir, e.ZipName()))
	if err != nil {
		return nil, fmt.Errorf("open zip: %w", err)
	}
	defer f.Close()
	zip, err := io.ReadAll(io.LimitReader(f, MaxZipBytes+1))
	if err != nil {
		return nil, fmt.Errorf("read zip: %w", err)
	}
	if !zipMatches(zip, e) {
		return nil, fmt.Errorf("the zip's SHA-256 does not match %s", LockFile)
	}
	return zip, nil
}

// zipMatches: zip is the one e names by its SHA-256.
func zipMatches(zip []byte, e LockEntry) bool {
	sum := sha256.Sum256(zip)
	return hex.EncodeToString(sum[:]) == e.SHA256
}

// checkPreinstalledZip checks that zip is the id and version e names, as
// read from source, and carries a trusted Store signature with the
// pre-installed mark.
func (s *Service) checkPreinstalledZip(zip []byte, e LockEntry, source string) (Package, extsign.Result, error) {
	pkg, err := ReadPackage(zip)
	if err != nil {
		return Package{}, extsign.Result{}, err
	}
	if pkg.Manifest.ID != e.ID || pkg.Manifest.Version != e.Version {
		return Package{}, extsign.Result{}, fmt.Errorf("the zip is %s %s, not what %s names", pkg.Manifest.ID, pkg.Manifest.Version, source)
	}
	res, err := pkg.Trust(s.trusted)
	if err != nil {
		return Package{}, extsign.Result{}, err
	}
	if !res.Marketplace || res.Tier != extsign.TierVerified {
		return Package{}, extsign.Result{}, errors.New("the zip is not signed by a trusted Store key (EXTENSION_TRUSTED_KEYS)")
	}
	if !res.Preinstalled {
		return Package{}, extsign.Result{}, errors.New("the store's signature does not mark the zip as pre-installed")
	}
	return pkg, res, nil
}

// ErrPreinstalledMissing means a pinned integration is not installed, or an
// older version is. `server migrate` installs it.
var ErrPreinstalledMissing = errors.New("pinned pre-installed integration is not installed")

// CheckPreinstalled checks that every integration pinned in dir's lock is
// installed at its version or a newer one. A missing folder or lock checks
// nothing.
func (s *Service) CheckPreinstalled(ctx context.Context, dir string) error {
	entries, err := ReadLock(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		row, err := s.q.GetServerExtension(ctx, e.ID)
		if errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("%s %s: %w (run `server migrate`)", e.ID, e.Version, ErrPreinstalledMissing)
		}
		if err != nil {
			return fmt.Errorf("look up pre-installed integration %s: %w", e.ID, err)
		}
		if compareVersions(row.Version, e.Version) < 0 {
			return fmt.Errorf("%s %s: %w, the server has %s (run `server migrate`)", e.ID, e.Version, ErrPreinstalledMissing, row.Version)
		}
		if !rowRuns(row) {
			return fmt.Errorf("%s %s: %w, the server has %s, which needs a newer OpenLoc (run `server migrate`)", e.ID, e.Version, ErrPreinstalledMissing, row.Version)
		}
	}
	return nil
}

// rowRuns reports whether this server can run the row's version.
func rowRuns(row db.ServerExtension) bool { return CanRunLevel(rowLevel(row)) }

// rowLevel is the SDK level of the row's version, at least 1. A manifest that
// does not decode counts as 1: the call that loads it refuses it.
func rowLevel(row db.ServerExtension) int {
	var m struct {
		SDKLevel int `json:"sdk_level"`
	}
	if json.Unmarshal(row.Manifest, &m) != nil {
		return 1
	}
	return max(m.SDKLevel, 1)
}
