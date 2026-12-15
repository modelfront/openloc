// Package mttest stands in for the MT integrations in tests: the "mock"
// engine type translates like the mock integration, "[DE] Hello", with no
// module and no vendor. Every other provider is not installed.
package mttest

import (
	"context"
	"fmt"

	"openloc/internal/extension"
	"openloc/internal/mt"
	"openloc/internal/mtdefaults"
	"openloc/pkg/extsdk"
)

// Integrations implements mt.Integrations.
type Integrations struct{}

var _ mt.Integrations = Integrations{}

func (Integrations) MTIntegration(_ context.Context, _ int64, provider, _, apiURL string, _ map[string]any) (mt.Integration, error) {
	if provider != mtdefaults.TypeMock {
		return nil, fmt.Errorf("%w: mttest has the mock only", extension.ErrNotInstalled)
	}
	return mock{endpoint: apiURL}, nil
}

// mock answers like the mock integration: it publishes no language list, so
// the engine resolves locales against the static mock table.
type mock struct{ endpoint string }

func (mock) TagsXML() bool      { return false }
func (m mock) Endpoint() string { return m.endpoint }

func (mock) Translate(_ context.Context, _, targetLang, _ string, texts []string) ([]string, error) {
	return mtdefaults.MockTranslate(targetLang, texts), nil
}

func (mock) Languages(context.Context) (extsdk.LanguagesResponse, error) {
	return extsdk.LanguagesResponse{}, fmt.Errorf("%w: languages", extension.ErrNoFunction)
}
