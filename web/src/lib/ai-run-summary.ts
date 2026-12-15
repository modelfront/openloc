import { joinAnd } from '@/components/project/project-event-render-shared'
import { STEP_SCOPE_TYPES } from './step-scope'

/** Why an AI step run left a segment out (the backend's pipeline.AISkipReason). */
export type AISkipReason = 'empty' | 'approved' | 'already_scored' | 'locked' | 'out_of_scope' | 'reviewed_earlier'

/** The segments a run left out for one reason, per segment type. */
export interface AIStepSkip {
  reason: AISkipReason
  type: string
  count: number
}

/** What one AI step run sent to the AI and what it left out. */
export interface AIRunSummary {
  sent: number
  skipped: AIStepSkip[]
}

const REASON_LABEL: Record<AISkipReason, string> = {
  empty: 'empty',
  approved: 'approved',
  already_scored: 'already reviewed by AI',
  locked: 'locked',
  out_of_scope: 'out of scope',
  reviewed_earlier: 'reviewed earlier',
}

// For these reasons the segment type says why: an approved segment may be a
// file import or a 100% match, and the scope leaves out types.
const BY_TYPE = new Set<AISkipReason>(['approved', 'out_of_scope'])

const typeLabel = (key: string) => STEP_SCOPE_TYPES.find(t => t.key === key)?.label ?? key.replaceAll('_', ' ')

/** "88 approved (File import), 23 empty, 1 out of scope (Human)": the left-out
 *  segments per reason, largest first, with the types for approved and out of
 *  scope. Empty when the run left nothing out. */
export function skippedText(skipped: AIStepSkip[]): string {
  return skippedLines(skipped).join(', ')
}

/** skippedText's parts, one per reason, largest first. */
export function skippedLines(skipped: AIStepSkip[]): string[] {
  const byReason = new Map<AISkipReason, AIStepSkip[]>()
  for (const s of skipped) byReason.set(s.reason, [...(byReason.get(s.reason) ?? []), s])
  const total = (rows: AIStepSkip[]) => rows.reduce((n, r) => n + r.count, 0)
  return [...byReason.entries()]
    .sort((a, b) => total(b[1]) - total(a[1]))
    .map(([reason, rows]) => {
      const head = `${total(rows).toLocaleString()} ${REASON_LABEL[reason] ?? reason.replaceAll('_', ' ')}`
      if (!BY_TYPE.has(reason)) return head
      const types = [...rows].sort((a, b) => b.count - a.count)
      if (types.length === 1) return `${head} (${typeLabel(types[0].type)})`
      return `${head} (${joinAnd(types.map(t => `${t.count.toLocaleString()} ${typeLabel(t.type)}`))})`
    })
}

/** "17 sent · 112 skipped", or "Nothing sent · 26 skipped": a run in a few words. */
export function aiRunShortText(summary: AIRunSummary): string {
  const skipped = summary.skipped.reduce((n, s) => n + s.count, 0)
  const sent = summary.sent === 0 ? 'Nothing sent' : `${summary.sent.toLocaleString()} sent`
  return skipped > 0 ? `${sent} · ${skipped.toLocaleString()} skipped` : sent
}

/** "17 sent; skipped 88 approved (File import), 23 empty", or "Nothing sent:
 *  88 approved (File import), 23 empty" — a run's summary in one line. */
export function aiRunSummaryText(summary: AIRunSummary): string {
  const skipped = skippedText(summary.skipped)
  if (summary.sent === 0) return skipped ? `Nothing sent: ${skipped}` : 'Nothing sent'
  const sent = `${summary.sent.toLocaleString()} sent`
  return skipped ? `${sent}; skipped ${skipped}` : sent
}

/** The summary a stored or sent value holds, or null when it holds none. */
export function asAIRunSummary(value: unknown): AIRunSummary | null {
  if (!value || typeof value !== 'object') return null
  const v = value as Partial<AIRunSummary>
  if (typeof v.sent !== 'number' || !Array.isArray(v.skipped)) return null
  return { sent: v.sent, skipped: v.skipped }
}
