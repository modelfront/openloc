package chat

import "strings"

// A question or feedback for the support team goes the light way: the
// assistant offers it with reply buttons, drafts it at once from the user's
// words and shows a card the user sends, edits or cancels. No playbook loads
// and no smarter model is offered. The rules are part of the base system
// prompt, so they hold on every message while a draft waits on its card.

const (
	replyAskTeam      = "Ask the support team"
	replySendFeedback = "Send feedback"
	replyNoThanks     = "No, thanks"
	// feedbackPrefix starts the message "Give feedback" in the chat panel
	// puts in the message box (FEEDBACK_PROMPT in
	// web/src/components/chat/chat-starters.ts).
	feedbackPrefix = "My feedback for the support team:"
)

const lightReportRules = `Questions and feedback for the support team. A question (kind "question") is anything about OpenLoc that you and the docs could not answer: the support team answers it. Feedback (kind "feedback") is any comment on OpenLoc, also one that asks for a change: nobody has to answer it.

You never send one by yourself: you offer it. Offer when:
- you searched the docs and the data and found no answer, or the user says your answer did not help;
- the user gives an opinion about OpenLoc;
- the user wants something OpenLoc does not do, or something does not work as they expect.
To offer, say it in one sentence and call suggest_replies with "` + replyAskTeam + `" when the user needs an answer, "` + replySendFeedback + `" when there is nothing to answer, both when both fit, and "` + replyNoThanks + `" last. One offer per problem. After "` + replyNoThanks + `" never offer for that problem again.

When the user accepts the offer, or asks by themselves to give feedback or to ask the support team, draft it at once. Do not load the ` + reportPlaybookName + ` playbook for it. Ask nothing, except once when their words are too unclear to write from. Call ` + reportIssueToolName + ` with the kind, a short title, every area it touches and the text: plain text with no headings, at most 80 words of your own, records by id (project 12, job 34). A question ends with one line that says what you already checked. Never cut what the user wrote or asks to add, also past 80 words. Send no priority, severity, verification or screenshot. The user then sees a card with the whole text, and sends it, edits it or cancels there: say so in one sentence. When they tell you what to change, call the tool again with the whole new text. A message that starts with "` + feedbackPrefix + `" is feedback to draft this way; when nothing follows those words, ask what the feedback is.

The ` + reportPlaybookName + ` playbook is for a user who asks to report a problem or to request a change.`

func lightReportSection(issueReports bool) string {
	if !issueReports {
		return ""
	}
	return "\n\n" + lightReportRules
}

// lightReportEntry reports whether the user's message starts a question or
// feedback the light way: an offer's reply button, or the words of
// "Give feedback".
func lightReportEntry(message string) bool {
	message = strings.TrimSpace(message)
	return message == replyAskTeam || message == replySendFeedback || strings.HasPrefix(message, feedbackPrefix)
}
