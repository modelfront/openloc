package pipeline

import (
	"context"
	"strings"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt"
)

// manglingEngine translates like a classic engine that does not know
// placeholders: it puts spaces around "$" and drops "{name}" outright, and
// marks the text as translated.
type manglingEngine struct{}

func (manglingEngine) Name() string { return "mangling" }
func (manglingEngine) Translate(_ context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	out := make([]mt.TranslateResult, len(req.Texts))
	for i, t := range req.Texts {
		t = strings.ReplaceAll(t, "$", " $ ")
		for _, name := range []string{"{count}", "{name}", "{{user}}"} {
			t = strings.ReplaceAll(t, name, "")
		}
		out[i] = mt.TranslateResult{Text: "DE: " + t}
	}
	return out, nil
}

func TestTranslateChunkProtectsPlaceholders(t *testing.T) {
	rows := []db.ListUntranslatedByFileRow{
		{ID: 1, SourceText: "Welcome back, %1$s!"},
		{ID: 2, SourceText: "You have {count} new messages and %d alerts."},
		{ID: 3, SourceText: "Hello {{user}}, see %{link} and ${amount}."},
		{ID: 4, SourceText: "No placeholders here."},
	}
	s := &Service{}
	res, _, err := s.translateChunk(context.Background(), manglingEngine{}, nil, "en", "de", "de", rows, 1, len(rows), len(rows))
	if err != nil {
		t.Fatal(err)
	}
	want := []string{
		"DE: Welcome back, %1$s!",
		"DE: You have {count} new messages and %d alerts.",
		"DE: Hello {{user}}, see %{link} and ${amount}.",
		"DE: No placeholders here.",
	}
	if len(res) != len(want) {
		t.Fatalf("%d results, want %d", len(res), len(want))
	}
	for i, r := range res {
		if r.Text != want[i] {
			t.Errorf("row %d = %q, want %q", i+1, r.Text, want[i])
		}
	}
}

func TestMaskPlaceholdersLeavesProseAlone(t *testing.T) {
	for _, text := range []string{"Save 50% off today.", "Use braces like { this }.", "Already ⟦0⟧ here {name}"} {
		masked, found := maskPlaceholders(text)
		if strings.Contains(text, "⟦") {
			if masked != text || found != nil {
				t.Errorf("%q: a text holding a token is masked: %q", text, masked)
			}
			continue
		}
		if masked != text || len(found) != 0 {
			t.Errorf("%q: masked as %q (%v)", text, masked, found)
		}
	}
	if got := unmaskPlaceholders("A ⟦ 1 ⟧ and ⟦0⟧ and ⟦9⟧", []string{"%s", "{n}"}); got != "A {n} and %s and ⟦9⟧" {
		t.Errorf("unmask = %q", got)
	}
}

func TestTranslateChunkGivesAIEnginesRawText(t *testing.T) {
	var seen []string
	eng := mt.LLMEngine{Fn: func(_ context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
		seen = append(seen, req.Texts...)
		out := make([]mt.TranslateResult, len(req.Texts))
		for i, t := range req.Texts {
			out[i] = mt.TranslateResult{Text: t}
		}
		return out, nil
	}}
	s := &Service{}
	if _, _, err := s.translateChunk(context.Background(), eng, nil, "en", "de", "de",
		[]db.ListUntranslatedByFileRow{{ID: 1, SourceText: "Hi %1$s"}}, 1, 1, 1); err != nil {
		t.Fatal(err)
	}
	if len(seen) != 1 || seen[0] != "Hi %1$s" {
		t.Fatalf("AI engine saw %q", seen)
	}
}
