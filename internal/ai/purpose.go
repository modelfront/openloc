package ai

import (
	"slices"
	"strings"
)

// Key purposes: an engine key runs the organization's engines (MT, LLM and
// QE/APE steps); an assistant key serves the built-in chat. A key has one.
const (
	PurposeEngine    = "engine"
	PurposeAssistant = "assistant"
)

// AssistantProviders are the providers with an Assistant integration, in
// display order: the ones the chat can drive.
var AssistantProviders = []string{ProviderClaude, ProviderOpenAI, ProviderAzure, ProviderGemini, ProviderLangdock}

// HasAssistant reports whether provider takes assistant keys.
func HasAssistant(provider string) bool { return slices.Contains(AssistantProviders, provider) }

// vendorOrgKeysMessage is the refusal a vendor organization gets for a key
// outside the Assistant providers, which it names from AssistantProviders.
func vendorOrgKeysMessage() string {
	names := make([]string, len(AssistantProviders))
	for i, p := range AssistantProviders {
		names[i] = DisplayName(p)
	}
	last := len(names) - 1
	return "A vendor organization adds keys only for the assistant's providers: " +
		strings.Join(names[:last], ", ") + " or " + names[last] + "."
}
