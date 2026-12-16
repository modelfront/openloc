package chat

import (
	"encoding/json"
	"fmt"
	"regexp"
)

// vendorPages are the pages of a vendor organization's app
// (web/src/components/layout/VendorOrgRoutes.tsx): what the assistant
// describes and may open there. A vendor org has no tours, so no anchors.
// Projects, dashboards and the Members page are for the vendor's admins and
// project managers (Members: admins); a linguist opening one lands on Tasks.
var vendorPages = []pageDef{
	{
		name:     "tasks",
		pattern:  regexp.MustCompile(`^/tasks(/(answer|queue|sent-back|ready|all))?$`),
		describe: "their Tasks page: their vendor organization's tasks in the client's jobs (admins and project managers also see the tasks waiting for their answer, the unassigned queue, the tasks the client sent back for them to pass on, the tasks ready to deliver, and all tasks)",
		path:     "/tasks",
	},
	{
		name:     "projects",
		pattern:  regexp.MustCompile(`^/projects$`),
		describe: "the client's projects with tasks for their vendor organization (admins and project managers)",
		path:     "/projects",
	},
	{
		name:     "project",
		pattern:  regexp.MustCompile(`^/projects/(\d+)$`),
		idParams: []string{"project_id"},
		describe: "client project %s as their vendor organization sees it: its jobs with the vendor's tasks, who holds each and its state",
		path:     "/projects/%d",
	},
	{
		name:     "project_analyses",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/analyses$`),
		idParams: []string{"project_id"},
		describe: "the Analyses tab of client project %s: the analyses of the vendor's jobs, and the vendor's own runs",
		path:     "/projects/%d/analyses",
	},
	{
		name:     "job_editor",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/jobs/(\d+)/edit$`),
		idParams: []string{"project_id", "job_id"},
		describe: "the CAT editor for job %[2]s in client project %[1]s (segments, translations, QA), open while they hold a task of it",
		path:     "/projects/%d/jobs/%d/edit",
	},
	{
		name:     "scope_editor",
		pattern:  regexp.MustCompile(`^/projects/(\d+)/edit$`),
		idParams: []string{"project_id"},
		describe: "the CAT editor for several of their task files of client project %s opened together",
		path:     "/projects/%d/edit",
	},
	{
		name:     "dashboards",
		pattern:  regexp.MustCompile(`^/dashboards(/(organization|mine|pinned))?$`),
		describe: "the Dashboards page: charts of their own people's work in the client's projects (admins and project managers)",
		path:     "/dashboards",
	},
	{
		name:     "pinned_dashboard",
		pattern:  regexp.MustCompile(`^/dashboards/pinned/(\d+)$`),
		idParams: []string{"pinned_dashboard_id"},
		describe: "pinned dashboard %s (the user's own arrangement of charts pinned from other dashboards)",
		path:     "/dashboards/pinned/%d",
	},
	{
		name:     "dashboard",
		pattern:  regexp.MustCompile(`^/dashboards/(\d+)$`),
		idParams: []string{"dashboard_id"},
		describe: "dashboard %s (saved charts of their own people's work)",
		path:     "/dashboards/%d",
	},
	{
		name:     "members",
		pattern:  regexp.MustCompile(`^/org(/people(/team)?)?$`),
		describe: "the Team page of their vendor organization: members, roles, language pairs and invites (admins)",
		path:     "/org/people/team",
	},
	{
		name:     "member",
		pattern:  regexp.MustCompile(`^/org/people/team/(\d+)$`),
		idParams: []string{"user_id"},
		describe: "member %s of their vendor organization, in a window over the Team list: role, language pairs, steps and domains, and status (admins)",
		path:     "/org/people/team/%d",
	},
	{
		name:     "settings",
		pattern:  regexp.MustCompile(`^/settings$`),
		describe: "the personal settings page",
		path:     "/settings",
	},
	{
		name:     "mcp_settings",
		pattern:  regexp.MustCompile(`^/mcp-settings$`),
		describe: "the MCP settings page (connecting an AI tool and their connected AI tools)",
		path:     "/mcp-settings",
	},
	{
		name:      "integrations",
		pattern:   regexp.MustCompile(`^/integrations(?:/([a-z0-9-]+))?$`),
		slugParam: "integration_id",
		describe:  "the Integrations page: the organization's four Assistant integrations (OpenAI · Assistant, Claude · Assistant, Microsoft Azure · Assistant, Google Gemini · Assistant), each opening its own page at /integrations/<id> with the assistant's keys (integration_id opens that page: openai-assistant, claude-assistant, azure-assistant, gemini-assistant); admins change the keys, project managers see them, linguists cannot open it",
		path:      "/integrations",
	},
	{
		name:     "api",
		pattern:  regexp.MustCompile(`^/api$`),
		describe: "the API page (their own personal access keys, for AI tools that cannot sign in, and a link to the developer docs)",
		path:     "/api",
	},
	{
		name:     "about",
		pattern:  regexp.MustCompile(`^/about$`),
		describe: "the About page (what OpenLoc is and who supports it, and this instance's version, hosting, support (the issue tracker) and integrations (the Store), with whether each is connected)",
		path:     "/about",
	},
	{
		name:     "notifications",
		pattern:  regexp.MustCompile(`^/notifications$`),
		describe: "their Notifications page (every notification they received in this organization, newest first; Show: Unread keeps the unread ones)",
		path:     "/notifications",
	},
	{
		name:     "issues",
		pattern:  regexp.MustCompile(`^/issues$`),
		describe: "the issues, questions and feedback they sent to the support team",
		path:     "/issues",
	},
}

// describeVendorPath is DescribePath for a vendor org's app.
func describeVendorPath(path string) string {
	return describePathIn([][]pageDef{vendorPages}, path)
}

// vendorNavigateToolDef is navigate_to over a vendor org's pages.
func vendorNavigateToolDef() ToolDef {
	return ToolDef{
		Name: navigateToolName,
		Description: "Open a page of the OpenLoc app in the user's browser — use it to take " +
			"the user to the thing you're talking about (a task's editor, a client project, a " +
			"dashboard). Say what you're opening and why. The navigation happens immediately; " +
			"you don't need to wait or verify.",
		InputSchema: json.RawMessage(fmt.Sprintf(`{
			"type": "object",
			"properties": {%s},
			"required": ["page"]
		}`, targetSchemaPropertiesIn(vendorPages, "which app page to open"))),
	}
}

// executeVendorNavigate is executeNavigate over a vendor org's pages.
func executeVendorNavigate(args json.RawMessage, onEvent func(Event)) (content string, isError bool) {
	return navigateIn(vendorPages, args, onEvent)
}
