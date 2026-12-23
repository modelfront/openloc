// Package openaiplugin holds no code: this test checks the plugin manifest
// against the limits the ChatGPT Plugin Directory enforces at upload.
package openaiplugin

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
	"unicode/utf8"
)

type manifest struct {
	Name      string `json:"name"`
	Version   string `json:"version"`
	Interface struct {
		DisplayName      string   `json:"displayName"`
		ShortDescription string   `json:"shortDescription"`
		LongDescription  string   `json:"longDescription"`
		DeveloperName    string   `json:"developerName"`
		Category         string   `json:"category"`
		WebsiteURL       string   `json:"websiteURL"`
		SupportURL       string   `json:"supportURL"`
		PrivacyPolicyURL string   `json:"privacyPolicyURL"`
		TermsURL         string   `json:"termsOfServiceURL"`
		DefaultPrompt    []string `json:"defaultPrompt"`
	} `json:"interface"`
}

func TestManifestFitsTheDirectoryLimits(t *testing.T) {
	raw, err := os.ReadFile(".codex-plugin/plugin.json")
	if err != nil {
		t.Fatal(err)
	}
	var m manifest
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	i := m.Interface

	// Character limits from OpenAI's submission page.
	for _, f := range []struct {
		field, value string
		max          int
	}{
		{"name", m.Name, 64},
		{"interface.displayName", i.DisplayName, 30},
		{"interface.shortDescription", i.ShortDescription, 30},
		{"interface.longDescription", i.LongDescription, 4000},
		{"interface.developerName", i.DeveloperName, 80},
	} {
		n := utf8.RuneCountInString(f.value)
		if n == 0 || n > f.max {
			t.Errorf("%s has %d characters; it needs 1 to %d", f.field, n, f.max)
		}
	}
	if m.Version == "" || i.Category == "" {
		t.Errorf("version and interface.category are required")
	}

	// A public listing needs all four links, each an https page.
	for field, url := range map[string]string{
		"websiteURL": i.WebsiteURL, "supportURL": i.SupportURL,
		"privacyPolicyURL": i.PrivacyPolicyURL, "termsOfServiceURL": i.TermsURL,
	} {
		if !strings.HasPrefix(url, "https://") {
			t.Errorf("interface.%s = %q; it needs an https URL", field, url)
		}
	}

	if len(i.DefaultPrompt) > 3 {
		t.Errorf("interface.defaultPrompt has %d prompts; at most 3", len(i.DefaultPrompt))
	}
	for _, p := range i.DefaultPrompt {
		if n := utf8.RuneCountInString(p); n > 128 {
			t.Errorf("default prompt has %d characters; at most 128: %q", n, p)
		}
	}
}
