package extension

import (
	"context"
	"errors"
	"fmt"
	"slices"

	"openloc/pkg/extsdk"
)

// ErrNotMTEngine means the integration behind a provider is no MT engine.
var ErrNotMTEngine = errors.New("the integration is not a machine translation engine")

// MTEngine is one MT integration bound to an organization, a key and an
// engine's options, ready to translate.
type MTEngine struct {
	svc      *Service
	inst     Installed
	tenantID int64
	secrets  Secrets
	baseURL  string
	options  map[string]any
}

// MTEngine binds the MT integration behind provider for tenantID: a
// pre-installed one for a built-in provider id, the organization's own for
// an "ext:" provider. baseURL is the key's connection URL, or for a
// deployment address (extsdk.SourceDeployment) the engine's own address.
func (s *Service) MTEngine(ctx context.Context, tenantID int64, provider string, sec Secrets, baseURL string, options map[string]any) (*MTEngine, error) {
	inst, err := s.resolve(ctx, tenantID, provider)
	if err != nil {
		return nil, err
	}
	if !HasCapability(inst.Manifest, extsdk.CapabilityMT) {
		return nil, fmt.Errorf("integration %s: %w", inst.Row.ExtID, ErrNotMTEngine)
	}
	return &MTEngine{svc: s, inst: inst, tenantID: tenantID, secrets: sec.trimmed(), baseURL: s.baseURL(inst, baseURL), options: options}, nil
}

// resolve finds the integration behind provider: an organization's own for
// an "ext:" provider, else the pre-installed one with that id.
func (s *Service) resolve(ctx context.Context, tenantID int64, provider string) (Installed, error) {
	if _, ok := IDFromProvider(provider); ok {
		return s.GetByProvider(ctx, tenantID, provider)
	}
	si, err := s.GetServerExtension(ctx, provider)
	if err != nil {
		return Installed{}, err
	}
	return si.installed(), nil
}

// TagsXML reports whether the vendor moves inline XML tags itself.
func (e *MTEngine) TagsXML() bool {
	return e.inst.Manifest.MT != nil && e.inst.Manifest.MT.Tags == extsdk.TagsXML
}

// Endpoint is the address the engine reaches, the key of its cached
// language list.
func (e *MTEngine) Endpoint() string { return e.baseURL }

func (e *MTEngine) context(sourceLang, targetLang string) extsdk.Context {
	c := callContext(sourceLang, targetLang, e.baseURL)
	c.Options = e.options
	c.KeyHint = keyHint(e.inst, e.secrets)
	return c
}

func (e *MTEngine) call(fn string, input any) Call {
	c := e.svc.call(e.inst, fn, e.secrets, e.baseURL, input)
	c.TenantID = e.tenantID
	return c
}

// Translate translates texts in batches of the manifest's batch_size, one
// exchange each. The result has one text per input text, in order. format
// is extsdk.FormatXML only for an engine with TagsXML.
func (e *MTEngine) Translate(ctx context.Context, sourceLang, targetLang, format string, texts []string) ([]string, error) {
	if format == extsdk.FormatXML && !e.TagsXML() {
		return nil, fmt.Errorf("integration %s does not take tagged text", e.inst.Row.ExtID)
	}
	out := make([]string, 0, len(texts))
	for batch := range slices.Chunk(texts, e.inst.Manifest.Limits.BatchSize) {
		var res extsdk.TranslateResponse
		err := e.svc.rt.Exchange(ctx, e.call(extsdk.FuncTranslate, extsdk.TranslateRequest{
			Context: e.context(sourceLang, targetLang), Format: format, Texts: batch,
		}), &res)
		if err != nil {
			return nil, err
		}
		if len(res.Texts) != len(batch) {
			return nil, &CallError{Kind: extsdk.ErrorProvider,
				Msg: fmt.Sprintf("integration %s returned %d texts for %d", e.inst.Row.ExtID, len(res.Texts), len(batch))}
		}
		out = append(out, res.Texts...)
	}
	return out, nil
}

// Languages reads the vendor's language codes. ErrNoFunction means the
// engine takes any language.
func (e *MTEngine) Languages(ctx context.Context) (extsdk.LanguagesResponse, error) {
	var out extsdk.LanguagesResponse
	err := e.svc.rt.Invoke(ctx, e.call(extsdk.FuncLanguages, extsdk.LanguagesRequest{Context: e.context("", "")}), &out)
	return out, err
}
