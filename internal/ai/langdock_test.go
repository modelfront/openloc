package ai

import (
	"context"
	"strings"
	"testing"

	"openloc/pkg/extsdk"
)

func TestLangdockEndpoint(t *testing.T) {
	for region, want := range map[string]string{
		"eu":     "https://api.langdock.com/openai/eu",
		"us":     "https://api.langdock.com/openai/us",
		"ch":     "https://api.langdock.com/openai/ch",
		"global": "https://api.langdock.com/openai/global",
	} {
		if got := LangdockEndpoint(region); got != want {
			t.Errorf("LangdockEndpoint(%q) = %q, want %q", region, got, want)
		}
	}
	if got := LangdockEndpoint("xx"); got != "" {
		t.Errorf("an unknown region has no endpoint, got %q", got)
	}
}

// A Langdock connection's endpoint is one of the region URLs and nothing else:
// the key goes to it, so a free-form URL would send the key anywhere.
func TestValidateConnectionURL_Langdock(t *testing.T) {
	t.Setenv("ENV", "production")
	for _, ok := range []string{
		"https://api.langdock.com/openai/eu",
		"https://api.langdock.com/openai/us",
		"https://api.langdock.com/openai/ch",
		"https://api.langdock.com/openai/global",
	} {
		if msg := validateConnectionURL(ProviderLangdock, ok); msg != "" {
			t.Errorf("%q refused: %s", ok, msg)
		}
	}
	for _, bad := range []string{
		"",
		"https://api.langdock.com/openai/xx",
		"https://api.langdock.com/anthropic/eu",
		"https://evil.example.com/openai/eu",
		"https://api.langdock.com.evil.example.com/openai/eu",
		"http://api.langdock.com/openai/eu",
		"http://localhost:9999/openai/eu",
	} {
		if msg := validateConnectionURL(ProviderLangdock, bad); msg == "" {
			t.Errorf("%q accepted, want refused", bad)
		}
	}
}

// In development a local stand-in for Langdock is allowed, so the vendor can be
// tried without a real key.
func TestValidateConnectionURL_LangdockLocalInDev(t *testing.T) {
	t.Setenv("ENV", "development")
	if msg := validateConnectionURL(ProviderLangdock, "http://localhost:9999/openai/eu"); msg != "" {
		t.Errorf("local stand-in refused in development: %s", msg)
	}
	if msg := validateConnectionURL(ProviderLangdock, "https://evil.example.com/openai/eu"); msg == "" {
		t.Error("a foreign host must stay refused in development")
	}
}

func TestNormalizeBaseURL_LangdockKeepsRegionPath(t *testing.T) {
	for _, in := range []string{
		"https://api.langdock.com/openai/eu",
		"https://api.langdock.com/openai/eu/",
		"https://api.langdock.com/openai/eu/v1",
	} {
		if got := NormalizeBaseURL(ProviderLangdock, in); got != "https://api.langdock.com/openai/eu" {
			t.Errorf("NormalizeBaseURL(%q) = %q", in, got)
		}
	}
}

func TestLangdockIsAnLLMVendor(t *testing.T) {
	if !ValidProvider(ProviderLangdock) || !IsLLMProvider(ProviderLangdock) || !HasModelList(ProviderLangdock) {
		t.Fatal("Langdock must be a known LLM vendor with a model list")
	}
	if !CanMachineTranslate(ProviderLangdock) || !CanPredict(ProviderLangdock) || !HasAssistant(ProviderLangdock) {
		t.Fatal("Langdock must serve AI translation, QE/APE prompts and the Assistant")
	}
	if DisplayName(ProviderLangdock) != "Langdock" {
		t.Errorf("DisplayName = %q", DisplayName(ProviderLangdock))
	}
}

// A Langdock list is the set the workspace admin chose, across vendors, so
// none of it is cut at the display cap: newest first would drop whole vendors.
func TestCatalogListsEveryLangdockModel(t *testing.T) {
	var models []extsdk.Model
	for _, id := range []string{"gpt-5-mini", "gpt-4o", "claude-opus-5-5", "claude-sonnet-4-6-default",
		"mistral-large-latest", "mistral-small-latest", "llama-3.3-70b-instruct", "gemini-2.5-pro", "codestral-latest"} {
		models = append(models, extsdk.Model{ID: id})
	}
	c, _ := newTestCatalog(map[string][]extsdk.Model{ProviderLangdock: models, ProviderClaude: claudeFive}, 2)
	if got := c.Models(context.Background(), 1, ProviderLangdock); len(got) != len(models) {
		t.Errorf("Langdock shows %d models, want all %d", len(got), len(models))
	}
	if got := c.Models(context.Background(), 1, ProviderClaude); len(got) != 2 {
		t.Errorf("Claude shows %d models, want the cap of 2", len(got))
	}
}

// The refusal a vendor organization gets names every Assistant provider, so a
// vendor added to the list cannot be left out of it.
func TestVendorOrgKeysMessageNamesEveryAssistantProvider(t *testing.T) {
	msg := vendorOrgKeysMessage()
	for _, p := range AssistantProviders {
		if !strings.Contains(msg, DisplayName(p)) {
			t.Errorf("message %q leaves out %s", msg, DisplayName(p))
		}
	}
}
