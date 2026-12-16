// Package featureuse counts how organizations use OpenLoc, for the daily Store
// report: successful calls per organization, UTC day and feature, and the
// people who made them. Counts only: no route, id or content is kept. An
// organization that turned feature use off is not counted, except on a server
// we host and share.
package featureuse

import "strings"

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

// containers are the first segments whose routes hold several features: a
// later segment of subFeature names the feature, else the container's own.
var containers = map[string]bool{"projects": true, "jobs": true, "files": true, "translations": true, "ai": true}

// subFeature maps a segment inside a container route to its feature. The
// segment nearest the end of the route wins.
var subFeature = map[string]string{
	"files":                 Files,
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
// other calls of that page count the visit, and a long run would otherwise
// count every two seconds.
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
	// The editor: the leverage bar, who has which segment open, and the hold
	// on the segment the person opened.
	"GET /api/jobs/{jobID}/leverage":                    true,
	"GET /api/jobs/{jobID}/holds":                       true,
	"GET /api/jobs/{jobID}/holds/stream":                true,
	"PUT /api/jobs/{jobID}/holds/{translationID}":       true,
	"DELETE /api/jobs/{jobID}/holds/{translationID}":    true,
	"GET /api/projects/{projectID}/editor/holds":        true,
	"GET /api/projects/{projectID}/editor/holds/stream": true,
	// Polled while a pipeline, an analysis, a view or a portal request runs.
	"GET /api/jobs/{jobID}":                              true,
	"GET /api/projects/{projectID}/jobs":                 true,
	"GET /api/projects/{projectID}/tasks":                true,
	"GET /api/projects/{projectID}/views":                true,
	"GET /api/views/{viewID}":                            true,
	"GET /api/projects/{projectID}/analyses":             true,
	"GET /api/analyses/{analysisID}":                     true,
	"GET /api/vendor-work/projects/{projectID}/analyses": true,
	"GET /api/vendor-work/analyses/{analysisID}":         true,
	"GET /api/tasks":                                     true,
	"GET /api/portal/requests":                           true,
	"GET /api/portal/requests/{requestID}":               true,
}

// Of is the feature of a call by its method and chi route pattern ("POST",
// "/api/jobs/{jobID}/mt-apply"), "" for a call that counts nothing: a route
// no feature covers or a background one. Every call under /api/v1 is the API.
func Of(method, pattern string) string {
	if background[method+" "+strings.TrimSuffix(pattern, "/")] {
		return ""
	}
	return feature(pattern)
}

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
	}
	return topFeature[top]
}
