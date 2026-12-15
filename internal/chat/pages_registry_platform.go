package chat

import "regexp"

// platformPages are the support team's pages (PLATFORM_ADMIN_EMAILS). The
// assistant is told where the user is, but it cannot open them or point at
// anything on them: App.tsx sends everyone else back to the projects list. So
// they have no name and no anchors, and PageNames and BuildPath never see them.
var platformPages = []pageDef{
	{
		pattern:  regexp.MustCompile(`^/platform/orgs$`),
		describe: "the support team's Organizations page (every organization on this server: approve or reject a sign-up, create one, open one to help it)",
	},
	{
		pattern:  regexp.MustCompile(`^/platform/logs$`),
		describe: "the support team's Logs page (every organization's requests sent by its integrations to external services, live: prompt, response, status and timing)",
	},
}
