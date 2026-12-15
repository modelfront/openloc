import type { Scope } from '@/types/qa'

/** Which segments a QA run checks, by what it leaves out (`{}` on the wire is
 *  everything). The backend's qa.Scope. */
export type QAScope = Scope

export type QAScopeOrigin = 'ice' | 'exact_tm' | 'fuzzy_tm' | 'mt' | 'human' | 'file_import'
export type QAScopeStatus = 'untranslated' | 'draft' | 'confirmed'

/** The origins a scope can leave out, in display order. */
export const QA_SCOPE_ORIGINS: { key: QAScopeOrigin; label: string; description: string }[] = [
  { key: 'ice', label: 'ICE match', description: 'In-context TM match (101%)' },
  { key: 'exact_tm', label: '100% TM match', description: 'Exact TM match' },
  { key: 'fuzzy_tm', label: 'Fuzzy TM match', description: 'TM match below 100%' },
  { key: 'mt', label: 'MT', description: 'Machine translation, automatic post-editing included' },
  { key: 'human', label: 'Human', description: 'Typed by a person, or a machine or TM text a person edited' },
  { key: 'file_import', label: 'File import', description: 'Target text that came with an uploaded bilingual file' },
]

/** The statuses a scope can leave out, in display order. */
export const QA_SCOPE_STATUSES: { key: QAScopeStatus; label: string; description: string }[] = [
  { key: 'untranslated', label: 'Untranslated', description: 'No target text yet' },
  { key: 'draft', label: 'Draft', description: 'Translated, not confirmed' },
  { key: 'confirmed', label: 'Confirmed', description: 'Confirmed or auto-approved' },
]

/** A stored or partial scope with every field set (a profile made before
 *  scopes, or `{}`, reads as the default). */
export function normalizeQAScope(scope: Partial<QAScope> | null | undefined): QAScope {
  return {
    exclude_locked: !!scope?.exclude_locked,
    exclude_origins: [...(scope?.exclude_origins ?? [])],
    exclude_statuses: [...(scope?.exclude_statuses ?? [])],
  }
}

/** The list with `key` in it or not, every other entry kept in order. Shared
 *  by the QA and step scope checkboxes. */
export function withMember<K extends string>(list: K[], key: K, member: boolean): K[] {
  const rest = list.filter(k => k !== key)
  return member ? [...rest, key] : rest
}
