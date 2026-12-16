package mcp

import sdk "github.com/modelcontextprotocol/go-sdk/mcp"

const (
	toolReportIssue     = "openloc_report_issue"
	toolListIssues      = "openloc_list_issues"
	toolGetIssue        = "openloc_get_issue"
	toolReplyToIssue    = "openloc_reply_to_issue"
	toolConfirmIssueFix = "openloc_confirm_issue_fix"
	toolReopenIssue     = "openloc_reopen_issue"
	toolUpdateIssue     = "openloc_update_issue"

	toolAnswerIssueQuestions = "openloc_answer_issue_questions"
)

// registerIssues registers the issue tools on a server that names an issue
// tracker (Deps.IssueReports); each call then needs the tracker's access.
// Every role may report and follow its issues, so none is manager-gated: the
// tracker shows each caller what the app's Reported issues page shows them.
// The report is allowed in read-only mode (a report changes none of the org's
// data) and guarded, so the user confirms it before it is sent; replies, answers, fix
// confirmations and updates need write access. Deleting an issue stays in
// the app. The support team works issues on the tracker itself.
func registerIssues(s *Server, srv *sdk.Server, tr tier, b Backend) {
	if !s.deps.IssueReports {
		return
	}
	addGuardedTool(s, srv, tr, toolSpec{
		name:   toolReportIssue,
		vendor: vendorOwn,
		title:  "Report an issue to the support team",
		description: "Send a bug report, an enhancement, a feature request, a question or feedback about OpenLoc " +
			"itself to the support team, who answer it in the app. Use it when the user wants to report a problem " +
			"with OpenLoc, ask for a change to it, ask the support team a question or tell them what they think — " +
			"not for questions about their own projects. " +
			"Ask the user for anything you cannot tell: the kind, the priority, for a bug the severity, and what " +
			"happened. Never ask what you can read with the tools. Beyond that, ask only a question whose answer changes what " +
			"gets built or fixed and that only the user can answer, one at a time, each with a way to " +
			"skip it: for a bug usually none. Write the title and a short description from their words " +
			"and what you found. Check a bug where you " +
			"can, only by reading (never change data to reproduce it), and give the support team your " +
			"verification with one line of evidence. A question or feedback has no severity, priority or " +
			"verification: write it from the user's words at once, and ask only when they are too unclear to " +
			"write from. Two calls: the first " +
			"returns a preview and changes nothing; the user confirms it, then the second (with " +
			"confirm_token) sends it. Works in read-only mode too.",
		allowReadOnly: true,
		openWorld:     true,
	}, b.PreviewReportIssue, b.ReportIssue)

	addTool(s, srv, tr, toolSpec{
		name:   toolListIssues,
		vendor: vendorOwn,
		title:  "List reported issues",
		description: "List the issues reported to the support team that the user can see in the app: an " +
			"owner, admin or project manager sees every issue of their organization, anyone else the ones " +
			"they reported. Filter by status, kind, area, severity and text. Each page holds up to 100 " +
			"issues; total is how many match. While has_more is true the list is NOT complete: call again " +
			"with next_cursor. Use openloc_get_issue for the conversation of one issue.",
	}, b.ListIssues)

	addTool(s, srv, tr, toolSpec{
		name:   toolGetIssue,
		vendor: vendorOwn,
		title:  "Read a reported issue",
		description: "Read one issue the user can see: its description, files (names only; they open in " +
			"the app), and the conversation with the support team, oldest entry first, including status " +
			"changes. The support team's internal notes are never included. An entry with questions holds " +
			"questions the support team asks with answer options; while questions.open is true they wait " +
			"for an answer, sent with openloc_answer_issue_questions.",
	}, b.GetIssue)

	addTool(s, srv, tr, toolSpec{
		name:   toolReplyToIssue,
		vendor: vendorOwn,
		title:  "Reply to a reported issue",
		description: "Add a reply from the user's organization to an issue they can see (the reporter, or an " +
			"owner, admin or project manager). The support team sees it, and the team member the issue is assigned to gets an email. A reply to an " +
			"issue that is resolved, won't fix, a duplicate or waiting for information (needs_info) " +
			"reopens it as open — that is how the user says a fix does not work. A reply to an issue in QA " +
			"leaves it in QA: openloc_reopen_issue reopens it. Text only; files are " +
			"added in the app. Write the reply from the user's words, the answer only and at most about " +
			"50 words, and show it to them before sending.",
		requireWrite: true,
		openWorld:    true,
	}, b.ReplyToIssue)

	addTool(s, srv, tr, toolSpec{
		name:   toolAnswerIssueQuestions,
		vendor: vendorOwn,
		title:  "Answer the support team's questions on an issue",
		description: "Answer the questions with answer options that the support team asked on an issue the " +
			"user can see (an entry of openloc_get_issue whose questions.open is true), as the form on the " +
			"app's issue page does: the reporter, or an owner, admin or project manager. Every question of " +
			"the entry is answered in one call, in order, each with the exact text of one option or with " +
			"the user's own words (other). The answers are sent once and cannot be changed; a later " +
			"correction is a reply. Ask the user each question with its options and send only what they " +
			"chose: never pick an answer for them. It counts as the organization's reply, so an issue that " +
			"waits for information goes back to open. A plain reply does not answer the questions.",
		requireWrite: true,
		openWorld:    true,
	}, b.AnswerIssueQuestions)

	addTool(s, srv, tr, toolSpec{
		name:   toolConfirmIssueFix,
		vendor: vendorOwn,
		title:  "Confirm the fix of an issue",
		description: "Confirm that the fix of an issue works, for the user's organization, as the app's " +
			"Confirmed fixed button does; the support team sees it. Only for an issue in QA (fixed, waiting " +
			"for the reporter to test it), which then becomes resolved, or a resolved issue, not yet " +
			"confirmed. If the fix does not work: an issue in QA is reopened with openloc_reopen_issue, a " +
			"resolved one with a reply (openloc_reply_to_issue).",
		requireWrite: true,
		openWorld:    true,
	}, b.ConfirmIssueFix)

	addTool(s, srv, tr, toolSpec{
		name:   toolReopenIssue,
		vendor: vendorOwn,
		title:  "Reopen an issue in QA",
		description: "Say that the fix of an issue in QA (fixed, waiting for the reporter to test it) does " +
			"not work, for the user's organization, as the app's Reopen button does: the issue goes back " +
			"to open and to the support team member who fixed it. Only for an issue in QA; a reply alone " +
			"leaves it in QA. Tell the team what still fails with openloc_reply_to_issue.",
		requireWrite: true,
		openWorld:    true,
	}, b.ReopenIssue)

	addTool(s, srv, tr, toolSpec{
		name:   toolUpdateIssue,
		vendor: vendorOwn,
		title:  "Update a reported issue",
		description: "Change an issue the user can see, as the app's issue page does; a field left out stays " +
			"as it is. Its kind, priority, severity (bugs only) and area: the reporter or an owner, admin or project " +
			"manager. Its title and description: the reporter only, and the description is replaced whole. " +
			"A kind change and an edit show in the conversation, the edit with the text before and after; the " +
			"team member the issue is assigned to gets an email. Write a new title or description from the " +
			"user's words and show it to them before saving. Keep the same headings and the same " +
			"length as a new report: never add an update paragraph at the end.",
		requireWrite: true,
		openWorld:    true,
	}, b.UpdateIssue)
}
