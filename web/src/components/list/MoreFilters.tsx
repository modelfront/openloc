// The filters behind a bar's filter icon: each one in use shows as a removable
// chip before the icon, and the icon's menu offers the rest, so the bar stays
// one row and the icon keeps its place at the end. The chip and the menu render
// the same option rows, so they always offer the same choices.

import type { ReactNode } from 'react'
import { AddFilterMenu } from './AddFilterMenu'
import { FilterChip } from './FilterChip'

export interface MoreFilter {
  key: string
  label: string
  /** What the filter is set to; null while it narrows nothing. */
  value: string | null
  /** The picked option's icon, shown before the value. */
  valueIcon?: ReactNode
  /** Takes the filter off the bar. */
  onRemove: () => void
  /** The option rows; call `close` after a pick. */
  options: (close: () => void) => ReactNode
  /** False for a short fixed list, which needs no search box. */
  searchable?: boolean
}

export function MoreFilters({ filters, menuTestId, chipTestId = key => `filter-${key}`, size = 'md' }: {
  filters: MoreFilter[]
  menuTestId: string
  /** The test id of a filter's chip; `filter-<key>` by default. */
  chipTestId?: (key: string) => string
  size?: 'sm' | 'md'
}) {
  const unset = filters.filter(f => f.value == null)
  return (
    <>
      {filters.filter(f => f.value != null).map(f => (
        <FilterChip
          key={f.key}
          size={size}
          label={f.label}
          value={f.value}
          valueIcon={f.valueIcon}
          testId={chipTestId(f.key)}
          onRemove={f.onRemove}
          searchable={f.searchable}
          render={f.options}
        />
      ))}
      {unset.length > 0 && (
        <AddFilterMenu
          size={size}
          testId={menuTestId}
          filters={unset.map(f => ({ key: f.key, label: f.label, searchable: f.searchable, options: f.options }))}
        />
      )}
    </>
  )
}
