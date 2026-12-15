/**
 * The "who and when" of a TM entry: the last change on a match card, the
 * creation and the last change in its tooltip; the TM browser's Created and
 * Last changed cells; each side of an import conflict.
 */

import type { TMMatch } from '../api'
import { formatDateTime } from '@/lib/datetime-format'

/** "Oct 12, 2026, 2:32 PM · Anna Miller": the date alone when no user was
 *  recorded, "No date" for a file's unit that gives none. */
export function tmStampText(at: string | null | undefined, by: string): string {
  const when = at ? formatDateTime(at) : 'No date'
  return by ? `${when} · ${by}` : when
}

/** The name in a stored user label, "Anna Miller <anna@example.com>" →
 *  "Anna Miller"; a label with no email (a file's creationid) as it is. */
export function tmUserName(by: string): string {
  return by.replace(/\s*<[^<>]*>$/, '') || by
}

export interface TMEntryStamps {
  changed: string
  created: string
}

export function tmEntryStamps(m: Pick<TMMatch, 'created_at' | 'updated_at' | 'created_by' | 'updated_by'>): TMEntryStamps {
  return {
    changed: tmStampText(m.updated_at, m.updated_by),
    created: tmStampText(m.created_at, m.created_by),
  }
}
