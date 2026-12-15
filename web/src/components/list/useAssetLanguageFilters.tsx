// The Source and Target filters of a list fetched whole (TMs, term bases), for
// AssetFilterBar's filter icon. Each offers the languages its rows hold.

import { useMemo } from 'react'
import type { AssetFilterSetters } from '@/hooks/use-asset-filters'
import { distinctLanguages, type AssetFilters, type AssetLanguages } from '@/lib/asset-filters'
import { languageOptionRows, useLanguageOptions } from './LanguageFilterChip'
import type { MoreFilter } from './MoreFilters'

/**
 * `languagesOf` must keep its identity across renders (a module function).
 * A filter is offered while its rows hold two or more languages, or while it is
 * set, so a URL-set filter can always be cleared.
 */
export function useAssetLanguageFilters<T>(
  rows: T[] | undefined,
  languagesOf: (row: T) => AssetLanguages,
  filters: AssetFilters,
  set: AssetFilterSetters,
): MoreFilter[] {
  const { sources, targets } = useMemo(() => distinctLanguages(rows, languagesOf), [rows, languagesOf])
  const sourceOptions = useLanguageOptions(sources, filters.source)
  const targetOptions = useLanguageOptions(targets, filters.target)
  const languageFilter = (key: 'source' | 'target', label: string, codes: string[], options: typeof sourceOptions): MoreFilter[] => {
    const value = filters[key]
    if (codes.length < 2 && value == null) return []
    return [{
      key,
      label,
      value: value?.toUpperCase() ?? null,
      onRemove: () => set[key](null),
      options: close => languageOptionRows(options, value, code => { set[key](code); close() }),
    }]
  }
  return [
    ...languageFilter('source', 'Source', sources, sourceOptions),
    ...languageFilter('target', 'Target', targets, targetOptions),
  ]
}
