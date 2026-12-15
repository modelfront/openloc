package pipeline

import (
	"context"
	"sync/atomic"
	"testing"

	db "openloc/internal/database/sqlcgen"
	"openloc/internal/mt"
	"openloc/internal/mt/mttest"
	"openloc/internal/mtdefaults"
	"openloc/pkg/extsdk"
)

// prefixEngine translates like the mock integration, "[ES] Hello". Its name
// is the mock's, so locales resolve against the static mock table.
type prefixEngine struct{}

func (prefixEngine) Name() string { return mtdefaults.TypeMock }

func (prefixEngine) Translate(_ context.Context, req mt.TranslateRequest) ([]mt.TranslateResult, error) {
	texts := mtdefaults.MockTranslate(req.TargetLang, req.Texts)
	out := make([]mt.TranslateResult, len(texts))
	for i, s := range texts {
		out[i] = mt.TranslateResult{Text: s}
	}
	return out, nil
}

// fixedEngine is an engine factory that always builds e.
func fixedEngine(e mt.Engine) engineFactory {
	return func(context.Context, int64, string, string, string, map[string]any) (mt.Engine, error) { return e, nil }
}

// stubIntegration is an MT integration with canned answers; calls counts its
// translations.
type stubIntegration struct {
	endpoint     string
	langs        extsdk.LanguagesResponse
	langErr      error
	translated   []string
	translateErr error
	calls        atomic.Int32
}

func (s *stubIntegration) TagsXML() bool    { return false }
func (s *stubIntegration) Endpoint() string { return s.endpoint }

func (s *stubIntegration) Translate(context.Context, string, string, string, []string) ([]string, error) {
	s.calls.Add(1)
	return s.translated, s.translateErr
}

func (s *stubIntegration) Languages(context.Context) (extsdk.LanguagesResponse, error) {
	return s.langs, s.langErr
}

type stubIntegrations struct{ in mt.Integration }

func (s stubIntegrations) MTIntegration(context.Context, int64, string, string, string, map[string]any) (mt.Integration, error) {
	return s.in, nil
}

// integrationEngine builds the engine the pipeline builds for provider, on in.
func integrationEngine(t *testing.T, provider string, in mt.Integration) mt.Engine {
	t.Helper()
	e, err := mt.NewIntegration(context.Background(), stubIntegrations{in: in}, 1, provider, "k", in.Endpoint(), nil)
	if err != nil {
		t.Fatal(err)
	}
	return e
}

// newMockService is NewService whose engine rows translate with the mock
// integration's stand-in (mttest): a "mock" row answers "[DE] Hello".
func newMockService(q db.Querier, txr TxRunner, storage FileStorage) *Service {
	return NewService(q, txr, storage).SetMTIntegrations(mttest.Integrations{})
}
