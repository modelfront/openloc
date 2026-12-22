package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"openloc/internal/aiusage"
	"openloc/internal/jsonutil"
	"openloc/internal/llmdebug"
	"openloc/internal/logging"
	"openloc/internal/trialcredit"
)

// AI-as-MT: an AI engine as a machine translator. The pipeline wires
// TranslateBatch behind an mt.Engine adapter (internal/mt/llm.go) so an AI
// engine of type 'mt' can be assigned exactly like a classic MT engine. A
// batch of segments goes out per request, a bounded number at a time; each
// request is one call of the provider's integration (engine.go).

// llmConcurrency bounds parallel provider calls per run so a large file
// doesn't fan out hundreds of simultaneous requests (rate limits, cost
// spikes). It bounds concurrent *batches*, not segments.
const llmConcurrency = 5

// ProviderError is a provider-side failure (bad key, out of quota, rate
// limited, unreachable) from an AI translator call. It's carried up the stack
// so handlers can surface an actionable 4xx instead of an opaque 500 — the
// user needs to fix their key/billing, not file a bug. Kind classifies the
// failure for messaging; Detail is the provider's own reason when available;
// Code is the provider's machine-readable error code or type (for example
// "insufficient_quota"), empty when the body carries none.
type ProviderError struct {
	Provider string
	Status   int // 0 for network/transport failures
	Kind     string
	Detail   string
	Code     string
	// Model is the model whose own monthly limit refused a call
	// (ProviderErrKeyLimit); empty for the key's one limit.
	Model string
	// ModelOff marks a ProviderErrKeyLimit refusal of a Model the key's list
	// of models leaves out.
	ModelOff bool
	// TimedOut marks an unreachable call that ran past its deadline: the
	// provider took the request and did not answer in time, which a slow
	// connection or a slow first answer to a new request shape causes. A run
	// sends such a batch once more before giving up.
	TimedOut bool
}

const (
	ProviderErrAuth        = "auth"        // key rejected (401/403)
	ProviderErrQuota       = "quota"       // out of credit
	ProviderErrRateLimit   = "rate_limit"  // throttled (429)
	ProviderErrUnreachable = "unreachable" // transport failure
	ProviderErrProvider    = "provider"    // other non-2xx
	// ProviderErrBlocked is the provider refusing the request's content (a
	// blocked prompt, a stop that is not about one segment). It comes back
	// the same on every try, and the user fixes it (the instruction, the text,
	// the engine), so it is neither retried nor reported as a vendor fault.
	ProviderErrBlocked = "blocked"
	// ProviderErrKeyLimit is OpenLoc refusing the call: its key reached its
	// monthly token limit set on Integrations; nothing was sent.
	ProviderErrKeyLimit = "key_limit"
	// ProviderErrCredit is the trial AI credit not running the call: it is
	// off, used up or ended. Detail says which, in the user's words; nothing
	// was sent.
	ProviderErrCredit = "credit"
)

var _ logging.LogSafe = (*ProviderError)(nil)

// LogMessage implements logging.LogSafe. A provider's message text can echo
// the request, so a log gets the classification and the provider's error code.
// An unreachable provider's Detail is the Go transport error, which carries no
// response body, so it stays.
func (e *ProviderError) LogMessage() string {
	msg := fmt.Sprintf("%s provider %s (status %d)", e.Provider, e.Kind, e.Status)
	switch {
	case e.Kind == ProviderErrUnreachable && e.Detail != "":
		return msg + ": " + e.Detail
	case e.Code != "":
		return msg + ": code " + e.Code
	}
	return msg
}

// UserFixable reports whether the user fixes this in their vendor account (the
// key, the plan, the request rate). The other kinds are the vendor failing,
// which may be our integration, so they still reach error tracking.
func (e *ProviderError) UserFixable() bool {
	switch e.Kind {
	case ProviderErrRateLimit:
		// The trial AI credit's model account is ours.
		return e.Provider != trialcredit.Provider
	case ProviderErrAuth, ProviderErrQuota, ProviderErrBlocked, ProviderErrKeyLimit, ProviderErrCredit:
		return true
	}
	return false
}

// OutlastsRetry reports whether the failure stays until the user changes the
// key or the plan. A rate limit is the user's too, but it passes on its own.
func (e *ProviderError) OutlastsRetry() bool {
	switch e.Kind {
	case ProviderErrAuth, ProviderErrQuota, ProviderErrBlocked, ProviderErrKeyLimit, ProviderErrCredit:
		return true
	}
	return false
}

// KeyLimitError turns a refusal of the key's monthly limit
// (*aiusage.LimitError) into the ProviderError the callers handle; any other
// error comes back as it is.
func KeyLimitError(provider string, err error) error {
	var le *aiusage.LimitError
	if !errors.As(err, &le) {
		return err
	}
	detail := fmt.Sprintf("the key reached its monthly token limit (%d)", le.Limit)
	switch {
	case le.Off:
		detail = fmt.Sprintf("the model %s is off for the key", le.Model)
	case le.Model != "":
		detail = fmt.Sprintf("the key reached its monthly token limit for %s (%d)", le.Model, le.Limit)
	}
	return &ProviderError{Provider: provider, Kind: ProviderErrKeyLimit, Detail: detail, Model: le.Model, ModelOff: le.Off}
}

func (e *ProviderError) Error() string {
	if e.Detail != "" {
		return fmt.Sprintf("%s provider %s (status %d): %s", e.Provider, e.Kind, e.Status, e.Detail)
	}
	return fmt.Sprintf("%s provider %s (status %d)", e.Provider, e.Kind, e.Status)
}

// TranslateConfig is everything needed to run one AI-as-MT batch.
type TranslateConfig struct {
	// TenantID is the organization the run belongs to: its integration
	// sandboxes and its model list serve the run.
	TenantID int64
	Provider string // openai | claude | azure | gemini | langdock | ext:<id> with ai_engine
	Model    string // provider model id (an Azure deployment name)
	// BaseModel is the OpenAI model an Azure deployment runs. It decides the
	// request parameters and schema support; empty for every other vendor.
	BaseModel  string
	APIKey     string
	BaseURL    string // optional provider base URL override
	PromptText string // the engine prompt's instruction text (system prompt)
	SourceLang string
	TargetLang string
	// Settings are the provider config's tunable request parameters
	// (ai_engine_rows.settings). Nil = provider defaults.
	Settings Settings
	// SegmentContext is the optional per-segment context the prompt switched
	// on, in segmentprompt's key vocabulary. The contract describes exactly
	// these and no more.
	SegmentContext []string
	// Tagged marks the batch as carrying inline tag chips, which adds the tag
	// contract to the system prompt. Per-request, not per-engine: one file mixes
	// tagged and untagged segments.
	Tagged bool
	// Vars fill the project and file tokens of PromptText.
	Vars PromptVars
	// Document is the read-only context sent beside each batch.
	Document Document
	// SchemaEnforced says the model takes the answer's JSON schema, so the
	// prompt need not spell the format out. TranslateBatch sets it from the
	// model list; the prompt preview sets it itself.
	SchemaEnforced bool
}

// TranslateInput is one segment to translate. Content is the rendered segment
// prompt; empty falls back to the raw source Text, which is what
// engines without a segment prompt get.
type TranslateInput struct {
	ID   string
	Text string
	// Content is the rendered segment prompt as JSON.
	// Nil means the engine row has no segment prompt — the bare source text is
	// sent instead.
	Content json.RawMessage
}

// TranslateResult is one segment's MT output: the translation, and nothing
// else. An MT prompt's output mode declares no comments (MODE_FLAGS.mt).
type TranslateResult struct {
	Text string
}

// Translator runs AI-as-MT batches. Injected (rather than a package function)
// so the pipeline can swap a fake in tests without hitting a real provider.
type Translator interface {
	TranslateBatch(ctx context.Context, cfg TranslateConfig, rows []TranslateInput) ([]TranslateResult, error)
}

// EngineClient is the production Translator and Predictor: each request is
// one call of the provider's integration.
type EngineClient struct {
	engines Engines
	models  ModelInfo
	// callTimeout is the per-request deadline; nil means callTimeout, the
	// package function. Tests shorten it.
	callTimeout func(segments int, withContext bool) time.Duration
	usage       aiusage.Recorder     // nil = accounting off (tests, chat previews)
	limits      *aiusage.Limiter     // nil = no monthly key limits
	credit      *trialcredit.Service // nil = no trial AI credit
}

// ModelInfo says whether a run's model takes the answer's JSON schema.
// *Catalog implements it.
type ModelInfo interface {
	SchemaEnforced(ctx context.Context, tenantID int64, provider, model, baseModel string) bool
}

// ErrNotLanguageModel is the refusal of a provider that is no language model
// for the organization, such as its own integration after an update dropped
// ai_engine. No retry fixes it: the engine needs another provider.
var ErrNotLanguageModel = errors.New("not a language model")

// requireLanguageModel refuses a provider that is no language model for
// tenantID (ErrNotLanguageModel): neither a pre-installed one nor the
// organization's own ai_engine integration. A failed lookup comes back
// wrapped, so a missing integration still reads as extension.ErrNotInstalled.
func (t *EngineClient) requireLanguageModel(ctx context.Context, tenantID int64, provider, refusal string) error {
	if CanMachineTranslate(provider) || provider == trialcredit.Provider {
		return nil
	}
	if t.engines != nil {
		ok, err := t.engines.IsOwnLanguageModel(ctx, tenantID, provider)
		if err != nil {
			return fmt.Errorf("provider %q: %w", provider, err)
		}
		if ok {
			return nil
		}
	}
	return fmt.Errorf("provider %q %s: %w", provider, refusal, ErrNotLanguageModel)
}

func NewEngineClient(engines Engines, models ModelInfo) *EngineClient {
	return &EngineClient{engines: engines, models: models}
}

// WithUsageRecorder turns on token accounting.
func (t *EngineClient) WithUsageRecorder(r aiusage.Recorder) *EngineClient {
	t.usage = r
	return t
}

// WithKeyLimits refuses calls on a key at its monthly token limit.
func (t *EngineClient) WithKeyLimits(l *aiusage.Limiter) *EngineClient {
	t.limits = l
	return t
}

// WithCredit runs engines whose provider is the trial AI credit.
func (t *EngineClient) WithCredit(c *trialcredit.Service) *EngineClient {
	t.credit = c
	return t
}

// recordUsage is a no-op when accounting is off, so the call sites stay flat.
func (t *EngineClient) recordUsage(ctx context.Context, provider, model string, u aiusage.Usage) {
	if t.usage != nil {
		t.usage.Record(ctx, provider, model, u)
	}
}

// schemaEnforced reports whether the run's model takes the answer's JSON
// schema; false with no model list.
func (t *EngineClient) schemaEnforced(ctx context.Context, tenantID int64, provider, model, baseModel string) bool {
	return t.models != nil && t.models.SchemaEnforced(ctx, tenantID, provider, model, baseModel)
}

// TranslateBatch translates rows in order, preserving index alignment (result
// i is the translation of rows i). Blank inputs pass through as empty and are
// never sent. The first provider error aborts everything.
//
// Rows are chunked into batch-sized provider requests (batchlimits.go) and
// matched back by id. A segment the model omitted is retried once on its own;
// if it's still missing the result stays empty, and the pipeline skips the row
// rather than writing a blank translation over it.
func (t *EngineClient) TranslateBatch(ctx context.Context, cfg TranslateConfig, rows []TranslateInput) ([]TranslateResult, error) {
	if err := t.requireLanguageModel(ctx, cfg.TenantID, cfg.Provider, "cannot be used as an AI translator"); err != nil {
		return nil, err
	}
	out := make([]TranslateResult, len(rows))
	pos := make(map[string]int, len(rows))
	items := make([]batchItem, 0, len(rows))
	for i, r := range rows {
		if strings.TrimSpace(r.Text) == "" {
			continue
		}
		items = append(items, batchItem{ID: r.ID, Content: translateContent(r)})
		pos[r.ID] = i
	}
	if len(items) == 0 {
		return out, nil
	}

	cfg.SchemaEnforced = t.schemaEnforced(ctx, cfg.TenantID, cfg.Provider, cfg.Model, cfg.BaseModel)
	system := systemPrompt(cfg)
	cc := callConfig{
		tenantID: cfg.TenantID, provider: cfg.Provider, model: cfg.Model, baseModel: cfg.BaseModel, apiKey: cfg.APIKey,
		baseURL: cfg.BaseURL, kind: llmdebug.KindMT, mode: ModeMT, settings: cfg.Settings, document: cfg.Document,
	}
	// A placeholder translation is refused, and so asked for again.
	apply := func(item batchItem, raw json.RawMessage) bool {
		i := pos[item.ID]
		res, ok := parseTargetOutput(string(raw))
		if !ok || placeholderText(rows[i].Text, res.Text) {
			return false
		}
		out[i] = res
		return true
	}

	missing, err := t.runBatches(ctx, cc, system, chunkBatches(items, batchItemContent, cfg.Settings.batchLimits()), apply)
	if err != nil {
		return nil, err
	}
	if len(missing) > 0 {
		retry := make([][]batchItem, 0, len(missing))
		for _, m := range missing {
			retry = append(retry, []batchItem{m.item})
		}
		// Still-missing segments keep their zero TranslateResult — an empty
		// Text tells saveMTChunk to leave the row untranslated instead of
		// marking it done with blank content.
		rcc := cc
		rcc.retry = true
		if _, err := t.runBatches(ctx, rcc, system, retry, apply); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// translateContent is the per-segment user body: the rendered segment prompt
// when the engine row has one, else the bare source text.
func translateContent(r TranslateInput) json.RawMessage {
	if len(r.Content) > 0 {
		return r.Content
	}
	// No segment prompt: the source text under its own key, so every segment is
	// the same flat object whether or not a prompt chose extra context. A bare
	// string would have no name to flatten under and would be dropped.
	out, err := jsonutil.MarshalNoEscape(map[string]string{"source": r.Text})
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return out
}

// parseTargetOutput extracts the translation from one per-segment object.
// Expected shape is {"target": string}; tolerates fences/preamble via
// extractJSONObject. A reply that is not JSON at all is taken as the
// translation itself: a chatty model should still translate rather than fail
// the batch. A JSON reply without a string "target" (malformed, cut off, or
// another shape) is no answer.
func parseTargetOutput(raw string) (TranslateResult, bool) {
	if payload := extractJSONObject(raw); payload != "" {
		var p struct {
			Target *string `json:"target"`
		}
		if json.Unmarshal([]byte(payload), &p) == nil && p.Target != nil {
			return TranslateResult{Text: strings.TrimSpace(*p.Target)}, true
		}
	}
	if looksLikeJSON(raw) {
		return TranslateResult{}, false
	}
	return TranslateResult{Text: strings.TrimSpace(raw)}, true
}

// looksLikeJSON reports whether raw, past a markdown fence, is JSON or the
// start of a JSON object or array of objects: `{"` or `[{"`, spaces allowed
// between. A reply that opens with a placeholder (`{name} éléments`,
// `[{0}] éléments`) or a bracketed tag (`[Draft] rapport`) is plain text.
func looksLikeJSON(raw string) bool {
	s := strings.TrimSpace(raw)
	if strings.HasPrefix(s, "```") {
		s = strings.TrimPrefix(s, "```")
		if nl := strings.IndexByte(s, '\n'); nl >= 0 {
			s = s[nl+1:]
		} else {
			s = ""
		}
		s = strings.TrimSpace(strings.TrimSuffix(strings.TrimSpace(s), "```"))
	}
	if len(s) < 2 || (s[0] != '{' && s[0] != '[') {
		return false // a bare "2024" is valid JSON, and a fine translation
	}
	if json.Valid([]byte(s)) {
		return true
	}
	next := strings.TrimLeft(s[1:], " \t\r\n")
	if s[0] == '[' {
		if !strings.HasPrefix(next, "{") {
			return false
		}
		next = strings.TrimLeft(next[1:], " \t\r\n")
	}
	return strings.HasPrefix(next, `"`)
}

// callConfig is the provider-agnostic config for one completion call —
// shared by translate (AI-as-MT) and predict (LLM QE+APE). kind labels the
// call in the LLM log (llmdebug.Kind*). maxTokens is the output cap sized for
// the batch's answer; 0 uses the single-response default.
type callConfig struct {
	tenantID                               int64
	provider, model, apiKey, baseURL, kind string
	// baseModel is the OpenAI model behind an Azure deployment.
	baseModel string
	// mode is the output mode the reply must satisfy (ModeMT / ModeQE /
	// ModeAPE). It selects the JSON schema sent to the provider. Carried
	// separately from kind: kind labels the call for the debug recorder, and
	// what goes on the wire must not depend on a logging concern.
	mode      string
	maxTokens int
	settings  Settings

	// How the request came to be, for the debug feed only — never on the wire.
	// A reader looking at a 1-segment request next to a 10-segment one needs to
	// know whether it is the tail of a file, a segment too long to travel with
	// others, or a retry of one the model skipped. segments answers the first
	// two, retry the third.
	segments int
	retry    bool

	// document is the run's read-only context; each batch gets its share.
	document Document
}

// systemPrompt combines the engine's instruction text with the batched MT
// output contract. The prompt
// editor previews the same contract by asking the server to assemble it
// (internal/aiprompt preview), so there is no second copy.
func systemPrompt(cfg TranslateConfig) string {
	return translateInstruction(cfg) + translateSuffix(cfg)
}

// translateInstruction is the tenant's own text with the language tokens
// resolved, or the built-in stand-in when an engine carries none.
func translateInstruction(cfg TranslateConfig) string {
	instruction := strings.TrimSpace(cfg.PromptText)
	if instruction == "" {
		instruction = "You are a professional translator."
	}
	return substituteVariables(instruction, cfg.SourceLang, cfg.TargetLang, cfg.Vars)
}

// translateSuffix is everything the platform appends to the instruction: the
// batched output contract. The language pair is named by the instruction
// itself, through the <source_lang> / <target_lang> tokens. Split out so the prompt
// preview (internal/aiprompt) can show the appended half on its own — the UI
// marks it read-only, since a tenant cannot change it.
func translateSuffix(cfg TranslateConfig) string {
	formats := translateFormats(cfg)
	return formats.OutputFormat
}

func translateFormats(cfg TranslateConfig) promptFormats {
	return batchFormats(
		`"target": string`,
		cfg.SchemaEnforced, cfg.Document.active())
}
