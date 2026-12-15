package mt

import (
	"context"
	"errors"
	"strings"
	"testing"

	"openloc/internal/extension"
	"openloc/pkg/extsdk"
)

// The pipeline finds tag support by type, so only an integration whose vendor
// keeps tags yields a TagPreservingEngine, and only its tagged path sends xml.
func TestIntegrationEngine_TagSupportByType(t *testing.T) {
	plain := &fakeIntegration{}
	if _, ok := newIntegrationEngine("google", 1, plain).(TagPreservingEngine); ok {
		t.Fatal("an integration without xml tags reads as tag-preserving")
	}

	tagged := &fakeIntegration{tags: true}
	e, ok := newIntegrationEngine("deepl", 1, tagged).(TagPreservingEngine)
	if !ok {
		t.Fatal("an integration with xml tags does not read as tag-preserving")
	}
	if _, ok := Engine(e).(LanguageLister); !ok {
		t.Error("the tag-preserving engine lost its language list")
	}
	req := TranslateRequest{SourceLang: "en", TargetLang: "de", Texts: []string{"<g id=\"1\">Hi</g>"}}
	if _, err := e.Translate(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if _, err := e.TranslateTagged(context.Background(), req); err != nil {
		t.Fatal(err)
	}
	if strings.Join(tagged.formats, ",") != extsdk.FormatPlain+","+extsdk.FormatXML {
		t.Errorf("formats sent = %v, want plain then xml", tagged.formats)
	}
	if e.Name() != "deepl" {
		t.Errorf("Name = %q, want the provider id", e.Name())
	}
}

// Results keep the order of the texts.
func TestIntegrationEngine_Translate(t *testing.T) {
	in := &fakeIntegration{translate: func(_ context.Context, _, tgt, _ string, texts []string) ([]string, error) {
		out := make([]string, len(texts))
		for i, s := range texts {
			out[i] = tgt + ":" + s
		}
		return out, nil
	}}
	got, err := newIntegrationEngine("mock", 1, in).Translate(context.Background(),
		TranslateRequest{SourceLang: "en", TargetLang: "de", Texts: []string{"a", "b"}})
	if err != nil || len(got) != 2 || got[0].Text != "de:a" || got[1].Text != "de:b" {
		t.Fatalf("got %+v, %v", got, err)
	}
}

type fakeIntegrations struct {
	in  Integration
	err error
}

func (f fakeIntegrations) MTIntegration(context.Context, int64, string, string, string, map[string]any) (Integration, error) {
	return f.in, f.err
}

// A missing integration is an error that names the provider; no integration
// service at all is one too.
func TestNewIntegration_Errors(t *testing.T) {
	_, err := NewIntegration(context.Background(), fakeIntegrations{err: extension.ErrNotInstalled}, 1, "deepl", "k", "", nil)
	if !errors.Is(err, extension.ErrNotInstalled) || !strings.Contains(err.Error(), "deepl") {
		t.Errorf("missing integration: got %v", err)
	}
	if _, err := NewIntegration(context.Background(), nil, 1, "deepl", "k", "", nil); err == nil || !strings.Contains(err.Error(), "deepl") {
		t.Errorf("no integrations: got %v", err)
	}
	e, err := NewIntegration(context.Background(), fakeIntegrations{in: &fakeIntegration{tags: true}}, 1, "deepl", "k", "", nil)
	if _, ok := e.(TagPreservingEngine); err != nil || !ok {
		t.Errorf("got %T, %v; want a tag-preserving engine", e, err)
	}
}
