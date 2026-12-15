import type { IndexRow } from './editor-index'

/** The order the editor grid shows its rows in. */
export type SegmentSort =
  | 'document'
  | 'source_asc' | 'source_desc' | 'length_asc' | 'length_desc'
  | 'target_asc' | 'target_desc'
  | 'match_desc' | 'match_asc'

/** The grid columns whose header opens a sort menu. */
export type SortColumn = 'source' | 'target' | 'match'

export interface SortOption { value: SegmentSort; label: string }

const DOCUMENT: SortOption = { value: 'document', label: 'Document order' }

/** Each sortable column's menu; every menu also offers document order. */
export const SORT_OPTIONS_BY_COLUMN: Record<SortColumn, SortOption[]> = {
  source: [
    DOCUMENT,
    { value: 'source_asc', label: 'Source A–Z' },
    { value: 'source_desc', label: 'Source Z–A' },
    { value: 'length_asc', label: 'Shortest first' },
    { value: 'length_desc', label: 'Longest first' },
  ],
  target: [
    DOCUMENT,
    { value: 'target_asc', label: 'Translation A–Z' },
    { value: 'target_desc', label: 'Translation Z–A' },
  ],
  match: [
    DOCUMENT,
    { value: 'match_desc', label: 'Highest match first' },
    { value: 'match_asc', label: 'Lowest match first' },
  ],
}

/** The column whose header owns a sort; none for document order. */
export function sortColumn(sort: SegmentSort): SortColumn | null {
  if (sort === 'document') return null
  if (sort.startsWith('target')) return 'target'
  if (sort.startsWith('match')) return 'match'
  return 'source'
}

// Rows with no TM percentage follow every TM row, in this order, whichever
// way the match sort runs. A TM percentage is at most 101, so the tail starts
// well above it; rows with no target text follow every ranked one.
const MATCH_TAIL: Record<string, number> = { ape: 1000, mt: 1001, file_import: 1002 }
const NO_MATCH = 1003
const LAST = 2 ** 31 - 1

/** A TM row's percentage; one without a stored percentage is an exact match. */
function tmPercent(r: IndexRow): number | null {
  if (r.tmMatch != null) return r.tmMatch
  return r.origin === 'tm' ? 100 : null
}

function matchKey(r: IndexRow, sign: 1 | -1): number {
  const p = r.translationId == null ? null : tmPercent(r)
  if (p != null) return sign * p
  return MATCH_TAIL[r.origin] ?? NO_MATCH
}

const KEYS: Record<Exclude<SegmentSort, 'document'>, (r: IndexRow) => number> = {
  source_asc: r => r.sourceRank,
  source_desc: r => -r.sourceRank,
  length_asc: r => r.sourceLength,
  length_desc: r => -r.sourceLength,
  target_asc: r => (r.targetRank < 0 ? LAST : r.targetRank),
  target_desc: r => (r.targetRank < 0 ? LAST : -r.targetRank),
  match_desc: r => matchKey(r, -1),
  match_asc: r => matchKey(r, 1),
}

// A key stays within ±2^31 either way, so a row's file times 2^32 plus its
// key orders by file first, then by key.
const FILE = 2 ** 32

/**
 * What the sort reads of each row, in index order: its file, then its key.
 * Empty in document order. The caller keeps the keys until the index loads
 * again, so a save never moves a row.
 */
export function sortKeys(rows: readonly IndexRow[], sort: SegmentSort): number[] {
  if (sort === 'document') return []
  const key = KEYS[sort]
  return rows.map(r => r.fileIdx * FILE + key(r))
}

/**
 * Every index position in the sort's order, within each file: the files keep
 * their order and stay together, so each keeps its header in a multi-file
 * editor. Rows that tie keep document order, so the repetitions of a source
 * stay together and in file order.
 */
export function sortOrder(keys: readonly number[]): number[] {
  return keys.map((_, i) => i).sort((a, b) => keys[a] - keys[b] || a - b)
}

/** The index positions the filters kept, in the sort's order; as they are in document order (no order). */
export function inSortOrder(indices: number[], order: number[] | null): number[] {
  if (!order) return indices
  if (indices.length === order.length) return order
  const kept = new Set(indices)
  return order.filter(i => kept.has(i))
}
