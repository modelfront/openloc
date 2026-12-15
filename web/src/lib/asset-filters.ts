// Filters of the lists fetched whole (TMs, term bases): one pure function over
// the rows, and the options each filter offers, taken from the rows themselves
// (an option that can only ever give "no results" is noise; see creators.ts).

export interface AssetFilters {
  q: string
  regex: boolean
  createdBy: number | null
  customerId: number | null
  source: string | null
  target: string | null
}

export interface AssetLanguages {
  source: string | null | undefined
  targets: readonly string[] | null | undefined
}

interface AssetRow {
  name: string
  created_by?: number | null
}

/**
 * The fields a list can filter on beyond name and creator. A list without
 * `customer` has no Customer filter, one without `languages` no Source or
 * Target, and those params in its URL narrow nothing: a term base list opened
 * with a TM list's `customer_id` shows every term base.
 */
export interface AssetFields<T> {
  customer?: (row: T) => number | null | undefined
  languages?: (row: T) => AssetLanguages
}

/**
 * The rows every filter the list has keeps. `matchName` is the name search
 * (hooks/use-name-match.ts); undefined while a regex is still running, and
 * then so is the result.
 */
export function filterAssets<T extends AssetRow>(
  rows: T[] | undefined,
  f: AssetFilters,
  fields: AssetFields<T>,
  matchName: ((name: string) => boolean) | undefined,
): T[] | undefined {
  if (!matchName) return undefined
  const customerId = fields.customer ? f.customerId : null
  const languagesOf = fields.languages
  return rows?.filter(r => {
    if (!matchName(r.name)) return false
    if (f.createdBy != null && r.created_by !== f.createdBy) return false
    if (customerId != null && fields.customer?.(r) !== customerId) return false
    if (!languagesOf || (f.source == null && f.target == null)) return true
    const langs = languagesOf(r)
    if (f.source != null && langs.source !== f.source) return false
    if (f.target != null && !(langs.targets ?? []).includes(f.target)) return false
    return true
  })
}

export interface CustomerRef {
  id: number
  name: string
}

/** Unique customers across `rows`, sorted by name. A row whose customer has no name (deleted) adds none. */
export function distinctCustomers(rows: { customer_id?: number | null; customer_name?: string | null }[] | undefined): CustomerRef[] {
  const byId = new Map<number, string>()
  for (const r of rows ?? []) {
    const name = r.customer_name?.trim()
    if (r.customer_id != null && name && !byId.has(r.customer_id)) byId.set(r.customer_id, name)
  }
  return [...byId].map(([id, name]) => ({ id, name })).sort((a, b) => a.name.localeCompare(b.name))
}

/** The source languages and the target languages present across `rows`, each sorted. */
export function distinctLanguages<T>(rows: T[] | undefined, languagesOf: (row: T) => AssetLanguages): { sources: string[]; targets: string[] } {
  const sources = new Set<string>()
  const targets = new Set<string>()
  for (const r of rows ?? []) {
    const langs = languagesOf(r)
    if (langs.source) sources.add(langs.source)
    for (const t of langs.targets ?? []) targets.add(t)
  }
  return { sources: [...sources].sort(), targets: [...targets].sort() }
}

/** How many filters narrow a list with these fields: the Regex option alone narrows nothing. */
export function activeAssetFilterCount(f: AssetFilters, fields: { customer?: unknown; languages?: unknown } = {}): number {
  return [
    f.q.trim() !== '',
    f.createdBy != null,
    fields.customer != null && f.customerId != null,
    fields.languages != null && f.source != null,
    fields.languages != null && f.target != null,
  ].filter(Boolean).length
}

/** A TM's languages, as chosen when it was created. */
export function tmLanguages(tm: { source_language?: string | null; target_languages?: string[] | null }): AssetLanguages {
  return { source: tm.source_language, targets: tm.target_languages }
}

/**
 * A term base's languages: its source, and as targets every other language its
 * terms are in. `languages` comes from the list query only, so a row that
 * entered the cache from a create response falls back to the declared targets.
 */
export function termBaseLanguages(base: { source_language: string; target_languages?: string[] | null; languages?: string[] | null }): { source: string; targets: string[] } {
  const present = base.languages?.length ? base.languages : [base.source_language, ...(base.target_languages ?? [])]
  return { source: base.source_language, targets: present.filter(l => l && l !== base.source_language) }
}

/** What the TM list filters on. */
export const TM_FIELDS = {
  customer: (tm: { customer_id?: number | null }) => tm.customer_id,
  languages: tmLanguages,
}

/** What the term base list filters on: term bases have no customer. */
export const TERM_BASE_FIELDS = {
  languages: termBaseLanguages,
}
