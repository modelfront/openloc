// URL-backed filter state for the lists fetched whole (TMs, TM profiles, term
// bases). The lists filter in memory, but the filters live in the URL anyway,
// so a filtered view survives a refresh and can be shared, as on the projects
// list.

import { useCallback, useMemo } from 'react'
import { useSearchParams } from 'react-router-dom'
import type { AssetFilters } from '../lib/asset-filters'
import { useDebouncedUrlParam } from './useDebouncedUrlParam'
import { useUrlParamSetters } from './useUrlParamSetters'

/** Every param the asset filter bars own; Clear filters removes them all. */
export const ASSET_FILTER_PARAMS = ['q', 'regex', 'created_by', 'customer_id', 'source', 'target'] as const

function positiveId(raw: string | null): number | null {
  const n = raw != null ? Number(raw) : NaN
  return Number.isInteger(n) && n > 0 ? n : null
}

export interface AssetFilterSetters {
  q: (q: string) => void
  regex: (on: boolean) => void
  createdBy: (id: number | null) => void
  customerId: (id: number | null) => void
  source: (code: string | null) => void
  target: (code: string | null) => void
}

/**
 * The filters as the URL holds them, with `q` taken from the search box's own
 * state (`useDebouncedUrlParam`), so the list narrows as you type.
 */
export function useAssetFilters(): { filters: AssetFilters; set: AssetFilterSetters; clear: () => void } {
  const [params] = useSearchParams()
  const [q, setQ] = useDebouncedUrlParam('q')
  const { setParam, clearParams } = useUrlParamSetters()

  const regex = params.get('regex') === '1'
  const createdBy = positiveId(params.get('created_by'))
  const customerId = positiveId(params.get('customer_id'))
  const source = params.get('source') || null
  const target = params.get('target') || null
  const filters = useMemo(
    () => ({ q, regex, createdBy, customerId, source, target }),
    [q, regex, createdBy, customerId, source, target],
  )

  const set = useMemo<AssetFilterSetters>(() => ({
    q: setQ,
    regex: on => setParam('regex', on ? '1' : null),
    createdBy: id => setParam('created_by', id == null ? null : String(id)),
    customerId: id => setParam('customer_id', id == null ? null : String(id)),
    source: code => setParam('source', code),
    target: code => setParam('target', code),
  }), [setQ, setParam])

  const clear = useCallback(() => clearParams(ASSET_FILTER_PARAMS), [clearParams])

  return { filters, set, clear }
}
