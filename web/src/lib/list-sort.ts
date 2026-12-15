/**
 * A paged list's order in a URL's sort parameter: comma-separated keys, each
 * ascending or, with a leading "-", descending ("status,-updated"). The
 * server sorts; this module only reads and writes the parameter.
 */

export interface SortLevel<K extends string> {
  key: K
  desc: boolean
}

/**
 * The levels in a sort parameter. Unknown, repeated and extra keys are
 * dropped rather than sent, so an old or edited link still loads the list.
 */
export function parseSortParam<K extends string>(param: string | null, keys: readonly K[], maxLevels: number): SortLevel<K>[] {
  const levels: SortLevel<K>[] = []
  for (const raw of (param ?? '').split(',')) {
    const desc = raw.startsWith('-')
    const key = (desc ? raw.slice(1) : raw) as K
    if (keys.includes(key) && !levels.some(l => l.key === key) && levels.length < maxLevels) {
      levels.push({ key, desc })
    }
  }
  return levels
}

/** The sort parameter for some levels; null for none. */
export function formatSortParam<K extends string>(levels: SortLevel<K>[]): string | null {
  return levels.map(l => (l.desc ? '-' : '') + l.key).join(',') || null
}
