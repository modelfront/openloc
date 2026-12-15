package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

const (
	toolListLLMCalls        = "openloc_list_llm_calls"
	toolSupportListLLMCalls = "openloc_support_list_llm_calls"
)

// llmLogWindow tells the model how far back the log reaches, so an empty
// result for an old job is not read as "no calls were made".
const llmLogWindow = "The log keeps each organization's most recent calls only (oldest gives the time of " +
	"the oldest call it still holds), so an older job may have no calls left to read; partial true means " +
	"the log could not be read in full in time, so call again before concluding a call is missing. "

const llmLogUsage = "Filter by job_id, file_id, project_id, kind and a from/to time; group_by job or " +
	"file returns one row per job or file with its call, error and retry counts instead of the calls. " +
	"Calls come newest first, up to 20 per page; while has_more is true, call again with next_cursor."

// registerLLMLog registers the LLM call log tools, the MCP side of the
// Logs pages and the AI and MT Logs tabs, when the server keeps
// a log. openloc_list_llm_calls is a manager's own organization's calls, on
// /mcp and in the built-in assistant.
// openloc_support_list_llm_calls is every organization's calls, on the
// operator tiers only, so never in the built-in assistant.
func registerLLMLog(s *Server, srv *sdk.Server, tr tier, b Backend) {
	if !s.deps.LLMLog {
		return
	}
	addTool(s, srv, tr, toolSpec{
		name:  toolListLLMCalls,
		title: "List the logs",
		description: "Managers only. List the requests this organization's integrations sent to external services for its " +
			"files (machine translation, AI translation, quality estimation, post-editing, other integrations): time, kind, provider, " +
			"model, engine, workflow step, job, file, project, status, the system and user messages and " +
			"the response. " + llmLogWindow + llmLogUsage,
		requireManager: true,
	}, b.ListLLMCalls)

	if !tr.operator {
		return
	}
	addTool(s, srv, tr, toolSpec{
		name:  toolSupportListLLMCalls,
		title: "List every organization's logs",
		description: "Support team only. List the requests integrations sent to external services for every " +
			"organization, as the /platform/logs page shows them: time, kind, provider, model, engine, " +
			"workflow step, job, file, project, status, the system and user messages and the response. " +
			llmLogWindow + llmLogUsage,
		requireOperator: true,
	}, b.SupportListLLMCalls)
}
