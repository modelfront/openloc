package featureuse

import (
	"slices"
	"strings"
	"testing"
)

// Every feature a route can map to is in the report's list, so the report
// never names a feature the list does not.
func TestEveryMappedFeatureIsListed(t *testing.T) {
	for name, m := range map[string]map[string]string{"topFeature": topFeature, "subFeature": subFeature} {
		for seg, f := range m {
			if !slices.Contains(features, f) {
				t.Errorf("%s[%q] = %q, not in features", name, seg, f)
			}
		}
	}
	if !slices.Contains(features, API) || !slices.Contains(features, MCP) {
		t.Error("features misses the API or MCP")
	}
	for c := range containers {
		if _, ok := topFeature[c]; !ok {
			t.Errorf("container %q has no feature of its own", c)
		}
	}
}

func TestOf(t *testing.T) {
	for pattern, want := range map[string]string{
		"/api/projects/":                                     Projects,
		"/api/projects/{projectID}/settings":                 Projects,
		"/api/projects/{projectID}/files/{fileID}/xml-limit": Files,
		"/api/projects/{projectID}/editor/rows":              Editor,
		"/api/projects/{projectID}/editor/qa-report":         QA,
		"/api/projects/{projectID}/pretranslate":             MT,
		"/api/projects/{projectID}/tms/detach":               TM,
		"/api/projects/{projectID}/views/preview":            Views,
		"/api/jobs/{jobID}/mt-apply":                         MT,
		"/api/jobs/{jobID}/translations/confirm":             Editor,
		"/api/jobs/{jobID}/workflow/steps/{stepID}/parts":    Workflows,
		"/api/jobs/{jobID}/complete":                         Projects,
		"/api/files/{fileID}/download":                       Files,
		"/api/files/{fileID}/segments/":                      Editor,
		"/api/translations/{translationID}/qa":               QA,
		"/api/translations/{translationID}/comments/":        Editor,
		"/api/tms/{tmID}/find-replace":                       TM,
		"/api/terminology/{baseID}/concepts":                 Terms,
		"/api/ai/prompts/":                                   AISteps,
		"/api/ai/vendors/{provider}/tokens":                  Integrations,
		"/api/ai/extensions/":                                Integrations,
		"/api/ai/extensions/{extID}/icon":                    Integrations,
		"/api/chat/conversations":                            Assistant,
		"/api/v1/projects/":                                  API,
		"/api/v1/jobs/{jobID}/segments":                      API,
	} {
		if got := Of("GET", pattern); got != want {
			t.Errorf("Of(GET %q) = %q, want %q", pattern, got, want)
		}
	}
}

// A route no feature covers is not counted: sign-in, members, settings, the
// docs, and anything outside /api.
func TestOf_UnknownRouteIsIgnored(t *testing.T) {
	for _, pattern := range []string{
		"/api/auth/me", "/api/members/{userID}/role", "/api/org/settings", "/api/docs/*",
		"/api/notifications/", "/api/store-terms", "/api/v1x", "/mcp", "/version", "", "/api/",
	} {
		if got := Of("GET", pattern); got != "" {
			t.Errorf("Of(GET %q) = %q, want no feature", pattern, got)
		}
	}
}

// A background call counts nothing, with or without chi's trailing slash,
// while the same route under another method, or a route next to it, still
// counts. Each listed route has a feature, so the list leaves out real ones.
func TestOf_BackgroundCallsCountNothing(t *testing.T) {
	for call := range background {
		method, pattern, _ := strings.Cut(call, " ")
		if feature(pattern) == "" {
			t.Errorf("background %q has no feature: the entry does nothing", call)
		}
		for _, p := range []string{pattern, pattern + "/"} {
			if got := Of(method, p); got != "" {
				t.Errorf("Of(%s %q) = %q, want no feature", method, p, got)
			}
		}
	}
	for call, want := range map[[2]string]string{
		{"POST", "/api/projects/{projectID}/analyses"}:     Projects,
		{"POST", "/api/portal/requests"}:                   Portal,
		{"DELETE", "/api/jobs/{jobID}"}:                    Projects,
		{"POST", "/api/chat"}:                              Assistant,
		{"GET", "/api/chat/conversations"}:                 Assistant,
		{"GET", "/api/jobs/{jobID}/tm-matches"}:            TM,
		{"GET", "/api/projects/{projectID}"}:               Projects,
		{"GET", "/api/projects/{projectID}/editor/rows"}:   Editor,
		{"POST", "/api/jobs/{jobID}/translations/confirm"}: Editor,
		{"GET", "/api/vendor-work/tasks"}:                  Vendors,
	} {
		if got := Of(call[0], call[1]); got != want {
			t.Errorf("Of(%s %q) = %q, want %q", call[0], call[1], got, want)
		}
	}
}
