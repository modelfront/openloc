package mcp

// ReportIssueIn is a report to the support team (the deployment's platform
// operators), as the app's Report an issue form takes it.
type ReportIssueIn struct {
	Kind        string   `json:"kind" jsonschema:"one of: bug (something does not work as it should), enhancement (it works but could work better), feature_request (something OpenLoc does not do yet)."`
	Severity    string   `json:"severity,omitempty" jsonschema:"bugs only, and required for a bug: one of minor (a small problem, work goes on), major (a real problem with a way around it; the usual choice), critical (an important part does not work and the way around is hard), blocker (the user cannot continue). Leave empty for any other kind."`
	Priority    string   `json:"priority" jsonschema:"required, for every kind: how soon the user needs it, one of low (it can wait), medium (normal; it matters but work goes on), high (urgent: it blocks work or affects many people). Ask the user when they did not say."`
	Areas       []string `json:"areas,omitempty" jsonschema:"the parts of OpenLoc it is about, one or more of: editor, projects (projects, their settings and templates), tasks, tm (translation memory), terminology, mt (machine translation, AI engines and prompts), chat (the AI assistant), qa (quality assurance), workflow, file_filters (file configurations and filters), portals, vendors (vendor management), labels, organization, general_settings, dashboards (dashboards and reporting), issue_tracker, integrations, api, mcp (the MCP server), other. Pick every area it touches. Defaults to other."`
	Title       string   `json:"title" jsonschema:"a short title, at most 200 characters."`
	Description string   `json:"description" jsonschema:"short and specific Markdown, at most 150 words for a bug and 120 for an enhancement or a feature request, one bold heading per line, none without content. For a bug: Steps, Expected, Actual, Where (records by id, settings), Found (what the data shows), Impact (only what the user said), Assumed (your guess for each question the user skipped). For an enhancement or a feature request: Wanted, Today, Why (only when the user said it), Cases, Assumed. What is wanted, not how to build it. Facts from the user's words and the data, no greetings; a guess goes only under Assumed. At most 10,000 characters."`
	Page        string   `json:"page,omitempty" jsonschema:"the app page the user was on when the problem happened, as a path such as /projects/12/jobs/34/edit, when known."`
	// Verification and VerificationNote reach the support team only; the
	// reporter's org never reads them. They count only from the built-in
	// assistant (fromBuiltInAssistant).
	Verification        string   `json:"verification,omitempty" jsonschema:"your check of the problem, resting only on the user's words, the data you read with tools and a screenshot the user sent: verified (you saw the problem yourself), not_reproduced (you looked and everything was as it should be), unverified (you could not check it). Only the support team sees it, and only OpenLoc's built-in assistant sets it: from other clients it is ignored. Leave empty when you did not look."`
	VerificationNote    string   `json:"verification_note,omitempty" jsonschema:"required with verification: one line, at most 300 characters, of what you saw, such as the data or the part of the screenshot that shows it."`
	AttachmentUploadIDs []string `json:"attachment_upload_ids,omitempty" jsonschema:"the upload_id of each screenshot the user sent for this problem (from the note in their message), to attach to the report. At most 3."`
	Confirm
}

// ReportIssueResult is the filed issue.
type ReportIssueResult struct {
	ID     int64  `json:"id"`
	Title  string `json:"title"`
	Status string `json:"status"`
	// Path is where the user follows it in the app.
	Path string `json:"path"`
}
