package chat

import (
	"strings"
	"testing"

	"openloc/internal/ai"
)

func rankedIDs(provider string, ids []string, vendorID func(ai.Model) string) string {
	models := make([]ai.Model, len(ids))
	for i, id := range ids {
		models[i] = ai.Model{ID: id}
	}
	var out []string
	for _, m := range rankChatModels(provider, models, vendorID) {
		out = append(out, m.ID)
	}
	return strings.Join(out, ",")
}

func TestRankChatModels(t *testing.T) {
	ownID := func(m ai.Model) string { return m.ID }
	for _, tc := range []struct {
		name     string
		provider string
		ids      []string
		want     []string
	}{
		{"Claude: Fable, then Opus, then the rest, newest first", ai.ProviderClaude,
			[]string{"claude-sonnet-5-5", "claude-haiku-4-5-20251001", "claude-opus-4-8", "claude-opus-5-5", "claude-fable-5", "claude-sonnet-4-5"},
			[]string{"claude-fable-5", "claude-opus-5-5", "claude-opus-4-8", "claude-sonnet-5-5", "claude-sonnet-4-5", "claude-haiku-4-5-20251001"}},
		{"OpenAI: newest generation, pro, plain, mini, nano, other lines last", ai.ProviderOpenAI,
			[]string{"o3", "gpt-4.1-nano", "gpt-5-mini", "gpt-4.1", "gpt-5-nano", "chatgpt-4o-latest", "gpt-5.5", "gpt-5", "gpt-5-pro"},
			[]string{"gpt-5.5", "gpt-5-pro", "gpt-5", "gpt-5-mini", "gpt-5-nano", "gpt-4.1", "gpt-4.1-nano", "o3", "chatgpt-4o-latest"}},
		{"Gemini: newest version, pro before flash before flash-lite", ai.ProviderGemini,
			[]string{"gemini-2.5-flash-lite", "gemini-3-flash", "gemini-2.5-pro", "gemini-3-pro-preview"},
			[]string{"gemini-3-pro-preview", "gemini-3-flash", "gemini-2.5-pro", "gemini-2.5-flash-lite"}},
		{"Langdock: Claude models in the Claude order, then GPT, then Gemini", ai.ProviderLangdock,
			[]string{"gemini-3-pro-preview", "gpt-5", "llama-3.3-70b-instruct", "claude-sonnet-5-5", "gpt-5.5", "claude-opus-5-5"},
			[]string{"claude-opus-5-5", "claude-sonnet-5-5", "gpt-5.5", "gpt-5", "llama-3.3-70b-instruct", "gemini-3-pro-preview"}},
		{"no models", ai.ProviderClaude, nil, nil},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got, want := rankedIDs(tc.provider, tc.ids, ownID), strings.Join(tc.want, ","); got != want {
				t.Errorf("rankChatModels(%s) = %s, want %s", tc.provider, got, want)
			}
		})
	}
}

// Azure deployments are named by the resource owner: the base model ranks them.
func TestRankChatModelsAzureByBaseModel(t *testing.T) {
	base := map[string]string{"cheap": "gpt-5-mini", "old": "gpt-4.1", "zz-best": "gpt-5.5"}
	got := rankedIDs(ai.ProviderAzure, []string{"cheap", "old", "zz-best"}, func(m ai.Model) string { return base[m.ID] })
	if want := "zz-best,cheap,old"; got != want {
		t.Errorf("rankChatModels(azure) = %s, want %s", got, want)
	}
}

func TestVeryExpensive(t *testing.T) {
	for id, want := range map[string]bool{
		"claude-fable-5":       true,
		"claude-mythos-5":      true,
		"claude-opus-5-5":      false,
		"claude-sonnet-5-5":    false,
		"gpt-5-pro":            true,
		"gpt-5-pro-2026-01-01": true,
		"o3-pro":               true,
		"gpt-5.5":              false,
		"gpt-5-mini":           false,
		"gemini-3-pro-preview": false,
		"gemini-2.5-pro":       false,
	} {
		if got := veryExpensive(id); got != want {
			t.Errorf("veryExpensive(%q) = %v, want %v", id, got, want)
		}
	}
}
