package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

const (
	toolListFilterProfiles  = "openloc_list_filter_profiles"
	toolGetFilterProfile    = "openloc_get_filter_profile"
	toolCreateFilterProfile = "openloc_create_filter_profile"
	toolUpdateFilterProfile = "openloc_update_filter_profile"
	toolDeleteFilterProfile = "openloc_delete_filter_profile"
	toolSetFilterDefault    = "openloc_set_filter_profile_default"
)

// registerFilterProfiles registers the filter profile tools. Gates mirror
// /api/filter-profiles: every member reads; owners, admins and project
// managers create, edit and delete.
func registerFilterProfiles(s *Server, srv *sdk.Server, tr tier, b Backend) {
	addTool(s, srv, tr, toolSpec{
		name:  toolListFilterProfiles,
		title: "List file configurations",
		description: "List the file configurations (filter profiles in the API and in tool and field names): named import options " +
			"for one file format (html, xlsx, json_i18n, po, txt, markdown, xml, svg, flare, idml, regex), the read-only built-ins and the organization's own. " +
			"Other supported formats are read the same way every time and need no configuration. " +
			"Each template names one per format in its settings (filter_profile_ids); a format it leaves out uses its Default. " +
			"A project takes its template's, or without a template the org defaults; an upload can pick another (filter_profile_id on the tools that add a file). org_default marks " +
			"the organization's default for the format. " +
			"regex (regex text) is the exception: it has no built-in, no project or template pick and no default; " +
			"a file reaches such a configuration only through its extensions.",
	}, b.ListFilterProfiles)

	addTool(s, srv, tr, toolSpec{
		name:        toolGetFilterProfile,
		title:       "Get file configuration",
		description: "Read one file configuration and its options.",
	}, b.GetFilterProfile)

	addTool(s, srv, tr, toolSpec{
		name:  toolCreateFilterProfile,
		title: "Create file configuration",
		description: "Create a file configuration for a file format, from options or as a copy of another one (copy " +
			"a built-in to change it). A project or template uses it once it is chosen in its settings.",
		requireManager: true,
		requireWrite:   true,
	}, b.CreateFilterProfile)

	addGuardedTool(s, srv, tr, toolSpec{
		name:  toolUpdateFilterProfile,
		title: "Update file configuration",
		description: "Change a file configuration's name, options or extra file endings; its format never changes. Files already uploaded " +
			"keep the options they were read with." + guardedCallsNote,
		requireManager: true,
	}, b.PreviewUpdateFilterProfile, b.UpdateFilterProfile)

	addGuardedTool(s, srv, tr, toolSpec{
		name:  toolDeleteFilterProfile,
		title: "Delete file configuration",
		description: "Delete one of the organization's file configurations. Files already uploaded keep the options they " +
			"were read with; projects that use it go back to the format's Default. A configuration a template uses, or " +
			"the organization's default, cannot be deleted." + guardedCallsNote,
		requireManager: true,
		destructive:    true,
	}, b.PreviewDeleteFilterProfile, b.DeleteFilterProfile)

	addTool(s, srv, tr, toolSpec{
		name:  toolSetFilterDefault,
		title: "Set default file configuration",
		description: "Set the organization's default file configuration for one format, or null for the built-in Default. A " +
			"project or template created without a template starts with it for every format the call leaves out; " +
			"existing projects and templates keep their picks.",
		requireManager: true,
		requireWrite:   true,
	}, b.SetFilterProfileDefault)
}
