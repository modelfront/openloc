package ai

import (
	"strings"
	"testing"
)

// Every AI comment is written in English, whatever the language pair, so a
// reviewer reads one language across the whole file. The rule reaches the
// model once per request: in the schema where the provider enforces one, in
// the prose field list where it does not.
var commentModes = []string{ModeQE, ModeAPE, ModeQEAPE, ModeComment}

func TestResultsSchema_CommentIsInEnglish(t *testing.T) {
	for _, mode := range commentModes {
		props := resultItemSchema(mode)["properties"].(map[string]any)
		comment, ok := props["comment"].(map[string]any)
		if !ok {
			t.Fatalf("mode=%s: no comment property", mode)
		}
		if desc, _ := comment["description"].(string); !strings.Contains(desc, "English") {
			t.Errorf("mode=%s: comment schema must say English, got %+v", mode, comment)
		}
	}
}

func TestPredictSuffix_ProseCommentIsInEnglish(t *testing.T) {
	for _, mode := range commentModes {
		cfg := PredictConfig{Provider: ProviderOpenAI, Model: "gpt-4-turbo", Mode: mode, SchemaEnforced: false}
		if got := predictSuffix(cfg); !strings.Contains(got, `"comment": string in English or null`) {
			t.Errorf("mode=%s: prose contract must ask for an English comment:\n%s", mode, got)
		}
	}
}
