package extsdk

import (
	"encoding/json"
	"strings"
)

// Engine capabilities. A zip has at most one of them; an ai_engine zip may
// also list qe or ape.
const (
	CapabilityMT = "mt_engine" // machine translation: translate, languages
	CapabilityAI = "ai_engine" // a language model: complete, models
)

// Engine function names.
const (
	// FuncTranslate and FuncComplete are exchanges: the module exports
	// <name>_request and <name>_response, and the host sends the one vendor
	// request between them (see ExchangeRequest).
	FuncTranslate = "translate"
	FuncComplete  = "complete"
	// FuncLanguages and FuncModels are calls, like check_key: the module asks
	// the vendor through http_request.
	FuncLanguages = "languages"
	FuncModels    = "models"
	// FuncCheckSettings is an optional call of an ai_engine: it checks saved
	// model settings against rules between two settings, which a ParamDef
	// cannot express. It makes no vendor request.
	FuncCheckSettings = "check_settings"
)

// RequestFunc is the export that builds the vendor request of an exchange.
func RequestFunc(name string) string { return name + "_request" }

// ResponseFunc is the export that reads the vendor answer of an exchange.
func ResponseFunc(name string) string { return name + "_response" }

// ExchangeRequest is the output of <name>_request: the one vendor request the
// host sends, through the same checks as http_request, and State, which the
// host hands to <name>_response unchanged. The module keeps nothing between
// the two: both may run in different sandboxes.
type ExchangeRequest struct {
	Request HTTPRequest     `json:"request"`
	State   json.RawMessage `json:"state,omitempty"`
}

// ExchangeResponse is the input of <name>_response. Response is the vendor's
// answer, its secrets removed; Response.Error is always empty, since the
// module is not called when the vendor did not answer.
type ExchangeResponse struct {
	State    json.RawMessage `json:"state,omitempty"`
	Response HTTPResponse    `json:"response"`
}

// Error kinds a module returns in Error. They say what the caller does next:
// auth marks the key as rejected, rate_limit and quota pause, blocked is the
// vendor refusing the content, provider is anything else.
const (
	ErrorAuth      = "auth"
	ErrorRateLimit = "rate_limit"
	ErrorQuota     = "quota"
	ErrorBlocked   = "blocked"
	ErrorProvider  = "provider"
)

// ErrorKinds lists every kind.
var ErrorKinds = []string{ErrorAuth, ErrorRateLimit, ErrorQuota, ErrorBlocked, ErrorProvider}

// Error is a structured error a function returns. Any other error reaches
// the host as plain text, and the host takes the kind from the vendor's
// status: 401 and 403 are auth, 429 rate_limit, the rest provider.
type Error struct {
	Kind    string `json:"kind"`
	Message string `json:"message"`
	// Code is the vendor's machine-readable error code ("insufficient_quota"),
	// empty when it gave none. Logs show it in place of the message, which
	// can echo the request.
	Code string `json:"code,omitempty"`
	// RetryAfterSeconds is the vendor's Retry-After, 0 when it gave none.
	RetryAfterSeconds int `json:"retry_after_seconds,omitempty"`
}

func (e *Error) Error() string { return e.Message }

// errorPrefix marks an Error in the text a module hands the host, so a
// vendor message that happens to be JSON is never read as one.
const errorPrefix = "extsdk-error:"

// EncodeError is the text a module returns for e.
func EncodeError(e *Error) string {
	b, err := json.Marshal(e)
	if err != nil {
		return e.Message
	}
	return errorPrefix + string(b)
}

// DecodeError reads an Error from a module's error text; ok is false for
// plain text or an unknown kind.
func DecodeError(s string) (e Error, ok bool) {
	raw, found := strings.CutPrefix(s, errorPrefix)
	if !found || json.Unmarshal([]byte(raw), &e) != nil {
		return Error{}, false
	}
	for _, k := range ErrorKinds {
		if e.Kind == k {
			return e, true
		}
	}
	return Error{}, false
}

// MT is the mt section of an mt_engine manifest.
type MT struct {
	// Tags is TagsXML when the vendor moves inline XML tags itself; empty
	// when the host masks them.
	Tags string `json:"tags,omitempty"`
	// Options are the engine options an engine of this integration saves.
	Options []ParamDef `json:"options,omitempty"`
}

// TagsXML is the MT.Tags value of a vendor that keeps inline XML tags.
const TagsXML = "xml"

// Text formats of a translate request.
const (
	FormatPlain = "plain"
	FormatXML   = "xml"
)

// TranslateRequest is the input of translate_request.
type TranslateRequest struct {
	Context Context `json:"context"`
	// Format is FormatXML only for an integration whose manifest declares
	// mt.tags "xml" and texts that carry tags.
	Format string   `json:"format"`
	Texts  []string `json:"texts"`
}

// TranslateResponse is the output of translate_response: one text per input
// text, in the same order.
type TranslateResponse struct {
	Texts []string `json:"texts"`
}

// LanguagesRequest is the input of languages.
type LanguagesRequest struct {
	Context Context `json:"context"`
}

// LanguagesResponse lists the vendor's language codes as the vendor writes
// them. An engine without languages accepts any language.
type LanguagesResponse struct {
	Sources []string `json:"sources"`
	Targets []string `json:"targets"`
}

// CompleteRequest is the input of complete_request: one request to a
// language model. The host builds the prompt; the module puts it into the
// vendor's wire format.
type CompleteRequest struct {
	Context Context `json:"context"`
	Model   string  `json:"model"`
	// BaseModel is the model behind a deployment the admin declared, empty
	// otherwise. Its parameters apply.
	BaseModel string `json:"base_model,omitempty"`
	System    string `json:"system"`
	// Document is the document context, sent as its own message before
	// User; empty when the run sends none. CacheDocument marks it as the
	// same on every request of the run, worth a cache mark.
	Document      string `json:"document,omitempty"`
	CacheDocument bool   `json:"cache_document,omitempty"`
	User          string `json:"user"`
	MaxTokens     int    `json:"max_tokens"`
	// Segments is how many segments User carries.
	Segments int `json:"segments"`
	// ModelSettings are the engine's saved model parameters, keyed by
	// ParamDef.Key.
	ModelSettings map[string]any `json:"model_settings,omitempty"`
	// Schema is the JSON schema of the answer; nil when the model gets none.
	Schema json.RawMessage `json:"schema,omitempty"`
}

// Finish reasons of a CompleteResponse.
const (
	FinishStop    = "stop"
	FinishLength  = "length"  // stopped at max_tokens: the text is cut off
	FinishBlocked = "blocked" // the vendor withheld the answer for its content
)

// CompleteResponse is the output of complete_response.
type CompleteResponse struct {
	Text   string `json:"text"`
	Finish string `json:"finish"`
	// Reason is the vendor's code for a blocked answer, never answer text.
	Reason string `json:"reason,omitempty"`
	Usage  Usage  `json:"usage"`
}

// Usage is the token count of one request, the vendor's way: Input includes
// the cached tokens.
type Usage struct {
	Input      int `json:"input"`
	Output     int `json:"output"`
	CacheRead  int `json:"cache_read,omitempty"`
	CacheWrite int `json:"cache_write,omitempty"`
}

// CheckSettingsRequest is the input of check_settings.
type CheckSettingsRequest struct {
	Model         string         `json:"model"`
	BaseModel     string         `json:"base_model,omitempty"`
	ModelSettings map[string]any `json:"model_settings"`
}

// CheckSettingsResponse is the output of check_settings: Message says, in
// the user's words, why the settings are refused; empty when they pass.
type CheckSettingsResponse struct {
	Message string `json:"message,omitempty"`
}

// ModelsRequest is the input of models.
type ModelsRequest struct {
	Context Context `json:"context"`
	// Deployments are the models the admin declared on the connection.
	Deployments []Deployment `json:"deployments,omitempty"`
}

// Deployment is a model an admin declared: its name at the vendor and the
// model behind it.
type Deployment struct {
	Name      string `json:"name"`
	BaseModel string `json:"base_model"`
}

// ModelsResponse is the output of models.
type ModelsResponse struct {
	Models []Model `json:"models"`
}

// Model is one model the vendor offers.
type Model struct {
	ID    string `json:"id"`
	Label string `json:"label,omitempty"`
	// Params are the parameters the model takes.
	Params []ParamDef `json:"params,omitempty"`
	// StructuredOutput says the model takes a JSON schema for its answer.
	StructuredOutput bool `json:"structured_output,omitempty"`
	// Chat says the model can serve the Assistant.
	Chat bool `json:"chat,omitempty"`
	// Defaults are the settings a new engine on this model starts with.
	Defaults map[string]any `json:"defaults,omitempty"`
	// Deprecated says the vendor retires the model: it is not offered for a
	// new engine, and an engine already on it keeps working.
	Deprecated bool `json:"deprecated,omitempty"`
}

// Parameter types of a ParamDef.
const (
	ParamNumber  = "number"
	ParamInteger = "integer"
	ParamBoolean = "boolean"
	ParamEnum    = "enum"
	ParamString  = "string"
)

// ParamDef describes one setting of an engine or a model: how the page shows
// it and how the host checks a saved value.
type ParamDef struct {
	Key         string        `json:"key"`
	Label       string        `json:"label"`
	Type        string        `json:"type"`
	Min         *float64      `json:"min,omitempty"`
	Max         *float64      `json:"max,omitempty"`
	Step        *float64      `json:"step,omitempty"`
	Options     []ParamOption `json:"options,omitempty"`
	Default     *float64      `json:"default,omitempty"`
	Description string        `json:"description"`
}

// ParamOption is one value of an enum parameter.
type ParamOption struct {
	Value string `json:"value"`
	Label string `json:"label"`
}
