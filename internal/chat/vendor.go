package chat

import (
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"

	"openloc/internal/ai"
)

// Vendor wire knowledge the Assistant's own adapters need: how to
// authenticate to an endpoint, which request field caps output, which vendor
// a model id belongs to, and how a vendor says "out of credit".

// geminiBaseURL is the Gemini API host for a Google AI Studio key.
const geminiBaseURL = "https://generativelanguage.googleapis.com"

// defaultGeminiModel is the model used when the Assistant has none chosen.
const defaultGeminiModel = "gemini-2.5-flash"

// currentClaude is the generation a Claude id with no version number is taken
// to be: above every capability the Assistant tests for.
const currentClaude = 5.5

// azureHostSuffixes are the Azure OpenAI resource host names.
var azureHostSuffixes = []string{".openai.azure.com", ".services.ai.azure.com"}

// isAzureEndpoint reports whether rawURL is an Azure OpenAI or Foundry
// resource. It matches on the parsed host, never the raw string, so a URL with
// the suffix in its query cannot pass.
func isAzureEndpoint(rawURL string) bool {
	u, err := url.Parse(rawURL)
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	for _, suffix := range azureHostSuffixes {
		if strings.HasSuffix(host, suffix) {
			return true
		}
	}
	return false
}

// setOpenAIAuth applies key auth for an OpenAI-shaped endpoint: a bearer
// token, plus the `api-key` header on Azure hosts, which accept either.
func setOpenAIAuth(req *http.Request, apiKey, base string) {
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if isAzureEndpoint(base) {
		req.Header.Set("api-key", apiKey)
	}
}

// langdockAnthropicBase turns a Langdock connection's OpenAI route into the
// same region's Anthropic route.
func langdockAnthropicBase(base string) string { return langdockRoute(base, "anthropic") }

// langdockGoogleBase turns a Langdock connection's OpenAI route into the same
// region's Google route, which speaks Google's own Gemini API.
func langdockGoogleBase(base string) string { return langdockRoute(base, "google") }

// langdockRoute swaps the vendor segment of a Langdock region route.
func langdockRoute(base, vendor string) string {
	i := strings.LastIndex(base, "/openai/")
	if i < 0 {
		return base
	}
	return base[:i] + "/" + vendor + "/" + base[i+len("/openai/"):]
}

var (
	// openAIAllowPrefixes are the OpenAI id families that generate text.
	openAIAllowPrefixes = []string{"gpt-", "o1", "o3", "o4", "chatgpt-"}
	// oSeries matches OpenAI's o-series reasoning line (o1, o3, o4-mini).
	oSeries = regexp.MustCompile(`^o\d`)
	// datedSuffix matches a snapshot date at the end of an id.
	datedSuffix = regexp.MustCompile(`-(\d{4}-\d{2}-\d{2}|\d{8})$`)
	// geminiDenyMarkers mark Gemini models that do not generate text.
	geminiDenyMarkers = []string{"embedding", "image", "tts", "audio", "live", "computer-use", "robotics", "aqa"}
)

// baseModelID unwraps an OpenAI fine-tune id (`ft:<base>:<org>::<id>`) to its
// base model and returns other ids unchanged.
func baseModelID(id string) string {
	rest, ok := strings.CutPrefix(id, "ft:")
	if !ok {
		return id
	}
	if i := strings.Index(rest, ":"); i > 0 {
		return rest[:i]
	}
	return rest
}

// gptGeneration reads the number after "gpt-": 4 from "gpt-4o", 5.6 from
// "gpt-5.6-mini". It is 0 for an id that is not gpt-N.
func gptGeneration(id string) float64 {
	rest, ok := strings.CutPrefix(id, "gpt-")
	if !ok {
		return 0
	}
	seg, _, _ := strings.Cut(rest, "-")
	n, err := strconv.ParseFloat(strings.TrimRight(seg, "abcdefghijklmnopqrstuvwxyz"), 64)
	if err != nil {
		return 0
	}
	return n
}

// isOpenAIReasoning reports whether an OpenAI model is a reasoning model
// (the o-series and GPT-5 and later), which rejects `max_tokens`.
func isOpenAIReasoning(model string) bool {
	base := strings.ToLower(baseModelID(strings.TrimSpace(model)))
	if !hasAnyPrefix(base, openAIAllowPrefixes) {
		return false
	}
	return oSeries.MatchString(base) || gptGeneration(base) >= 5
}

// openAIMaxTokensField is the request field that caps output for a model.
// Reasoning models and Langdock take `max_completion_tokens`; every other
// OpenAI model takes `max_tokens`.
func openAIMaxTokensField(provider, model string) string {
	if provider == ai.ProviderLangdock || (provider == ai.ProviderOpenAI && isOpenAIReasoning(model)) {
		return "max_completion_tokens"
	}
	return "max_tokens"
}

func hasAnyPrefix(s string, prefixes []string) bool {
	for _, p := range prefixes {
		if strings.HasPrefix(s, p) {
			return true
		}
	}
	return false
}

// isGeminiTextModel reports whether a lower-cased id is a Gemini text model
// of generation 2.5 or later.
func isGeminiTextModel(base string) bool {
	rest, ok := strings.CutPrefix(base, "gemini-")
	if !ok {
		return false
	}
	for _, m := range geminiDenyMarkers {
		if strings.Contains(base, m) {
			return false
		}
	}
	seg, _, _ := strings.Cut(rest, "-")
	v, err := strconv.ParseFloat(seg, 64)
	return err == nil && v >= 2.5
}

// providerForModelID names the vendor a model id belongs to, or "" when no
// vendor claims that shape.
func providerForModelID(id string) string {
	base := strings.ToLower(baseModelID(strings.TrimSpace(id)))
	switch {
	case hasAnyPrefix(base, openAIAllowPrefixes):
		return ai.ProviderOpenAI
	case strings.HasPrefix(base, "claude-"):
		return ai.ProviderClaude
	case isGeminiTextModel(base):
		return ai.ProviderGemini
	}
	return ""
}

// claudeVersion reads the generation out of a Claude model id: 5 from
// "claude-opus-5", 4.8 from "claude-opus-4-8", 3.5 from
// "claude-3-5-sonnet-20241022". An id with no version counts as current.
func claudeVersion(id string) float64 {
	if loc := datedSuffix.FindStringIndex(id); loc != nil {
		id = id[:loc[0]]
	}
	var nums []float64
	for _, part := range strings.Split(id, "-") {
		if n, err := strconv.ParseFloat(part, 64); err == nil {
			nums = append(nums, n)
		}
	}
	switch len(nums) {
	case 0:
		return currentClaude
	case 1:
		return nums[0]
	default:
		return nums[0] + nums[1]/10
	}
}

// newestSonnet returns the Sonnet with the highest generation in models, or ""
// when there is none. Equal generations keep the earlier model.
func newestSonnet(models []ai.Model) string {
	best, bestVersion := "", 0.0
	for _, m := range models {
		if !strings.Contains(m.ID, "sonnet") {
			continue
		}
		if v := claudeVersion(m.ID); best == "" || v > bestVersion {
			best, bestVersion = m.ID, v
		}
	}
	return best
}

// geminiZeroQuota is how Gemini says that the plan has no quota at all for a
// model ("limit: 0"), with the 429 it also gives for too many requests.
var geminiZeroQuota = regexp.MustCompile(`limit: 0([^.\d]|$)`)

// quotaExhausted reports whether a 429's body says that the account cannot run
// the model until its plan or billing changes: waiting does not help.
func quotaExhausted(body string) bool {
	body = strings.ToLower(body)
	return strings.Contains(body, "insufficient_quota") || strings.Contains(body, "credit_balance_exhausted") ||
		geminiZeroQuota.MatchString(body)
}

// outOfCredit reports whether a provider error means the account has no
// credit left: OpenAI's quota codes, Gemini's 402, or Anthropic's 400 whose
// message is the only signal.
func outOfCredit(status int, code, message string) bool {
	switch code {
	case "insufficient_quota", "credit_balance_exhausted":
		return true
	}
	if status == http.StatusPaymentRequired {
		return true
	}
	return status == http.StatusBadRequest && strings.Contains(strings.ToLower(message), "credit balance is too low")
}
