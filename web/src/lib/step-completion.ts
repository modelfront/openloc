// The Complete step dialog: what is left unapproved, how to say it, and which
// segments stopped "Approve all and complete".

import type { StatusFacts } from './segment-status'
import type { SegmentBulkResult } from './segment-bulk'
import { count } from './plural'

export interface UnapprovedCounts {
  /** Unapproved, unlocked segments with text — Draft and Pretranslated alike. */
  drafts: number
  /** Segments with no text; "Approve all" cannot approve them. */
  untranslated: number
  /** Locked segments with text that are not approved, as a bilingual file can
   *  import them; "Approve all" leaves locked segments alone. */
  locked: number
}

/** Counts the translations that are neither Approved nor Auto-approved. */
export function unapprovedCounts(
  translations: readonly (Pick<StatusFacts, 'status' | 'hasText'> & { locked?: boolean })[],
): UnapprovedCounts {
  let drafts = 0
  let untranslated = 0
  let locked = 0
  for (const t of translations) {
    if (t.status === 'approved' || t.status === 'auto_approved') continue
    if (!t.hasText) untranslated++
    else if (t.locked) locked++
    else drafts++
  }
  return { drafts, untranslated, locked }
}

/** All unapproved segments, whatever kind. */
export function unapprovedTotal(c: UnapprovedCounts): number {
  return c.drafts + c.untranslated + c.locked
}

/** Adds up per-file counts. */
export function sumUnapproved(counts: readonly UnapprovedCounts[]): UnapprovedCounts {
  return counts.reduce(
    (sum, c) => ({ drafts: sum.drafts + c.drafts, untranslated: sum.untranslated + c.untranslated, locked: sum.locked + c.locked }),
    { drafts: 0, untranslated: 0, locked: 0 },
  )
}

/** "There are 3 drafts, 1 locked unconfirmed segment and 2 untranslated
 *  segments." A part that is zero is left out. Called only when at least one
 *  count is above zero. */
export function unapprovedSentence({ drafts, untranslated, locked }: UnapprovedCounts): string {
  const segments = (n: number, kind: string) => `${n} ${kind} ${n === 1 ? 'segment' : 'segments'}`
  const parts: [number, string][] = []
  if (drafts > 0) parts.push([drafts, count(drafts, 'draft')])
  if (locked > 0) parts.push([locked, segments(locked, 'locked unconfirmed')])
  if (untranslated > 0) parts.push([untranslated, segments(untranslated, 'untranslated')])
  const verb = parts[0][0] === 1 ? 'is' : 'are'
  const texts = parts.map(p => p[1])
  const list = texts.length > 1 ? `${texts.slice(0, -1).join(', ')} and ${texts[texts.length - 1]}` : texts[0]
  return `There ${verb} ${list}.`
}

/** The segments "Approve all" left unapproved, which stop the step from completing. */
export interface ApproveBlocked {
  /** A QA error, a tag the source lacks or a change made meanwhile: the user fixes these. */
  toFix: string[]
  /** Open in someone else's editor. */
  held: string[]
}

/**
 * The segment numbers "Approve all" could not approve, in file order, or null
 * when none stops the step from completing. Rows it never approves (empty,
 * already approved, auto-approved) do not count. `indexOf` maps a translation
 * id to its row's index in document order, `numberOf` a row index to the
 * number the grid shows.
 */
export function blockedSegmentNumbers(
  skipped: SegmentBulkResult['skipped'],
  indexOf: (translationId: number) => number | undefined,
  numberOf: (rowIndex: number) => string,
): ApproveBlocked | null {
  const toFix: number[] = []
  const held: number[] = []
  for (const s of skipped) {
    const list = s.reason === 'held' ? held
      : s.reason === 'qa_error' || s.reason === 'tag_not_in_source' || s.reason === 'conflict' ? toFix
        : null
    const idx = indexOf(s.id)
    if (list && idx !== undefined) list.push(idx)
  }
  if (toFix.length + held.length === 0) return null
  const numbers = (rows: number[]) => rows.sort((a, b) => a - b).map(numberOf)
  return { toFix: numbers(toFix), held: numbers(held) }
}
