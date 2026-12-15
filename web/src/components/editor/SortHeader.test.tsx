import { describe, expect, it, vi } from 'vitest'
import { render, screen } from '@testing-library/react'
import { SortHeader } from './SegmentGrid'
import type { SegmentSort, SortColumn } from '@/lib/segment-sort'

const header = (column: SortColumn, sort: SegmentSort) => {
  render(<SortHeader column={column} label={column} sort={sort} onSortChange={vi.fn()} />)
  return screen.getByTestId(column === 'source' ? 'segment-sort' : `segment-sort-${column}`)
}

describe('SortHeader', () => {
  // The "length" tag says how the Source column sorts; no other header shows it.
  it('tags only the Source header while the grid sorts by length', () => {
    expect(header('source', 'length_asc')).toHaveTextContent('length')
    expect(header('target', 'length_asc')).not.toHaveTextContent('length')
    expect(header('match', 'length_desc')).not.toHaveTextContent('length')
  })
})
