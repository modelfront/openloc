package mt

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"openloc/pkg/extsdk"
)

// fakeIntegration is an Integration with canned answers.
type fakeIntegration struct {
	tags      bool
	endpoint  string
	langs     extsdk.LanguagesResponse
	langErr   error
	translate func(ctx context.Context, src, tgt, format string, texts []string) ([]string, error)
	// formats records the format of every Translate call.
	formats []string
}

func (f *fakeIntegration) TagsXML() bool    { return f.tags }
func (f *fakeIntegration) Endpoint() string { return f.endpoint }

func (f *fakeIntegration) Translate(ctx context.Context, src, tgt, format string, texts []string) ([]string, error) {
	f.formats = append(f.formats, format)
	if f.translate != nil {
		return f.translate(ctx, src, tgt, format, texts)
	}
	return texts, nil
}

func (f *fakeIntegration) Languages(context.Context) (extsdk.LanguagesResponse, error) {
	return f.langs, f.langErr
}

// stubIntegration reads its language list from an HTTP endpoint, as
// {"sources": [...], "targets": [...]}, sending key as the Authorization
// header.
type stubIntegration struct{ url, key string }

func (s stubIntegration) TagsXML() bool    { return false }
func (s stubIntegration) Endpoint() string { return s.url }

func (s stubIntegration) Translate(context.Context, string, string, string, []string) ([]string, error) {
	return nil, fmt.Errorf("stub integration does not translate")
}

func (s stubIntegration) Languages(ctx context.Context) (extsdk.LanguagesResponse, error) {
	var out extsdk.LanguagesResponse
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return out, err
	}
	req.Header.Set("Authorization", s.key)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return out, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return out, fmt.Errorf("languages: status %d", resp.StatusCode)
	}
	return out, json.NewDecoder(resp.Body).Decode(&out)
}

// stubEngine is a "google" engine whose list comes from url; "google" has a
// static table to fall back on.
func stubEngine(url string) Engine { return stubEngineWithKey(url, "") }

func stubEngineWithKey(url, key string) Engine {
	return newIntegrationEngine("google", 1, stubIntegration{url: url, key: key})
}
