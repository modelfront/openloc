package extension

import (
	"fmt"
	"regexp"
	"strings"

	"openloc/pkg/extsdk"
)

const (
	maxConfigFields = 20
	maxConfigHelp   = 300
	// maxConfigValue caps one config value; a text field holds a few globs,
	// never a document.
	maxConfigValue = 2000
)

var configKeyPattern = regexp.MustCompile(`^[a-z][a-z0-9_]{0,39}$`)

// IsConnector reports whether the extension is a content connector.
func IsConnector(m extsdk.Manifest) bool { return HasCapability(m, extsdk.CapabilityCMS) }

// IsAIVendor reports whether the extension's keys and endpoints live with the
// AI vendors: a reviewer (qe, ape) or an engine (mt_engine, ai_engine). A
// content connector is the only other kind; its token sits on its repos.
func IsAIVendor(m extsdk.Manifest) bool { return !IsConnector(m) }

// validateConfig checks a manifest's config fields: only a cms_connector
// declares them, and each is a typed field the settings form can render.
func validateConfig(m extsdk.Manifest) error {
	if len(m.Config) == 0 {
		return nil
	}
	if !IsConnector(m) {
		return fmt.Errorf("config fields are allowed only for a %s", extsdk.CapabilityCMS)
	}
	if len(m.Config) > maxConfigFields {
		return fmt.Errorf("config may list at most %d fields", maxConfigFields)
	}
	seen := map[string]bool{}
	for _, f := range m.Config {
		if !configKeyPattern.MatchString(f.Key) {
			return fmt.Errorf("config key %q must be 1-40 lowercase letters, digits or underscores", f.Key)
		}
		if f.Key == extsdk.SettingToken || f.Key == extsdk.SettingBaseURL || f.Key == extsdk.SettingLicenseKey {
			return fmt.Errorf("config key %q is reserved for settings", f.Key)
		}
		if seen[f.Key] {
			return fmt.Errorf("config key %q is listed twice", f.Key)
		}
		seen[f.Key] = true
		if strings.TrimSpace(f.Label) == "" || len(f.Label) > 80 {
			return fmt.Errorf("config field %q needs a label of at most 80 characters", f.Key)
		}
		if len(f.Help) > maxConfigHelp {
			return fmt.Errorf("config field %q: help must be at most %d characters", f.Key, maxConfigHelp)
		}
		if err := validateConfigType(f); err != nil {
			return err
		}
	}
	return nil
}

func validateConfigType(f extsdk.ConfigField) error {
	switch f.Type {
	case extsdk.ConfigString, extsdk.ConfigText, extsdk.ConfigBool:
		if len(f.Options) > 0 {
			return fmt.Errorf("config field %q: only a select field has options", f.Key)
		}
	case extsdk.ConfigSelect:
		if len(f.Options) == 0 {
			return fmt.Errorf("config field %q: a select field needs options", f.Key)
		}
		values := map[string]bool{}
		for _, o := range f.Options {
			if values[o.Value] {
				return fmt.Errorf("config field %q: option %q is listed twice", f.Key, o.Value)
			}
			values[o.Value] = true
			if strings.TrimSpace(o.Label) == "" {
				return fmt.Errorf("config field %q: option %q needs a label", f.Key, o.Value)
			}
		}
	default:
		return fmt.Errorf("config field %q: type must be one of %s, %s, %s, %s",
			f.Key, extsdk.ConfigString, extsdk.ConfigText, extsdk.ConfigSelect, extsdk.ConfigBool)
	}
	if f.Default != "" {
		if err := checkConfigValue(f, f.Default); err != nil {
			return fmt.Errorf("config field %q default: %w", f.Key, err)
		}
	}
	return nil
}

// checkConfigValue checks one value against its field's type.
func checkConfigValue(f extsdk.ConfigField, v string) error {
	if len(v) > maxConfigValue {
		return fmt.Errorf("must be at most %d characters", maxConfigValue)
	}
	switch f.Type {
	case extsdk.ConfigBool:
		if v != "true" && v != "false" {
			return fmt.Errorf(`must be "true" or "false"`)
		}
	case extsdk.ConfigSelect:
		for _, o := range f.Options {
			if o.Value == v {
				return nil
			}
		}
		return fmt.Errorf("%q is not one of its options", v)
	}
	return nil
}

// ConfigError is a connection config value the admin must fix. Its message
// is safe to show.
type ConfigError struct{ Field, Msg string }

func (e *ConfigError) Error() string { return e.Field + ": " + e.Msg }

// ResolveConfig checks a connection's config values against the manifest:
// values are trimmed, a blank value takes the field's default, a required
// field must end up set, unknown keys are dropped. The result has every
// declared key that has a value.
func ResolveConfig(m extsdk.Manifest, in map[string]string) (map[string]string, error) {
	out := make(map[string]string, len(m.Config))
	for _, f := range m.Config {
		v := strings.TrimSpace(in[f.Key])
		if v == "" {
			v = f.Default
		}
		if v == "" {
			if f.Required {
				return nil, &ConfigError{Field: f.Key, Msg: f.Label + " is required"}
			}
			continue
		}
		if err := checkConfigValue(f, v); err != nil {
			return nil, &ConfigError{Field: f.Key, Msg: f.Label + " " + err.Error()}
		}
		out[f.Key] = v
	}
	return out, nil
}
