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

func TestFeature(t *testing.T) {
	for pattern, want := range map[string]string{
		"/api/projects/":                                                Projects,
		"/api/projects/{projectID}/settings":                            Projects,
		"/api/projects/{projectID}/files/{fileID}/xml-limit":            Files,
		"/api/projects/{projectID}/flare-packages/{packageID}/download": Files,
		"/api/projects/{projectID}/editor/rows":                         Editor,
		"/api/projects/{projectID}/editor/qa-report":                    QA,
		"/api/projects/{projectID}/pretranslate":                        MT,
		"/api/projects/{projectID}/tms/detach":                          TM,
		"/api/projects/{projectID}/views/preview":                       Views,
		"/api/jobs/{jobID}/mt-apply":                                    MT,
		"/api/jobs/{jobID}/translations/confirm":                        Editor,
		"/api/jobs/{jobID}/workflow/steps/{stepID}/parts":               Workflows,
		"/api/jobs/{jobID}/complete":                                    Projects,
		"/api/files/{fileID}/download":                                  Files,
		"/api/jobs/{jobID}/export":                                      Files,
		"/api/projects/{projectID}/download":                            Files,
		"/api/jobs/{jobID}/qa-report/export":                            QA,
		"/api/files/{fileID}/segments/":                                 Editor,
		"/api/translations/{translationID}/qa":                          QA,
		"/api/translations/{translationID}/comments/":                   Editor,
		"/api/tms/{tmID}/find-replace":                                  TM,
		"/api/terminology/{baseID}/concepts":                            Terms,
		"/api/ai/prompts/":                                              AISteps,
		"/api/ai/vendors/{provider}/tokens":                             Integrations,
		"/api/ai/extensions/":                                           Integrations,
		"/api/ai/extensions/{extID}/icon":                               Integrations,
		"/api/chat/conversations":                                       Assistant,
		"/api/v1/projects/":                                             API,
		"/api/v1/jobs/{jobID}/segments":                                 API,
	} {
		if got := feature(pattern); got != want {
			t.Errorf("feature(%q) = %q, want %q", pattern, got, want)
		}
	}
}

// A route no feature covers is no feature: sign-in, members, settings, the
// docs, and anything outside /api.
func TestFeature_UnknownRouteIsIgnored(t *testing.T) {
	for _, pattern := range []string{
		"/api/auth/me", "/api/members/{userID}/role", "/api/org/settings", "/api/docs/*",
		"/api/notifications/", "/api/store-terms", "/api/v1x", "/mcp", "/version", "", "/api/",
	} {
		if got := feature(pattern); got != "" {
			t.Errorf("feature(%q) = %q, want no feature", pattern, got)
		}
	}
}

// A background call counts nothing, with or without chi's trailing slash,
// while the same route under another method, or a route next to it, still
// counts. Each listed route has a feature or makes the person active, so
// the list leaves out real ones.
func TestCount_BackgroundCallsCountNothing(t *testing.T) {
	for call := range background {
		method, pattern, _ := strings.Cut(call, " ")
		if feature(pattern) == "" && !manageOrg[firstSegment(pattern)] {
			t.Errorf("background %q counts nothing anyway: the entry does nothing", call)
		}
		for _, p := range []string{pattern, pattern + "/"} {
			if use, active := count(method, p); use != "" || active {
				t.Errorf("count(%s %q) = %q, %v; want no use and nobody active", method, p, use, active)
			}
		}
	}
	for call, want := range map[[2]string]string{
		{"POST", "/api/projects/{projectID}/analyses"}:       Projects,
		{"POST", "/api/portal/requests"}:                     Portal,
		{"DELETE", "/api/jobs/{jobID}"}:                      Projects,
		{"POST", "/api/chat"}:                                Assistant,
		{"GET", "/api/chat/conversations"}:                   Assistant,
		{"GET", "/api/jobs/{jobID}/tm-matches"}:              TM,
		{"GET", "/api/projects/{projectID}"}:                 Projects,
		{"GET", "/api/projects/{projectID}/editor/rows"}:     Editor,
		{"POST", "/api/jobs/{jobID}/translations/confirm"}:   Editor,
		{"POST", "/api/projects/{projectID}/flare-packages"}: Files,
		{"GET", "/api/vendor-work/tasks"}:                    Vendors,
	} {
		if got := feature(call[1]); got != want || background[call[0]+" "+call[1]] {
			t.Errorf("%s %q: feature %q, background %v; want %q and not background", call[0], call[1], got, background[call[0]+" "+call[1]], want)
		}
	}
}

// How each kind of call counts: a use of its feature, only the person
// active, or nothing at all.
func TestCount(t *testing.T) {
	type want struct {
		feature string
		active  bool
	}
	for call, w := range map[[2]string]want{
		// The API counts as the web app does: writes and downloads are uses,
		// other reads only make the caller active.
		{"POST", "/api/v1/projects/"}:              {API, true},
		{"PATCH", "/api/v1/projects/{projectID}/"}: {API, true},
		{"GET", "/api/v1/projects/"}:               {"", true},
		{"GET", "/api/v1/jobs/{jobID}/"}:           {"", true},
		// A MadCap Flare package downloaded is a use of files; its list is polled.
		{"GET", "/api/projects/{projectID}/flare-packages/{packageID}/download"}: {Files, true},
		{"GET", "/api/projects/{projectID}/flare-packages"}:                      {"", false},
		{"GET", "/api/v1/jobs/{jobID}/export"}:                                   {API, true},
		{"GET", "/api/v1/files/{fileID}/source"}:                                 {API, true},
		{"GET", "/api/v1/tms/{tmID}/export"}:                                     {API, true},
		{"GET", "/api/v1/glossaries/{glossaryID}/export"}:                        {API, true},
		// Managing the organization makes a person active, with no use.
		{"POST", "/api/invites/"}:                             {"", true},
		{"PUT", "/api/members/{userID}/role"}:                 {"", true},
		{"GET", "/api/members"}:                               {"", true},
		{"PUT", "/api/org/settings"}:                          {"", true},
		{"PUT", "/api/users/{userID}/language-pairs"}:         {"", true},
		{"PATCH", "/api/notifications/{notificationID}/read"}: {"", true},
		{"PUT", "/api/notification-preferences"}:              {"", true},
		// What the web app sends on its own counts nothing.
		{"GET", "/api/notifications/count"}:       {"", false},
		{"GET", "/api/notifications/stream"}:      {"", false},
		{"GET", "/api/jobs/{jobID}/holds/stream"}: {"", false},
		// The Send feature use switch is a setting, no use of integrations.
		{"PUT", "/api/app-store/feature-use"}: {"", true},
		// Still no feature: sign-in and the docs.
		{"GET", "/api/auth/me"}:  {"", false},
		{"GET", "/api/docs/*"}:   {"", false},
		{"POST", "/api/labels/"}: {Projects, true},
	} {
		f, active := count(call[0], call[1])
		if f != w.feature || active != w.active {
			t.Errorf("count(%s %q) = %q, %v; want %q, %v", call[0], call[1], f, active, w.feature, w.active)
		}
	}
}
