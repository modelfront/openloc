package ai

import (
	"net/url"
	"slices"
	"strings"

	"openloc/internal/netguard"
)

// A Langdock connection's endpoint is the OpenAI route of one region, the one
// place the key may go; the integration derives the region's other routes
// from it.

// langdockHost is the only host a Langdock key is sent to.
const langdockHost = "api.langdock.com"

// LangdockRegions are the regions Langdock's OpenAI route takes.
var LangdockRegions = []string{"eu", "us", "ch", "global"}

// langdockVendorRouteRegions are the regions its Anthropic and Google routes
// take; they answer 400 for any other, so Claude and Gemini models run only
// there.
var langdockVendorRouteRegions = []string{"eu", "us"}

// langdockHasVendorRoutes reports whether a connection's region has the
// Anthropic and Google routes.
func langdockHasVendorRoutes(base string) bool {
	region := base[strings.LastIndex(base, "/")+1:]
	return slices.Contains(langdockVendorRouteRegions, region)
}

// langdockVendorRouteModel is the first model that needs the Anthropic or
// Google route (a Claude or Gemini model), or "" when none does.
func langdockVendorRouteModel(models []string) string {
	for _, m := range models {
		id := strings.ToLower(strings.TrimSpace(m))
		if strings.HasPrefix(id, "claude-") || strings.HasPrefix(id, "gemini-") {
			return m
		}
	}
	return ""
}

// LangdockEndpoint is the OpenAI route of region, or "" for an unknown region.
func LangdockEndpoint(region string) string {
	for _, r := range LangdockRegions {
		if r == region {
			return "https://" + langdockHost + "/openai/" + r
		}
	}
	return ""
}

// validateLangdockURL accepts a region endpoint, or in development a local
// stand-in whose path is a region route. Returns a client-safe message.
func validateLangdockURL(baseURL string) string {
	const msg = "Choose a Langdock region."
	for _, r := range LangdockRegions {
		if baseURL == LangdockEndpoint(r) {
			return ""
		}
	}
	u, err := url.Parse(baseURL)
	if err != nil || !netguard.DevMode() || !netguard.IsLocalhost(u.Hostname()) {
		return msg
	}
	for _, r := range LangdockRegions {
		if u.Path == "/openai/"+r {
			return ValidateBaseURL(baseURL)
		}
	}
	return msg
}
