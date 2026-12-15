package mt

import (
	"context"
	"errors"
	"fmt"
	"time"

	"openloc/internal/extension"
	"openloc/internal/langcode"
	"openloc/pkg/extsdk"
)

// mtTimeout bounds one Translate call to an integration: the host runs the
// vendor request under the caller's deadline, and a large batch on a slow
// self-hosted vendor takes minutes. Don't shorten it to catch hangs: those
// come from tag transfer, not the network.
const mtTimeout = 5 * time.Minute

// Integration is one MT integration bound to an organization, a key and an
// engine's options (implemented by *extension.MTEngine).
type Integration interface {
	// TagsXML reports whether the vendor moves inline XML tags itself.
	TagsXML() bool
	// Endpoint is the address the integration reaches.
	Endpoint() string
	Translate(ctx context.Context, sourceLang, targetLang, format string, texts []string) ([]string, error)
	// Languages reads the vendor's codes; extension.ErrNoFunction means the
	// integration publishes none.
	Languages(ctx context.Context) (extsdk.LanguagesResponse, error)
}

// Integrations binds the MT integration behind a provider id for an
// organization (FromExtensions in production).
type Integrations interface {
	MTIntegration(ctx context.Context, tenantID int64, provider, apiKey, apiURL string, options map[string]any) (Integration, error)
}

// FromExtensions reads MT integrations from the integration service.
func FromExtensions(svc *extension.Service) Integrations { return extensionIntegrations{svc: svc} }

type extensionIntegrations struct{ svc *extension.Service }

func (x extensionIntegrations) MTIntegration(ctx context.Context, tenantID int64, provider, apiKey, apiURL string, options map[string]any) (Integration, error) {
	e, err := x.svc.MTEngine(ctx, tenantID, provider, extension.Secrets{Token: apiKey}, apiURL, options)
	if err != nil {
		return nil, err
	}
	return e, nil
}

// NewIntegration builds the engine for an engine row: provider is its type
// (a built-in id such as "deepl", or "ext:<id>"), apiKey and apiURL its
// credential, options its stored request options. A tag-preserving engine is
// returned when the integration moves inline tags itself. With no
// integrations wired the error wraps extension.ErrNotConfigured.
func NewIntegration(ctx context.Context, integrations Integrations, tenantID int64, provider, apiKey, apiURL string, options map[string]any) (Engine, error) {
	if integrations == nil {
		return nil, fmt.Errorf("%s: %w", provider, extension.ErrNotConfigured)
	}
	in, err := integrations.MTIntegration(ctx, tenantID, provider, apiKey, apiURL, options)
	if err != nil {
		return nil, fmt.Errorf("%s: %w", provider, err)
	}
	return newIntegrationEngine(provider, tenantID, in), nil
}

func newIntegrationEngine(provider string, tenantID int64, in Integration) Engine {
	e := integrationEngine{provider: provider, tenantID: tenantID, in: in}
	if in.TagsXML() {
		return taggedIntegrationEngine{e}
	}
	return e
}

// integrationEngine is an MT engine that calls an integration.
type integrationEngine struct {
	provider string
	tenantID int64
	in       Integration
}

// taggedIntegrationEngine is an integrationEngine whose vendor keeps inline
// XML tags; the pipeline finds the capability by type.
type taggedIntegrationEngine struct{ integrationEngine }

var (
	_ LanguageLister      = integrationEngine{}
	_ TagPreservingEngine = taggedIntegrationEngine{}
)

// Name is the provider id: the language cache, the logs and the failure
// messages key on it.
func (e integrationEngine) Name() string { return e.provider }

func (e integrationEngine) Translate(ctx context.Context, req TranslateRequest) ([]TranslateResult, error) {
	return e.translate(ctx, req, extsdk.FormatPlain)
}

// TranslateTagged sends texts that may carry inline XML tags; the vendor
// places the tags in its translation.
func (e taggedIntegrationEngine) TranslateTagged(ctx context.Context, req TranslateRequest) ([]TranslateResult, error) {
	return e.translate(ctx, req, extsdk.FormatXML)
}

func (e integrationEngine) translate(ctx context.Context, req TranslateRequest, format string) ([]TranslateResult, error) {
	callCtx, cancel := context.WithTimeout(ctx, mtTimeout)
	defer cancel()
	texts, err := e.in.Translate(callCtx, req.SourceLang, req.TargetLang, format, req.Texts)
	if err != nil {
		return nil, integrationError(ctx, callCtx, e.provider, err)
	}
	out := make([]TranslateResult, len(texts))
	for i, t := range texts {
		out[i] = TranslateResult{Text: t}
	}
	return out, nil
}

// LanguageEndpoint is the address the list comes from. An organization's own
// integration is that organization's code, so its list is never shared with
// another organization reaching the same address.
func (e integrationEngine) LanguageEndpoint() string {
	if _, own := extension.IDFromProvider(e.provider); own {
		return fmt.Sprintf("%s (organization %d)", e.in.Endpoint(), e.tenantID)
	}
	return e.in.Endpoint()
}

// FetchLanguages reads the vendor's codes, normalized, each list with the
// base codes of its regional ones.
func (e integrationEngine) FetchLanguages(ctx context.Context) (Catalog, error) {
	res, err := e.in.Languages(ctx)
	if errors.Is(err, extension.ErrNoFunction) {
		return Catalog{}, errNoCatalog
	}
	if err != nil {
		return Catalog{}, fmt.Errorf("%s: languages: %w", e.provider, err)
	}
	sources, err := languageList(e.provider, "source", res.Sources)
	if err != nil {
		return Catalog{}, err
	}
	targets, err := languageList(e.provider, "target", res.Targets)
	if err != nil {
		return Catalog{}, err
	}
	return Catalog{Sources: withBaseCodes(sources), Targets: withBaseCodes(targets)}, nil
}

// languageList normalizes one list of vendor codes, refusing a list or a code
// too long to be real. Names come from CLDR, since a vendor sends codes only.
func languageList(provider, side string, codes []string) ([]LanguageInfo, error) {
	if len(codes) > maxLanguageEntries {
		return nil, fmt.Errorf("%s: %s list declares %d languages, refusing above %d", provider, side, len(codes), maxLanguageEntries)
	}
	out := make([]LanguageInfo, 0, len(codes))
	seen := make(map[string]bool, len(codes))
	for _, raw := range codes {
		code, ok := normalizeCode(raw)
		if !ok {
			return nil, fmt.Errorf("%s: %s list carries a code of %d characters, refusing above %d", provider, side, len(raw), maxLanguageCodeLen)
		}
		if seen[code] {
			continue
		}
		seen[code] = true
		out = append(out, LanguageInfo{Code: code, Name: langcode.Label(code)})
	}
	return out, nil
}
