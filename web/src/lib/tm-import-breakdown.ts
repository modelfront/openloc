import type { TMImport, TMImportBreakdown } from '@/api/tms'
import { decodeLangPair } from './lang-pair'

/** One line of an import's breakdown: a reason units were left out, or
 *  what a conflict did to imported units. */
export interface BreakdownLine {
  /** The server's reason key, for test ids. */
  key: string
  label: string
  count: number
  /** What is known beyond the count: the file's statuses, the failed unit ids. */
  detail?: string
}

const REASONS: { key: keyof TMImportBreakdown & string; label: string }[] = [
  { key: 'kept_existing', label: 'Conflict: kept the existing entry' },
  { key: 'held_for_review', label: 'Conflict: held for review' },
  { key: 'duplicate_in_tm', label: 'Duplicate of a TM entry' },
  { key: 'duplicate_in_file', label: 'Duplicate within the file' },
  { key: 'not_confirmed', label: 'Not confirmed' },
  { key: 'locked', label: 'Locked (translate="no")' },
  { key: 'no_translation', label: 'No translation' },
  { key: 'no_source', label: 'No source' },
  { key: 'unreadable', label: 'Unreadable row' },
  { key: 'failed', label: 'Failed' },
]

/** The imported units that met a conflict, as the breakdown lists them. */
const CONFLICT_OUTCOMES: { key: keyof TMImportBreakdown & string; label: string }[] = [
  { key: 'overwritten', label: 'Conflict: replaced the translation of an entry' },
  { key: 'kept_both', label: 'Conflict: added beside an entry' },
]

/** What became of the imported units that met a conflict, without the
 *  outcomes that did not happen. */
export function importedConflictLines(b: TMImportBreakdown): BreakdownLine[] {
  return CONFLICT_OUTCOMES.flatMap(({ key, label }) => {
    const count = b[key]
    return typeof count === 'number' && count > 0 ? [{ key, label, count }] : []
  })
}

/** "93 × Proofread, 2 × Edited", the largest count first. */
function statusList(statuses: Record<string, number> | undefined): string | undefined {
  const entries = Object.entries(statuses ?? {})
  if (entries.length === 0) return undefined
  return entries
    .sort((a, b) => b[1] - a[1] || a[0].localeCompare(b[0]))
    .map(([status, n]) => `${n.toLocaleString()} × ${status}`)
    .join(', ')
}

/** "Units 12, 15 and 3 more": the breakdown names only the first failed units. */
function failedList(ids: string[] | undefined, failed: number): string | undefined {
  if (!ids?.length) return undefined
  const more = failed - ids.length
  return `${ids.length === 1 ? 'Unit' : 'Units'} ${ids.join(', ')}${more > 0 ? ` and ${more.toLocaleString()} more` : ''}`
}

/** The reasons an import left units out, in a fixed order, without the ones
 *  that did not happen. */
export function skippedLines(b: TMImportBreakdown): BreakdownLine[] {
  return REASONS.flatMap(({ key, label }) => {
    const count = b[key]
    if (typeof count !== 'number' || count <= 0) return []
    const detail = key === 'not_confirmed' ? statusList(b.not_confirmed_statuses)
      : key === 'failed' ? failedList(b.failed_unit_ids, count)
      : undefined
    return [{ key, label, count, detail }]
  })
}

/** The imported units in language pairs the TM does not declare, the largest
 *  count first. */
export function otherLanguagePairs(b: TMImportBreakdown): { source: string; target: string; count: number }[] {
  return Object.entries(b.other_language_pairs ?? {})
    .flatMap(([pair, count]) => {
      const decoded = decodeLangPair(pair)
      return decoded ? [{ ...decoded, count }] : []
    })
    .sort((a, b) => b.count - a.count || a.source.localeCompare(b.source) || a.target.localeCompare(b.target))
}

/** An import that waits to start or runs: its row still changes. */
export const isUnfinishedImport = (imp: Pick<TMImport, 'status'>) => imp.status === 'pending' || imp.status === 'processing'

/** What the app says instead of counts while an import has none: it waits to
 *  start, or counts the file's units. */
export function unfinishedImportText(imp: Pick<TMImport, 'status' | 'total_units'>): string | undefined {
  if (imp.status === 'pending') return 'Waiting to start. The server runs only a few imports at once, for your organization and in all.'
  if (imp.status === 'processing' && imp.total_units === 0) return 'Counting the units in the file...'
  return undefined
}

/** How far a running import is, in percent: every unit it has dealt with,
 *  imported or left out, of the units in the file. */
export function importProgress(imp: Pick<TMImport, 'imported' | 'skipped' | 'total_units'>): number {
  return imp.total_units > 0 ? ((imp.imported + imp.skipped) / imp.total_units) * 100 : 0
}
