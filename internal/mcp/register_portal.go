package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

const toolTranslateText = "openloc_translate_text"

// registerPortal registers the translation portal's tools on the manager and
// customer tiers: a linguist does not use the portal. The other gates match
// POST /api/v1/portal/translate: a write token and the portal's per-user
// rate for texts.
func registerPortal(s *Server, srv *sdk.Server, tr tier, b Backend) {
	addTool(s, srv, tr, toolSpec{
		name:  toolTranslateText,
		title: "Translate text",
		description: "Machine-translate a short text into one or more languages with the organization's " +
			"translation portal: its portal setups' translation memories, term bases and MT engines. " +
			"The translations come back at once; no project is made, nothing reaches a " +
			"translation memory, and a usage count is recorded. A language that fails says why " +
			"while the others still translate. For a file, or to keep the work, create a project instead.",
		openWorld:         true,
		requireWrite:      true,
		requirePortalUser: true,
		customer:          true,
	}, b.TranslateText)
}
