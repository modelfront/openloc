// Conversation history for the assistant panel. The server stores every
// message; the panel remembers which conversation is open so a page refresh
// reopens it, and maps stored messages back to what MessageBubble renders.
import { isPlainIssueKind, type ChatConfirmRequest, type ChatMessage } from '../../api'
import type { DisplayMessage } from './ChatMessageBubble'
import type { PendingConfirm } from './ConfirmAction'
import { issueDefaultsFromToolArgs, REPORT_ISSUE_TOOL } from '@/lib/issue-labels'
import { readStorage, removeStorage, writeStorage } from '@/lib/safe-storage'

const ACTIVE_CONVERSATION_KEY = 'openloc-chat-conversation'

export function loadActiveConversation(): number | undefined {
  const raw = readStorage(ACTIVE_CONVERSATION_KEY)
  const id = raw ? Number(raw) : NaN
  return Number.isInteger(id) && id > 0 ? id : undefined
}

/** Blocked storage just means the next refresh starts a new conversation. */
export function saveActiveConversation(id: number | undefined): void {
  if (id === undefined) removeStorage(ACTIVE_CONVERSATION_KEY)
  else writeStorage(ACTIVE_CONVERSATION_KEY, String(id))
}

/**
 * The note the server adds to a message that brought a screenshot, for the
 * model (withScreenshotMarker in internal/chat/screenshot.go). The user's
 * bubble shows what they sent, without it.
 */
const SCREENSHOT_MARKER = /\n\n\[Screenshot from the user \(upload_id: [^)]*\)\.[^\]]*\]$/

/**
 * Stored messages carry text, tool chips and a failed answer's error. Charts
 * and confirm cards live only in the page that showed them.
 */
export function toDisplayMessages(rows: ChatMessage[]): DisplayMessage[] {
  return rows.map(m => ({
    role: m.role,
    content: m.role === 'user' ? m.content.replace(SCREENSHOT_MARKER, '') : m.content,
    toolCalls: m.tool_calls ?? [],
    charts: [],
    confirmations: [],
    error: m.error,
  }))
}

/** A question or feedback the assistant drafted, whose card still waits for the user. */
function isWaitingPlainDraft({ request, state }: PendingConfirm): boolean {
  if (state !== 'pending' || request.tool !== REPORT_ISSUE_TOOL) return false
  const { kind } = issueDefaultsFromToolArgs(request.args)
  return kind !== undefined && isPlainIssueKind(kind)
}

/** Whether a question or feedback waits on a card. Each message tells the server, which offers no model meanwhile. */
export const hasWaitingPlainDraft = (messages: DisplayMessage[]): boolean =>
  messages.some(m => m.confirmations.some(isWaitingPlainDraft))

/**
 * Adds a confirm card to the newest message. A new draft of an issue report
 * takes the place of the questions and feedback still waiting: their cards
 * send at once, so the user sends the newest text and never an older one.
 */
export function withConfirmRequest(messages: DisplayMessage[], request: ChatConfirmRequest): DisplayMessage[] {
  if (messages.length === 0) return messages
  const redraft = request.tool === REPORT_ISSUE_TOOL
  const next = messages.map(m =>
    redraft && m.confirmations.some(isWaitingPlainDraft)
      ? { ...m, confirmations: m.confirmations.map(c => (isWaitingPlainDraft(c) ? { ...c, state: 'cancelled' as const } : c)) }
      : m,
  )
  const last = next[next.length - 1]
  next[next.length - 1] = { ...last, confirmations: [...last.confirmations, { request, state: 'pending' }] }
  return next
}
