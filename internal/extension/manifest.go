// Package extension installs and runs tenant extensions: zips holding a
// manifest and a WASM module (see pkg/extsdk). The WASM code runs in a
// sandbox with no network or file access of its own; it reaches a vendor API
// only through the host's http_request, which allows the manifest's hosts
// and fills in the API token.
package extension

import (
	"encoding/json"
	"fmt"
	"net/url"
	"regexp"
	"strings"

	"openloc/pkg/extsdk"
)

// ProviderPrefix marks an AI vendor provider backed by an extension:
// "ext:<manifest id>".
const ProviderPrefix = "ext:"

// Provider is the AI vendor provider string for an extension id.
func Provider(id string) string { return ProviderPrefix + id }

// IDFromProvider returns the extension id of an "ext:" provider.
func IDFromProvider(provider string) (string, bool) {
	id, ok := strings.CutPrefix(provider, ProviderPrefix)
	return id, ok && id != ""
}

// BaseURLHost is the allowed_hosts entry that stands for the host of the
// key's connection URL.
const BaseURLHost = "{settings." + extsdk.SettingBaseURL + "}"

// NameOptionalLevel is the SDK level from which a manifest may leave out its
// name (extsdk.Manifest.Name).
const NameOptionalLevel = 3

// The longest name and description: in bytes in a manifest, in characters
// where a person or the Store catalog gives them (checkDetails).
const (
	maxNameLen        = 80
	maxDescriptionLen = 500
)

const (
	defaultBatchSize = 30
	maxBatchSize     = 100
	maxRPS           = 100
)

// reservedIDs are ids a new extension may not take: each integration has its own
// page at /integrations/<id>, and these addresses belong to the built-in
// providers, their Assistant integrations and the pages beside them.
var reservedIDs = map[string]bool{
	"connections": true, "store": true,
	"openai": true, "openai-assistant": true,
	"claude": true, "claude-assistant": true,
	"azure": true, "azure-assistant": true,
	"gemini": true, "gemini-assistant": true,
	"langdock": true, "langdock-assistant": true,
	"deepl": true, "google": true, "libretranslate": true, "mock": true,
}

// ReservedID reports whether a new extension may not use id. Install checks
// it; Validate does not, so an extension stored under such an id keeps
// loading.
func ReservedID(id string) bool { return reservedIDs[id] }

var (
	idPattern   = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,39}$`)
	hostPattern = regexp.MustCompile(`^[a-z0-9.-]+(:[0-9]{1,5})?$`)
)

// ParseManifest decodes and validates manifest.json.
func ParseManifest(data []byte) (extsdk.Manifest, error) {
	var m extsdk.Manifest
	// First only the level, loosely: a manifest for a newer SDK may have
	// fields this server does not know, and its user needs this reason, not
	// "not valid".
	var head struct {
		SDKLevel int `json:"sdk_level"`
	}
	if json.Unmarshal(data, &head) == nil {
		if err := CheckLevel(head.SDKLevel); err != nil {
			return m, err
		}
	}
	dec := json.NewDecoder(strings.NewReader(string(data)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&m); err != nil {
		return m, fmt.Errorf("manifest.json is not valid: %w", err)
	}
	if err := Validate(&m); err != nil {
		return m, err
	}
	return m, nil
}

// Validate checks a manifest and fills defaults.
func Validate(m *extsdk.Manifest) error {
	if !idPattern.MatchString(m.ID) {
		return fmt.Errorf("id must be 1-40 lowercase letters, digits or dashes")
	}
	m.Name = strings.TrimSpace(m.Name)
	if (m.Name == "" && m.SDKLevel < NameOptionalLevel) || len(m.Name) > maxNameLen {
		return fmt.Errorf("name must be 1-80 characters")
	}
	if strings.TrimSpace(m.Version) == "" || len(m.Version) > 40 {
		return fmt.Errorf("version must be 1-40 characters")
	}
	if m.APIVersion != extsdk.APIVersion {
		return fmt.Errorf("api_version %d is not supported (this server supports %d)", m.APIVersion, extsdk.APIVersion)
	}
	if m.SDKLevel < 0 {
		return fmt.Errorf("sdk_level must be at least 1, or left out")
	}
	if len(m.Description) > maxDescriptionLen {
		return fmt.Errorf("description must be at most 500 characters")
	}
	if err := validateCapabilities(m.Capabilities); err != nil {
		return err
	}
	if err := validateSettings(m.Settings); err != nil {
		return err
	}
	if err := validateConfig(*m); err != nil {
		return err
	}
	if err := validateHosts(m.AllowedHosts, HasSetting(*m, extsdk.SettingBaseURL)); err != nil {
		return err
	}
	if err := validateAuth(*m); err != nil {
		return err
	}
	if err := validateSignIn(*m); err != nil {
		return err
	}
	if err := validateMT(*m); err != nil {
		return err
	}
	if m.Limits.BatchSize == 0 {
		m.Limits.BatchSize = defaultBatchSize
	}
	if m.Limits.BatchSize < 1 || m.Limits.BatchSize > maxBatchSize {
		return fmt.Errorf("limits.batch_size must be between 1 and %d", maxBatchSize)
	}
	if m.Limits.RequestsPerSecond < 0 || m.Limits.RequestsPerSecond > maxRPS {
		return fmt.Errorf("limits.requests_per_second must be between 0 and %d", maxRPS)
	}
	if m.Entry == "" || strings.Contains(m.Entry, "/") || !strings.HasSuffix(m.Entry, ".wasm") {
		return fmt.Errorf("entry must name a .wasm file at the root of the zip")
	}
	if m.Icon != "" && (strings.Contains(m.Icon, "/") || !strings.HasSuffix(m.Icon, ".png")) {
		return fmt.Errorf("icon must name a .png file at the root of the zip")
	}
	return nil
}

func validateCapabilities(caps []string) error {
	if len(caps) == 0 {
		return fmt.Errorf("capabilities must list at least one of: qe, ape, cms_connector, mt_engine, ai_engine")
	}
	seen := map[string]bool{}
	for _, c := range caps {
		switch c {
		case extsdk.CapabilityQE, extsdk.CapabilityAPE, extsdk.CapabilityCMS, extsdk.CapabilityMT, extsdk.CapabilityAI:
		default:
			return fmt.Errorf("capability %q is not supported", c)
		}
		if seen[c] {
			return fmt.Errorf("capability %q is listed twice", c)
		}
		seen[c] = true
	}
	// A connector is not an AI vendor: its key and settings live on a
	// connection, not on the AI providers page.
	// An MT engine is an engine and nothing else; an AI engine may also
	// review (qe or ape).
	for _, c := range []string{extsdk.CapabilityCMS, extsdk.CapabilityMT} {
		if seen[c] && len(seen) > 1 {
			return fmt.Errorf("capability %q cannot be combined with another", c)
		}
	}
	return nil
}

// validateMT checks the mt section, which only an mt_engine has.
func validateMT(m extsdk.Manifest) error {
	if m.MT == nil {
		return nil
	}
	if !HasCapability(m, extsdk.CapabilityMT) {
		return fmt.Errorf("mt is only for the %q capability", extsdk.CapabilityMT)
	}
	if m.MT.Tags != "" && m.MT.Tags != extsdk.TagsXML {
		return fmt.Errorf("mt.tags must be empty or %q", extsdk.TagsXML)
	}
	return validateParams("mt.options", m.MT.Options)
}

var paramKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// validateParams checks a list of parameter definitions.
func validateParams(field string, params []extsdk.ParamDef) error {
	seen := map[string]bool{}
	for _, p := range params {
		if !paramKeyPattern.MatchString(p.Key) {
			return fmt.Errorf("%s: key %q must be 1-40 lowercase letters, digits or underscores", field, p.Key)
		}
		if seen[p.Key] {
			return fmt.Errorf("%s: key %q is listed twice", field, p.Key)
		}
		seen[p.Key] = true
		if strings.TrimSpace(p.Label) == "" {
			return fmt.Errorf("%s: %q needs a label", field, p.Key)
		}
		switch p.Type {
		case extsdk.ParamNumber, extsdk.ParamInteger, extsdk.ParamBoolean, extsdk.ParamString:
			if len(p.Options) > 0 {
				return fmt.Errorf("%s: %q has options but is not an enum", field, p.Key)
			}
		case extsdk.ParamEnum:
			if len(p.Options) == 0 {
				return fmt.Errorf("%s: enum %q needs options", field, p.Key)
			}
		default:
			return fmt.Errorf("%s: %q has unknown type %q", field, p.Key, p.Type)
		}
		if p.Min != nil && p.Max != nil && *p.Min > *p.Max {
			return fmt.Errorf("%s: %q has min above max", field, p.Key)
		}
	}
	return nil
}

// validateSettings accepts the v1 settings: a secret token, an optional
// base_url with a default and an optional secret license_key. A base_url
// whose source is "deployment" has no default, and then no token is needed.
func validateSettings(settings []extsdk.Setting) error {
	seen := map[string]bool{}
	for _, s := range settings {
		if seen[s.Key] {
			return fmt.Errorf("setting %q is listed twice", s.Key)
		}
		seen[s.Key] = true
		if strings.TrimSpace(s.Label) == "" {
			return fmt.Errorf("setting %q needs a label", s.Key)
		}
		switch s.Key {
		case extsdk.SettingToken:
			if !s.Secret {
				return fmt.Errorf("setting %q must be secret", s.Key)
			}
		case extsdk.SettingBaseURL:
			if s.Secret {
				return fmt.Errorf("setting %q cannot be secret", s.Key)
			}
			if s.Source != "" && s.Source != extsdk.SourceDeployment {
				return fmt.Errorf("setting %q: source must be empty or %q", s.Key, extsdk.SourceDeployment)
			}
			if s.Source == extsdk.SourceDeployment && s.Default != "" {
				return fmt.Errorf("setting %q: a deployment address has no default", s.Key)
			}
			if s.Default != "" {
				if _, err := endpointURL(s.Default, Custom().DevMode); err != nil {
					return fmt.Errorf("setting %q default: %w", s.Key, err)
				}
			}
		case extsdk.SettingLicenseKey:
			if !s.Secret {
				return fmt.Errorf("setting %q must be secret", s.Key)
			}
			if s.Default != "" {
				return fmt.Errorf("setting %q cannot have a default", s.Key)
			}
		default:
			return fmt.Errorf("setting %q is not supported (use %q, %q or %q)", s.Key,
				extsdk.SettingToken, extsdk.SettingBaseURL, extsdk.SettingLicenseKey)
		}
		if s.Source != "" && s.Key != extsdk.SettingBaseURL {
			return fmt.Errorf("setting %q cannot have a source", s.Key)
		}
	}
	if !seen[extsdk.SettingToken] && !deploymentAddress(settings) {
		return fmt.Errorf("settings must include a secret %q", extsdk.SettingToken)
	}
	return nil
}

func validateHosts(hosts []string, hasBaseURL bool) error {
	for _, h := range hosts {
		if h == BaseURLHost {
			if !hasBaseURL {
				return fmt.Errorf("allowed_hosts uses %s but settings has no %q", BaseURLHost, extsdk.SettingBaseURL)
			}
			continue
		}
		if h != strings.ToLower(h) || !hostPattern.MatchString(h) {
			return fmt.Errorf("allowed host %q must be a lowercase host name such as api.example.com", h)
		}
		// A host without a dot, such as localhost, is for a developer's own
		// machine: dev mode only.
		if !strings.Contains(h, ".") && !Custom().DevMode {
			return fmt.Errorf("allowed host %q has no dot: hosts such as localhost need dev mode (EXTENSION_DEV_MODE=on), which is off on this server", h)
		}
	}
	return nil
}

// deploymentAddress reports whether base_url is the deployment's address.
func deploymentAddress(settings []extsdk.Setting) bool {
	for _, s := range settings {
		if s.Key == extsdk.SettingBaseURL && s.Source == extsdk.SourceDeployment {
			return true
		}
	}
	return false
}

// DeploymentAddress reports whether the manifest's base_url is set by the
// server's deployment (extsdk.SourceDeployment).
func DeploymentAddress(m extsdk.Manifest) bool { return deploymentAddress(m.Settings) }

// HasSetting reports whether the manifest declares the setting key.
func HasSetting(m extsdk.Manifest, key string) bool {
	for _, s := range m.Settings {
		if s.Key == key {
			return true
		}
	}
	return false
}

// DefaultBaseURL is the manifest's base_url default, or "".
func DefaultBaseURL(m extsdk.Manifest) string {
	for _, s := range m.Settings {
		if s.Key == extsdk.SettingBaseURL {
			return s.Default
		}
	}
	return ""
}

// HasCapability reports whether the manifest lists c.
func HasCapability(m extsdk.Manifest, c string) bool {
	for _, x := range m.Capabilities {
		if x == c {
			return true
		}
	}
	return false
}

// httpsURL parses an absolute https URL.
func httpsURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "https" || u.Host == "" {
		return nil, fmt.Errorf("%q must be an https URL", raw)
	}
	return u, nil
}
