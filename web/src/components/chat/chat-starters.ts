// The example question an empty conversation offers. A linguist gets one
// about their tasks; a manager in an organization with no projects yet gets a
// setup question, otherwise one about the work in progress. In a vendor org a
// manager gets one about the vendor's queue.
import { isLinguistRole } from '@/lib/roles'

export const LINGUIST_STARTER = 'What are my open tasks?'
export const SETUP_STARTER = 'Help me create my first project'
export const WORK_STARTER = 'What needs my attention today?'
export const VENDOR_STARTER = 'Which of our tasks are unassigned or waiting to be delivered?'

/** `hasProjects` is undefined while it is still loading; so is the result. */
export function chatStarter(role: string | undefined, hasProjects: boolean | undefined, vendor = false): string | undefined {
  if (isLinguistRole(role)) return LINGUIST_STARTER
  if (vendor) return VENDOR_STARTER
  if (hasProjects === undefined) return undefined
  return hasProjects ? WORK_STARTER : SETUP_STARTER
}

/**
 * What "Give feedback" (the button of an empty conversation, the row of the
 * chat history menu) puts in the message box, for the user to finish. The assistant knows a message that
 * starts with these words as feedback to draft (feedbackPrefix in
 * internal/chat/light_report.go).
 */
export const FEEDBACK_PROMPT = 'My feedback for the support team: '
