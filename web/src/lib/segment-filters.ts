import { activeIssues, type QaFinding } from './qa-findings'
import type { DisplayStatus } from './segment-status'
import { displayStatusOfRow, REPETITION_REPEAT, REPETITION_SOURCE, type IndexRow, type RepetitionRole } from './editor-index'
import type { TextSearchOptions } from './text-search'

export type QAFilter = 'has_errors' | 'has_warnings' | 'has_info' | 'no_issues' | 'ignored'
/** 'first' keeps the first row of each repeated source, 'repeats_only' the
 *  later occurrences, and 'unique' the rows whose source occurs once: these
 *  three never overlap. 'repeated' is 'first' plus 'repeats_only', and
 *  'hide_repeats' is 'first' plus 'unique'. */
export type RepetitionFilter = 'all' | 'repeated' | 'first' | 'hide_repeats' | 'repeats_only' | 'unique'
export type LockFilter = 'all' | 'locked' | 'unlocked'

/** The last human edit of a row: who, and when in epoch milliseconds. */
export interface RowEdit {
  userId: number
  at: number
}

// Each list is empty = show all; a segment passes a list when it matches any
// value in it, and must pass every list. searchTarget matches the
// translation's active text. No exact match here.
export interface SegmentFilters extends Omit<TextSearchOptions, 'exactMatch'> {
  statuses: string[]
  origins: string[]
  qaFilters: QAFilter[]
  searchText: string    // searches source and/or target text (see scope flags)
  hasComments: boolean  // only segments carrying at least one comment
  hasNotes: boolean     // only segments carrying a note from the source file
  repetitions: RepetitionFilter
  locked: LockFilter
  /** TM match bounds in percent, inclusive; null is open. A bound leaves out
   *  rows without a TM match. */
  tmMatchMin: number | null
  tmMatchMax: number | null
  /** User ids; a row passes when one of them made its last human edit. */
  editedBy: number[]
  /** Last human edit bounds in epoch milliseconds, inclusive; null is open. */
  editedFrom: number | null
  editedTo: number | null
}

export const DEFAULT_FILTERS: SegmentFilters = {
  statuses: [],
  origins: [],
  qaFilters: [],
  searchText: '',
  searchSource: true,
  searchTarget: true,
  caseSensitive: false,
  useRegex: false,
  hasComments: false,
  hasNotes: false,
  repetitions: 'all',
  locked: 'all',
  tmMatchMin: null,
  tmMatchMax: null,
  editedBy: [],
  editedFrom: null,
  editedTo: null,
}

/** Ignored findings do not count as issues: a segment whose only findings are
 *  ignored is "no issues", and matches "ignored". */
function matchesQAFilter(filter: QAFilter, findings: QaFinding[]): boolean {
  switch (filter) {
    case 'has_errors': return activeIssues(findings).some(q => q.severity === 'error')
    case 'has_warnings': return activeIssues(findings).some(q => q.severity === 'warning')
    case 'has_info': return activeIssues(findings).some(q => q.severity === 'info')
    case 'no_issues': return activeIssues(findings).length === 0
    case 'ignored': return findings.some(q => q.ignored)
  }
}

function matchesRepetition(filter: RepetitionFilter, role: RepetitionRole): boolean {
  switch (filter) {
    case 'all': return true
    case 'repeated': return role !== 0
    case 'first': return role === REPETITION_SOURCE
    case 'hide_repeats': return role !== REPETITION_REPEAT
    case 'repeats_only': return role === REPETITION_REPEAT
    case 'unique': return role === 0
  }
}

/** The filters that need the job's edits (useEditorEdits) are set. */
export function isEditFilterActive(filters: SegmentFilters): boolean {
  return filters.editedBy.length > 0 || filters.editedFrom !== null || filters.editedTo !== null
}

/** A filter of the More filters row is set. */
export function isMoreFilterActive(filters: SegmentFilters): boolean {
  return filters.repetitions !== 'all' || filters.locked !== 'all' ||
    filters.tmMatchMin !== null || filters.tmMatchMax !== null || isEditFilterActive(filters)
}

/** How many groups of the Filter panel are set; the text search is not one. */
export function activeFilterGroups(f: SegmentFilters): number {
  return [
    f.statuses.length > 0, f.origins.length > 0, f.qaFilters.length > 0, f.hasComments, f.hasNotes,
    f.repetitions !== 'all', f.locked !== 'all', f.tmMatchMin !== null || f.tmMatchMax !== null,
    f.editedBy.length > 0, f.editedFrom !== null || f.editedTo !== null,
  ].filter(Boolean).length
}

export function isFilterActive(filters: SegmentFilters): boolean {
  return filters.statuses.length > 0 || filters.origins.length > 0 ||
    filters.qaFilters.length > 0 || filters.searchText !== '' ||
    filters.hasComments || filters.hasNotes || isMoreFilterActive(filters)
}

function matchesEdit(filters: SegmentFilters, edit: RowEdit | undefined): boolean {
  if (!edit) return false
  if (filters.editedBy.length > 0 && !filters.editedBy.includes(edit.userId)) return false
  if (filters.editedFrom !== null && edit.at < filters.editedFrom) return false
  return filters.editedTo === null || edit.at <= filters.editedTo
}

/** What the filters read besides the index rows. */
export interface FilterLookups {
  /** QA findings by translation id. */
  qa: Map<number, QaFinding[]>
  /** The segment ids the server text search found: empty while it has not
   *  answered, null when there is no search. */
  textMatches: ReadonlySet<number> | null
  /** Comment count by translation id; only translations with comments. */
  commentCounts?: Map<number, number>
  predictedBeforeStep?: ReadonlySet<number>
  /** Last human edit by segment id; null while not loaded, and then an edit
   *  filter matches nothing. */
  edits?: ReadonlyMap<number, RowEdit> | null
}

/** How many segments hold each display status — exactly what each status
 *  filter keeps, since both read displayStatusOfRow. */
export function countByDisplayStatus(
  rows: readonly IndexRow[],
  predictedBeforeStep?: ReadonlySet<number>,
): Record<DisplayStatus, number> {
  const counts: Record<DisplayStatus, number> = { untranslated: 0, pre_translated: 0, needs_review: 0, approved: 0, auto_approved: 0 }
  for (const row of rows) counts[displayStatusOfRow(row, predictedBeforeStep)]++
  return counts
}

/**
 * Returns the index positions of the rows that pass all active filters, in
 * document order; all of them when no filter is active.
 */
export function filterSegments(
  rows: readonly IndexRow[],
  filters: SegmentFilters,
  { qa, textMatches, commentCounts, predictedBeforeStep, edits }: FilterLookups,
): number[] {
  if (!isFilterActive(filters)) {
    return rows.map((_, i) => i)
  }
  const searching = filters.searchText !== '' && textMatches !== null
  const editFilter = isEditFilterActive(filters)
  const result: number[] = []

  for (let i = 0; i < rows.length; i++) {
    const row = rows[i]
    const tid = row.translationId

    // Status filter — uses the derived display status, so the
    // untranslated / pre_translated pills keep working after the enum collapse.
    if (filters.statuses.length > 0) {
      if (!filters.statuses.includes(displayStatusOfRow(row, predictedBeforeStep))) continue
    }

    if (filters.origins.length > 0) {
      if (!filters.origins.includes(row.origin)) continue
    }

    // QA filter
    if (filters.qaFilters.length > 0) {
      const findings = tid != null ? (qa.get(tid) ?? []) : []
      if (!filters.qaFilters.some(f => matchesQAFilter(f, findings))) continue
    }

    // An untranslated segment has no translation row, so it can't carry a
    // comment either.
    if (filters.hasComments) {
      if (tid == null || !((commentCounts?.get(tid) ?? 0) > 0)) continue
    }

    // Notes belong to the segment, so an untranslated row can carry them.
    if (filters.hasNotes && !row.hasNotes) continue

    if (!matchesRepetition(filters.repetitions, row.repetition)) continue
    if (filters.locked !== 'all' && row.locked !== (filters.locked === 'locked')) continue

    if (filters.tmMatchMin !== null || filters.tmMatchMax !== null) {
      if (row.tmMatch == null) continue
      if (filters.tmMatchMin !== null && row.tmMatch < filters.tmMatchMin) continue
      if (filters.tmMatchMax !== null && row.tmMatch > filters.tmMatchMax) continue
    }

    if (editFilter && !matchesEdit(filters, edits?.get(row.segmentId))) continue

    if (searching && !textMatches.has(row.segmentId)) continue

    result.push(i)
  }

  return result
}
