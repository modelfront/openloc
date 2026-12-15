import { request } from './request'
import { downloadFrom } from './download'

/** One side of a held conflict: its target, when it last changed and by whom. */
export interface TMConflictTarget {
  text: string
  rich_text: string
  /** RFC 3339; null for a unit whose file gives no date. */
  date: string | null
  by: string
}

/** A unit an import held for review, beside the entry it conflicts with. */
export interface TMImportConflict {
  id: number
  /** The import that held it; null and "" once that import is gone. */
  import_id: number | null
  file_name: string
  position: number
  unit_id: string
  source_language: string
  target_language: string
  source_text: string
  source_rich_text: string
  /** The entry as it is now; null when it is gone, and then taking the
   *  incoming unit adds it as a new entry. */
  existing: TMConflictTarget | null
  incoming: TMConflictTarget
}

export interface TMConflictPage {
  data: TMImportConflict[]
  cursor: number
  has_more: boolean
  /** How many wait; on the first page only. */
  total?: number
}

/** A person's decision on held conflicts. */
export type TMConflictResolution = 'keep_existing' | 'take_incoming' | 'keep_both'

/** One page of the TM's held conflicts, in the order they were held. */
export const listTMConflicts = (tmId: number, cursor = 0, limit = 50) =>
  request<TMConflictPage>(`/tms/${tmId}/conflicts?cursor=${cursor}&limit=${limit}`)

/** A decision on one held conflict. Answers how many it decided: 0 when
 *  someone decided it meanwhile. */
export const resolveTMConflict = (tmId: number, resolution: TMConflictResolution, id: number) =>
  request<{ data: { resolved: number } }>(`/tms/${tmId}/conflicts/resolve`, {
    method: 'POST',
    body: JSON.stringify({ resolution, ids: [id] }),
  }).then(r => r.data.resolved)

/** A decision on every held conflict of the TM. One call decides a bounded
 *  number and says whether more wait, so this repeats until none does.
 *  Answers how many it decided. */
export async function resolveAllTMConflicts(tmId: number, resolution: TMConflictResolution) {
  let resolved = 0
  for (;;) {
    const { data } = await request<{ data: { resolved: number; more: boolean } }>(`/tms/${tmId}/conflicts/resolve`, {
      method: 'POST',
      body: JSON.stringify({ resolution, all: true }),
    })
    resolved += data.resolved
    if (!data.more) return resolved
  }
}

/** The held conflicts as a download: a CSV table with both targets, or the
 *  incoming units as TMX, to correct and import again. */
export type TMConflictExportFormat = 'csv' | 'tmx'

export const downloadTMConflicts = (tmId: number, format: TMConflictExportFormat) =>
  downloadFrom(`/tms/${tmId}/conflicts/export?format=${format}`, `conflicts to review.${format}`)
