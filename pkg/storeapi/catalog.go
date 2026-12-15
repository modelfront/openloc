package storeapi

import (
	"net/url"
	"time"
)

// The catalog and downloads need the instance key:
// "Authorization: Bearer <key>". An expired, invalid or revoked key gets a
// 401 or 403 with ErrKeyExpired, ErrKeyInvalid or ErrRevoked; an instance
// whose trial or license ended gets a 403 with ErrExpired.
const (
	// PathCatalog lists every published app.
	PathCatalog = "/v1/catalog"
)

// DownloadPath is where the signed zip of one approved version is served.
func DownloadPath(appID, version string) string {
	return "/v1/apps/" + url.PathEscape(appID) + "/versions/" + url.PathEscape(version) + "/download"
}

// IconPath is where the Store serves the icon of one approved version, with
// no key: icons are public.
func IconPath(appID, version string) string {
	return "/icons/" + url.PathEscape(appID) + "/" + url.PathEscape(version)
}

// LatestIconPath is where the Store serves the icon of an app's newest
// approved version, with no key: the app shows it for an integration it
// has not installed.
func LatestIconPath(appID string) string {
	return "/icons/" + url.PathEscape(appID)
}

// ListingPath is the Store's public page of an app: what it does, in its
// developer's words, with every detail OpenLoc leaves out.
func ListingPath(appID string) string {
	return "/integrations/" + url.PathEscape(appID)
}

// Catalog is the whole listing; it is small enough to send at once.
type Catalog struct {
	Apps []CatalogApp `json:"apps"`
}

// CatalogApp is one published app and its newest approved version. ID is
// the manifest id the zip installs as.
type CatalogApp struct {
	ID          string `json:"id"`
	Name        string `json:"name"`
	Summary     string `json:"summary"`
	Description string `json:"description"`
	// Developer is the publisher's legal name, or its display name until it
	// gives one; DeveloperKey its Ed25519 public key, as in signature.json.
	Developer    string `json:"developer"`
	DeveloperKey string `json:"developer_key"`
	// Tier is the level the store counter-signed: verified; official or
	// community for a version not signed again since Verified became the only
	// level.
	Tier string `json:"tier"`
	// SourceReviewed is the second review level of this version: the store's
	// staff also read its source code and checked that the package is built
	// from it. It is the store's word in this listing; the signed statement
	// of the zip does not carry it.
	SourceReviewed bool `json:"source_reviewed,omitempty"`
	// Preinstalled is the mark of the signed statement: OpenLoc's image
	// holds this integration.
	Preinstalled bool     `json:"preinstalled,omitempty"`
	Capabilities []string `json:"capabilities"`
	Version      string   `json:"version"`
	// SDKLevel is the sdk_level in the version's manifest: a server runs it
	// only when its own SDK level is at least this. Missing means 1.
	SDKLevel int `json:"sdk_level,omitempty"`
	// IconURL is absolute, on the store; empty when the app has none.
	// OpenLoc shows icons through IconPath and LatestIconPath instead; the
	// field stays for the Store's own pages and older servers.
	IconURL string `json:"icon_url,omitempty"`
	// PricingNote is the developer's own words ("Free", "Licence from
	// example.com"); the store sells nothing.
	PricingNote  string    `json:"pricing_note,omitempty"`
	Homepage     string    `json:"homepage,omitempty"`
	SupportEmail string    `json:"support_email,omitempty"`
	SourceURL    string    `json:"source_url,omitempty"`
	UpdatedAt    time.Time `json:"updated_at"`
}

// Pre-installed integrations and the Store Terms need no key: an image is
// built from them. These paths are rate limited per address.
const (
	// PathPreinstalled lists the current version of each pre-installed
	// integration (PreinstalledList).
	PathPreinstalled = "/v1/preinstalled"
	// PathTerms gives the Store Terms (Terms).
	PathTerms = "/v1/terms"
)

// PreinstalledDownloadPath is where the signed zip of a version with the
// pre-installed mark is served, also one that is no longer current.
func PreinstalledDownloadPath(id, version string) string {
	return PathPreinstalled + "/" + url.PathEscape(id) + "/versions/" + url.PathEscape(version) + "/download"
}

// PreinstalledList is the answer of PathPreinstalled.
type PreinstalledList struct {
	Integrations []Preinstalled `json:"integrations"`
}

// Preinstalled is one version with the pre-installed mark. SHA256 is the hex
// SHA-256 of its signed zip.
type Preinstalled struct {
	ID      string `json:"id"`
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
	// SDKLevel is as in CatalogApp: missing means 1.
	SDKLevel int `json:"sdk_level,omitempty"`
}

// Terms are the Store Terms as Markdown, and the version they carry.
type Terms struct {
	Version  string `json:"version"`
	Markdown string `json:"markdown"`
}
