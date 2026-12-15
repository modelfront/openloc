package mttest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"openloc/internal/mt"
	"openloc/internal/mtdefaults"
	"openloc/pkg/extsdk"
)

// Published is Integrations plus every other provider as an integration
// that publishes the language lists its endpoint serves: a GET on the
// engine's api_url, with "Bearer <key>" in Authorization, answering
// {"sources": [...], "targets": [...]}. It translates nothing.
type Published struct{}

var _ mt.Integrations = Published{}

func (Published) MTIntegration(ctx context.Context, tenantID int64, provider, apiKey, apiURL string, options map[string]any) (mt.Integration, error) {
	if provider == mtdefaults.TypeMock {
		return Integrations{}.MTIntegration(ctx, tenantID, provider, apiKey, apiURL, options)
	}
	return published{key: apiKey, endpoint: apiURL}, nil
}

type published struct{ key, endpoint string }

func (published) TagsXML() bool      { return false }
func (p published) Endpoint() string { return p.endpoint }

func (published) Translate(context.Context, string, string, string, []string) ([]string, error) {
	return nil, fmt.Errorf("mttest: a published-list engine does not translate")
}

func (p published) Languages(ctx context.Context) (extsdk.LanguagesResponse, error) {
	var out extsdk.LanguagesResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.endpoint, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", "Bearer "+p.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("mttest: languages: status %d", resp.StatusCode)
	}
	return out, json.NewDecoder(resp.Body).Decode(&out)
}
