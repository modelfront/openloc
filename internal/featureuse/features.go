// Package featureuse counts how organizations use OpenLoc, for the daily Store
// report: the actions per organization, UTC day and feature, and the people
// who were active. Opening a page is no action. Counts only: no route, id or content is kept. An
// organization that turned feature use off is not counted, except on a server
// we host and share.
package featureuse

import (
	"net/http"
	"strings"
)

// The features the report names. The list is fixed: a call maps to one of
// them or is not counted.
const (
	Projects     = "projects"
	Files        = "files"
	Editor       = "editor"
	TM           = "tm"
	Terms        = "terms"
	MT           = "mt"
	AISteps      = "ai_steps"
	QA           = "qa"
	Workflows    = "workflows"
	Views        = "views"
	Vendors      = "vendors"
	Portal       = "portal"
	Assistant    = "assistant"
	Dashboards   = "dashboards"
	Integrations = "integrations"
	API          = "api"
	// MCP is the MCP tool calls, counted at report time from the tool call
	// log, which holds those of AI tools and of the built-in Assistant.
	MCP = "mcp"
)

// features is every feature name.
var features = []string{
	Projects, Files, Editor, TM, Terms, MT, AISteps, QA, Workflows, Views,
	Vendors, Portal, Assistant, Dashboards, Integrations, API, MCP,
}

// topFeature maps the first path segment after /api/ to its feature.
var topFeature = map[string]string{
	"projects":              Projects,
	"jobs":                  Projects,
	"templates":             Projects,
	"customers":             Projects,
	"labels":                Projects,
	"analyses":              Projects,
	"files":                 Files,
	"filter-profiles":       Files,
	"segmentation-profiles": Files,
	"translations":          Editor,
	"spellcheck":            Editor,
	"tms":                   TM,
	"tm-profiles":           TM,
	"terminology":           Terms,
	"mt-engines":            MT,
	"mt-routers":            MT,
	"ai":                    AISteps,
	"qa-profiles":           QA,
	"workflows":             Workflows,
	"step-definitions":      Workflows,
	"tasks":                 Workflows,
	"views":                 Views,
	"vendor-orgs":           Vendors,
	"vendor-work":           Vendors,
	"assignable-vendors":    Vendors,
	"vendor-deadlines":      Vendors,
	"portal":                Portal,
	"chat":                  Assistant,
	"dashboards":            Dashboards,
	"analytics":             Dashboards,
	"integrations":          Integrations,
	"app-store":             Integrations,
	"api-tokens":            Integrations,
	"oauth":                 Integrations,
}

// manageOrg are the first path segments of the routes that manage the
// organization: its members, invites and settings, and a person's
// notifications. They are no feature, but a call makes the person active.
var manageOrg = map[string]bool{
	"members":                  true,
	"invites":                  true,
	"users":                    true,
	"org":                      true,
	"notifications":            true,
	"notification-preferences": true,
}

// containers are the first segments whose routes hold several features: a
// later segment of subFeature names the feature, else the container's own.
var containers = map[string]bool{"projects": true, "jobs": true, "files": true, "translations": true, "ai": true}

// subFeature maps a segment inside a container route to its feature. The
// segment nearest the end of the route wins.
var subFeature = map[string]string{
	"files":                 Files,
	"flare-packages":        Files,
	"editor":                Editor,
	"segments":              Editor,
	"translations":          Editor,
	"comments":              Editor,
	"holds":                 Editor,
	"spellcheck":            Editor,
	"spellcheck-dictionary": Editor,
	"propagate":             Editor,
	"find-replace":          Editor,
	"tms":                   TM,
	"tm-apply":              TM,
	"tm-matches":            TM,
	"save-to-tm":            TM,
	"save-tm-profile":       TM,
	"leverage":              TM,
	"terminology":           Terms,
	"terms":                 Terms,
	"term-bases":            Terms,
	"mt-apply":              MT,
	"mt-preview":            MT,
	"pretranslate":          MT,
	"ai-step":               AISteps,
	"skip-ai-step":          AISteps,
	"qa":                    QA,
	"qa-report":             QA,
	"run-qa":                QA,
	"workflow":              Workflows,
	"workflow-steps":        Workflows,
	"step-statuses":         Workflows,
	"tasks":                 Workflows,
	"views":                 Views,
	"vendors":               Integrations,
	"extensions":            Integrations,
}

// background are the routes the web app calls on its own, by method and chi
// pattern: on every page load, on a timer, or to hold the segment open in the
// editor. They count nothing. The routes it polls only while work runs are
// here too, though a page also reads them once when a person opens it: the
// other calls of that page make the person active, and a long run would
// otherwise keep them active with nobody there.
var background = map[string]bool{
	// Every page, for the Assistant's button, its banner and the account
	// menu's tours.
	"GET /api/chat/ready":     true,
	"GET /api/chat/models":    true,
	"GET /api/chat/playbooks": true,
	// The navigation's counts of a vendor's tasks, every minute.
	"GET /api/vendor-work/tasks/ready-count":    true,
	"GET /api/vendor-work/tasks/answer-count":   true,
	"GET /api/vendor-work/tasks/returned-count": true,
	// The bell's count of unread notifications, every minute.
	"GET /api/notifications/count": true,
	// The editor: the leverage bar, who has which segment open, and the hold
	// on the segment the person opened.
	"GET /api/jobs/{jobID}/leverage":                 true,
	"GET /api/jobs/{jobID}/holds":                    true,
	"PUT /api/jobs/{jobID}/holds/{translationID}":    true,
	"DELETE /api/jobs/{jobID}/holds/{translationID}": true,
	"GET /api/projects/{projectID}/editor/holds":     true,
	// Polled while a pipeline, an analysis, a view, a MadCap Flare import or a
	// portal request runs.
	"GET /api/jobs/{jobID}":                              true,
	"GET /api/projects/{projectID}/jobs":                 true,
	"GET /api/projects/{projectID}/tasks":                true,
	"GET /api/projects/{projectID}/views":                true,
	"GET /api/views/{viewID}":                            true,
	"GET /api/projects/{projectID}/analyses":             true,
	"GET /api/projects/{projectID}/flare-packages":       true,
	"GET /api/analyses/{analysisID}":                     true,
	"GET /api/vendor-work/projects/{projectID}/analyses": true,
	"GET /api/vendor-work/analyses/{analysisID}":         true,
	"GET /api/tasks":                                     true,
	"GET /api/portal/requests":                           true,
	"GET /api/portal/requests/{requestID}":               true,
}

// noUses are the writes that are no use of a feature: those the web app sends
// on its own next to what a person does (a saved draft, the check and the
// repetitions after a confirm, a preview), and the starts of TM, MT and AI
// runs, which count when the run does its work (Counter.AddRun). The person
// is still active.
var noUses = map[string]bool{
	// The New project page saves its draft as it is filled in, and at once
	// the labels it copies from a template or a project; publishing is the
	// project created. The labels a person changes later on a live project
	// go by the same route, so they are no use either.
	"POST /api/projects":                                         true,
	"PUT /api/projects/{projectID}/labels":                       true,
	"PUT /api/projects/{projectID}/draft":                        true,
	"POST /api/projects/{projectID}/files/inspect":               true,
	"PUT /api/files/{fileID}/translations/{translationID}/draft": true,
	"POST /api/spellcheck":                                       true,
	"POST /api/translations/{translationID}/qa":                  true,
	"POST /api/files/{fileID}/propagate":                         true,
	"POST /api/projects/{projectID}/editor/propagate":            true,
	"POST /api/projects/{projectID}/views/preview":               true,
	"POST /api/projects/{projectID}/views/match-spread":          true,
	"POST /api/projects/{projectID}/workflow-steps/preview":      true,
	"POST /api/segmentation-profiles/preview":                    true,
	"POST /api/segmentation-profiles/srx/parse":                  true,
	"POST /api/ai/prompts/preview":                               true,
	"POST /api/terminology/{baseID}/import/preview":              true,
	"POST /api/tms/{tmID}/import/preview":                        true,
	"POST /api/tms/{tmID}/import/sheet/preview":                  true,
	"POST /api/chat/issue-reported":                              true,
	// The Send feature use switch: a setting, like those of the organization.
	"PUT /api/app-store/feature-use": true,
	// Runs.
	"POST /api/jobs/{jobID}/tm-apply":             true,
	"POST /api/jobs/{jobID}/mt-apply":             true,
	"POST /api/jobs/{jobID}/ai-step":              true,
	"POST /api/jobs/{jobID}/skip-ai-step":         true,
	"POST /api/jobs/{jobID}/rerun":                true,
	"POST /api/projects/{projectID}/pretranslate": true,
}

// readUses are the reads that are a use: a download, a search in the
// memories, a dashboard opened. Every other read only shows a page, or over
// the API only reads.
var readUses = map[string]bool{
	"GET /api/analyses/{analysisID}/export":                             true,
	"GET /api/dashboards/{dashboardID}":                                 true,
	"GET /api/dashboards/pinned/{pinnedID}":                             true,
	"GET /api/files/{fileID}/download":                                  true,
	"GET /api/files/{fileID}/export":                                    true,
	"GET /api/jobs/{jobID}/export":                                      true,
	"GET /api/portal/requests/{requestID}/download":                     true,
	"GET /api/projects/{projectID}/flare-packages/{packageID}/download": true,
	"GET /api/qa-profiles/{profileID}/export":                           true,
	"GET /api/segmentation-profiles/{profileID}/srx":                    true,
	"GET /api/terminology/{baseID}/export":                              true,
	"GET /api/terminology/{baseID}/export-tbx":                          true,
	"GET /api/tms/concordance":                                          true,
	"GET /api/tms/{tmID}/conflicts/export":                              true,
	"GET /api/tms/{tmID}/export":                                        true,
	"GET /api/tms/{tmID}/imports/{importID}/report":                     true,
	"GET /api/vendor-work/analyses/{analysisID}/export":                 true,
	"GET /api/views/{viewID}/tasks/{taskID}/export":                     true,
	// The API's downloads.
	"GET /api/v1/files/{fileID}/source":                 true,
	"GET /api/v1/glossaries/{glossaryID}/export":        true,
	"GET /api/v1/jobs/{jobID}/export":                   true,
	"GET /api/v1/segmentation-profiles/{profileID}/srx": true,
	"GET /api/v1/tms/{tmID}/export":                     true,
}

// isUse reports whether a call that has a feature is a use of it, and
// not only a page that a person opened or a read of the API.
func isUse(method, call string) bool {
	if method == http.MethodGet {
		return readUses[call]
	}
	return !noUses[call]
}

// count is how a call counts, by its method and chi route pattern: the
// feature it is a use of ("" for none), and whether it makes the person
// active. A background call or a stream does neither.
func count(method, pattern string) (use string, active bool) {
	call := method + " " + strings.TrimSuffix(pattern, "/")
	if background[call] || isStream(pattern) {
		return "", false
	}
	f := feature(pattern)
	if f == "" {
		return "", manageOrg[firstSegment(pattern)]
	}
	if !isUse(method, call) {
		return "", true
	}
	return f, true
}

// isStream reports whether a route is a stream the web app holds open, which
// ends only when the page closes.
func isStream(pattern string) bool {
	return strings.HasSuffix(strings.TrimSuffix(pattern, "/"), "/stream")
}

// firstSegment is the first path segment after /api/, "" outside /api.
func firstSegment(pattern string) string {
	rest, ok := strings.CutPrefix(pattern, "/api/")
	if !ok {
		return ""
	}
	top, _, _ := strings.Cut(rest, "/")
	return top
}

// feature is the feature a route belongs to by its chi pattern
// ("/api/jobs/{jobID}/mt-apply"), "" for a route no feature covers. Every
// route under /api/v1 is the API.
func feature(pattern string) string {
	rest, ok := strings.CutPrefix(pattern, "/api/")
	if !ok {
		return ""
	}
	if rest == "v1" || strings.HasPrefix(rest, "v1/") {
		return API
	}
	segs := strings.Split(strings.Trim(rest, "/"), "/")
	top := segs[0]
	if containers[top] {
		for i := len(segs) - 1; i > 0; i-- {
			if f, ok := subFeature[segs[i]]; ok {
				return f
			}
		}
		// The files of a project or a job, translated or not.
		if last := segs[len(segs)-1]; last == "export" || last == "download" {
			return Files
		}
	}
	return topFeature[top]
}
