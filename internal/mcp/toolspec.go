package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

// toolSpec declares a tool's identity and its gates.
//
// A struct rather than positional booleans: with read and write tools plus role
// and capability gates, a call like addTool(s, srv, name, true, false, true, …)
// is unreadable and one transposed argument silently mis-authorises a tool.
type toolSpec struct {
	name string
	// title is the human-readable label clients show in tool listings and
	// confirmation dialogs. REQUIRED by MCP connector directories, which flag
	// untitled tools; addTool panics on an
	// empty one so a new tool can't ship without it.
	title       string
	description string

	// requireManager restricts the tool to owner/admin/project_manager. Such
	// tools are simply not registered on the linguist server, so the gate is
	// structural and tools/list is filtered correctly.
	requireManager bool

	// requirePortalUser restricts the tool to the roles that use the
	// translation portal: owner/admin/project_manager and customer, never a
	// linguist. It is listed on the manager tier and, with customer, on the
	// customer tier, and refused at call time to any other role.
	requirePortalUser bool

	// customer lists the tool on the customer tier, which holds nothing
	// else: a customer reaches the portal and the docs only, as over REST.
	customer bool

	// requireOwnerAdmin narrows requireManager further, to owner/admin only —
	// the gate the REST routes for AI prompts and AI engines carry. Registered
	// on the manager tier like any manager tool and refused at call time for a
	// project manager, exactly as the REST route registers and then refuses.
	requireOwnerAdmin bool

	// requireOperator restricts the tool to the support team (isOperator).
	// Such tools are registered on the operator tiers only, so the gate is
	// structural like requireManager, and refused at call time as well.
	requireOperator bool

	// requireWrite demands a token created with capability="write".
	//
	// This is the gate that makes read-only tokens meaningful. Without it the
	// capability column is decoration: a token minted as "read" would be able to
	// mutate translation content the moment write tools exist.
	requireWrite bool

	// allowReadOnly marks a write that a read-only caller may still make,
	// because it changes none of the org's data: reporting an issue to the
	// platform operators. It skips the write-capability gate and stays in the
	// read-only chat (readOnlyModeMeta), but it is still annotated as a write,
	// gets the durable audit, and is guarded, so a person confirms it.
	allowReadOnly bool

	// archivedOpen keeps a write open on an archived project: archive and
	// unarchive themselves, and saved analyses, which are reports. Every
	// other write whose input names a project, a file, a job or a segment is
	// refused there (archive.go).
	archivedOpen bool

	// destructive marks a write whose effect cannot be undone from the app, so
	// clients should confirm harder. Most writes here are additive or
	// reversible.
	destructive bool

	// openWorld marks a tool that sends content outside our own systems: to an
	// MT or AI vendor, to an extension, or as an email to a person. That
	// includes work the tool queues, not just what it does before returning.
	openWorld bool

	// meta is merged into the tool's _meta, for client-specific markers.
	meta map[string]any

	// vendor says whether a vendor org's member may call the tool, and how
	// (vendor.go). Unset: never, like a route missing from the vendor barrier.
	vendor vendorAccess

	// download marks a tool that hands out a file (a download link or the
	// file's text): a use of the MCP in the Store report, and refused to a
	// vendor org its client keeps online only, like the editor's download
	// routes.
	download bool
}

// readOnlyModeMeta is the _meta key of a write tool the read-only chat keeps
// (toolSpec.allowReadOnly).
const readOnlyModeMeta = "openloc/allowedInReadOnly"

// AllowedInReadOnly reports whether a listed tool may be offered in the
// read-only chat: a read tool, or a write marked allowReadOnly.
func AllowedInReadOnly(t *sdk.Tool) bool {
	if t.Annotations != nil && t.Annotations.ReadOnlyHint {
		return true
	}
	allowed, _ := t.Meta[readOnlyModeMeta].(bool)
	return allowed
}
