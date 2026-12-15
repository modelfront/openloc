// The segmentation profiles table's rows: the Built-in chip, the mode chip,
// and actions that stay in place when a row has no delete.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, within } from '@testing-library/react'
import type { SegmentationProfile } from '@/api'
import { DataTable } from '@/components/ui/data-table'
import { TooltipProvider } from '@/components/ui/tooltip'
import { PROFILE_COLUMNS, type ProfileTableMeta } from './profile-columns'

afterEach(cleanup)

const profile = (id: number, over: Partial<SegmentationProfile> = {}): SegmentationProfile => ({
  id, name: `P${id}`, builtin: false, description: '', source_languages: [], definition: { mode: 'sentence' }, ...over,
} as unknown as SegmentationProfile)

function renderRows(rows: SegmentationProfile[], over: Partial<ProfileTableMeta> = {}) {
  const meta: ProfileTableMeta = { canWrite: true, busy: false, onCopy: vi.fn(), onExport: vi.fn(), onDelete: vi.fn(), ...over }
  render(
    <TooltipProvider>
      <DataTable columns={PROFILE_COLUMNS} data={rows} meta={meta as unknown as Record<string, unknown>} />
    </TooltipProvider>,
  )
}

const actionsCell = (rowIndex: number) => {
  const row = screen.getAllByRole('row')[rowIndex + 1]
  const cells = within(row).getAllByRole('cell')
  return cells[cells.length - 1].firstElementChild as HTMLElement
}

describe('segmentation profile rows', () => {
  it('shows the name alone and Built-in as a chip', () => {
    renderRows([profile(1, { name: 'Default', builtin: true }), profile(2, { name: 'Legal' })])
    expect(screen.getByText('Default', { exact: true })).toBeInTheDocument()
    expect(screen.queryByText(/\(built-in\)/)).not.toBeInTheDocument()
    expect(screen.getByTestId('segmentation-builtin-1')).toHaveTextContent('Built-in')
    expect(screen.queryByTestId('segmentation-builtin-2')).not.toBeInTheDocument()
  })

  it('keeps the same number of action slots on a built-in row, so the icons line up', () => {
    renderRows([profile(1, { builtin: true }), profile(2)])
    expect(screen.queryByTestId('segmentation-delete-1')).not.toBeInTheDocument()
    expect(screen.getByTestId('segmentation-delete-2')).toBeInTheDocument()
    expect(actionsCell(0).children.length).toBe(actionsCell(1).children.length)
  })

  it('leaves no empty delete slot for a reader, who has no delete on any row', () => {
    renderRows([profile(1, { builtin: true }), profile(2)], { canWrite: false })
    expect(actionsCell(0).children.length).toBe(1)
    expect(actionsCell(1).children.length).toBe(1)
  })
})
