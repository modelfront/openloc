package extension

import (
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

// validConnector is a cms_connector manifest Validate accepts.
func validConnector() extsdk.Manifest {
	return extsdk.Manifest{
		ID: "acme-cms", Name: "Acme CMS", Version: "1.0.0", APIVersion: extsdk.APIVersion,
		Capabilities: []string{extsdk.CapabilityCMS},
		Settings:     []extsdk.Setting{{Key: extsdk.SettingToken, Label: "Access token", Secret: true}},
		AllowedHosts: []string{"api.example.com"},
		Entry:        "extension.wasm",
		Config: []extsdk.ConfigField{
			{Key: "repository", Label: "Repository", Type: extsdk.ConfigString, Required: true},
			{Key: "source_paths", Label: "Source files", Type: extsdk.ConfigText, Default: "locales/en/*.json"},
			{Key: "lang_format", Label: "Language code", Type: extsdk.ConfigSelect, Default: "as_is",
				Options: []extsdk.ConfigOption{{Value: "as_is", Label: "As is"}, {Value: "underscore", Label: "pt_BR"}}},
			{Key: "draft_pr", Label: "Draft pull request", Type: extsdk.ConfigBool, Default: "false"},
		},
	}
}

func TestValidate_Connector(t *testing.T) {
	cases := []struct {
		name    string
		base    func() extsdk.Manifest
		mutate  func(*extsdk.Manifest)
		wantErr string // "" = valid
	}{
		{"valid connector", validConnector, func(*extsdk.Manifest) {}, ""},
		{"connector without config", validConnector, func(m *extsdk.Manifest) { m.Config = nil }, ""},

		{"connector with qe", validConnector, func(m *extsdk.Manifest) {
			m.Capabilities = []string{extsdk.CapabilityCMS, extsdk.CapabilityQE}
		}, "cannot be combined"},
		{"qe with config", validManifest, func(m *extsdk.Manifest) {
			m.Config = []extsdk.ConfigField{{Key: "region", Label: "Region", Type: extsdk.ConfigString}}
		}, "allowed only for a cms_connector"},

		{"bad key", validConnector, func(m *extsdk.Manifest) { m.Config[0].Key = "Repo-Name" }, "lowercase letters"},
		{"reserved key token", validConnector, func(m *extsdk.Manifest) { m.Config[0].Key = "token" }, "reserved"},
		{"reserved key base_url", validConnector, func(m *extsdk.Manifest) { m.Config[0].Key = "base_url" }, "reserved"},
		{"duplicate key", validConnector, func(m *extsdk.Manifest) { m.Config[1].Key = "repository" }, "listed twice"},
		{"no label", validConnector, func(m *extsdk.Manifest) { m.Config[0].Label = " " }, "needs a label"},
		{"unknown type", validConnector, func(m *extsdk.Manifest) { m.Config[0].Type = "number" }, "type"},
		{"select without options", validConnector, func(m *extsdk.Manifest) { m.Config[2].Options = nil }, "needs options"},
		{"select default not an option", validConnector, func(m *extsdk.Manifest) { m.Config[2].Default = "lower" }, "not one of its options"},
		{"duplicate option", validConnector, func(m *extsdk.Manifest) {
			m.Config[2].Options = append(m.Config[2].Options, extsdk.ConfigOption{Value: "as_is", Label: "Again"})
		}, "listed twice"},
		{"options on a string", validConnector, func(m *extsdk.Manifest) {
			m.Config[0].Options = []extsdk.ConfigOption{{Value: "a", Label: "A"}}
		}, "only a select"},
		{"bool default not a bool", validConnector, func(m *extsdk.Manifest) { m.Config[3].Default = "yes" }, `"true" or "false"`},
		{"help too long", validConnector, func(m *extsdk.Manifest) { m.Config[0].Help = strings.Repeat("h", 301) }, "help"},
		{"too many fields", validConnector, func(m *extsdk.Manifest) {
			for i := 0; i < maxConfigFields; i++ {
				m.Config = append(m.Config, extsdk.ConfigField{Key: "f" + strings.Repeat("x", i+1), Label: "F", Type: extsdk.ConfigString})
			}
		}, "at most"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			m := tc.base()
			tc.mutate(&m)
			err := Validate(&m)
			if tc.wantErr == "" {
				if err != nil {
					t.Fatalf("want valid, got %v", err)
				}
				return
			}
			if err == nil || !strings.Contains(err.Error(), tc.wantErr) {
				t.Fatalf("err = %v, want one containing %q", err, tc.wantErr)
			}
		})
	}
}

// ResolveConfig fills defaults, drops unknown keys and refuses a missing
// required value or a value that is not one of a select's options.
func TestResolveConfig(t *testing.T) {
	m := validConnector()
	got, err := ResolveConfig(m, map[string]string{"repository": " acme/site ", "stray": "x"})
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"repository": "acme/site", "source_paths": "locales/en/*.json", "lang_format": "as_is", "draft_pr": "false"}
	if len(got) != len(want) {
		t.Fatalf("got %v, want %v", got, want)
	}
	for k, v := range want {
		if got[k] != v {
			t.Errorf("%s = %q, want %q", k, got[k], v)
		}
	}

	for name, in := range map[string]map[string]string{
		"missing required": {"source_paths": "x"},
		"blank required":   {"repository": "  "},
		"bad select":       {"repository": "a/b", "lang_format": "klingon"},
		"bad bool":         {"repository": "a/b", "draft_pr": "maybe"},
		"value too long":   {"repository": strings.Repeat("r", maxConfigValue+1)},
	} {
		if _, err := ResolveConfig(m, in); err == nil {
			t.Errorf("%s: accepted %v", name, in)
		}
	}
}
