// The file configurations table's rows: which one carries "Org default" and
// what its star does.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, fireEvent, render, screen } from '@testing-library/react'
import type { FilterProfile } from '@/api'
import { DataTable } from '@/components/ui/data-table'
import { TooltipProvider } from '@/components/ui/tooltip'
import { FILTER_PROFILE_COLUMNS, type FilterProfileTableMeta } from './profile-columns'

afterEach(cleanup)

const profile = (id: number, over: Partial<FilterProfile> = {}): FilterProfile => ({
  id, name: `P${id}`, format: 'json_i18n', builtin: false, org_default: false, description: '', options: {}, ...over,
} as FilterProfile)

function renderRows(rows: FilterProfile[], over: Partial<FilterProfileTableMeta> = {}) {
  const meta: FilterProfileTableMeta = {
    canWrite: true, busy: false, defaultIds: new Set(), onCopy: vi.fn(), onDelete: vi.fn(), onOrgDefault: vi.fn(), ...over,
  }
  const onRowClick = vi.fn()
  render(
    <TooltipProvider>
      <DataTable columns={FILTER_PROFILE_COLUMNS} data={rows} meta={meta as unknown as Record<string, unknown>} onRowClick={onRowClick} />
    </TooltipProvider>,
  )
  return { meta, onRowClick }
}

describe('file configuration rows', () => {
  it('labels the org default in effect, and no other row', () => {
    renderRows([profile(1, { builtin: true }), profile(2)], { defaultIds: new Set([1]) })
    expect(screen.getByTestId('filter-profile-org-default-1')).toHaveTextContent('Org default')
    expect(screen.queryByTestId('filter-profile-org-default-2')).not.toBeInTheDocument()
  })

  it('sets another configuration as the org default from its star, without opening the row', () => {
    const { meta, onRowClick } = renderRows([profile(1, { builtin: true }), profile(2)], { defaultIds: new Set([1]) })
    fireEvent.click(screen.getByTestId('filter-profile-set-default-2'))
    expect(meta.onOrgDefault).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: 2 }), true)
    expect(onRowClick).not.toHaveBeenCalled()
  })

  it('removes a default that was set', () => {
    const { meta } = renderRows([profile(1, { builtin: true }), profile(2, { org_default: true })], { defaultIds: new Set([2]) })
    fireEvent.click(screen.getByTestId('filter-profile-unset-default-2'))
    expect(meta.onOrgDefault).toHaveBeenCalledExactlyOnceWith(expect.objectContaining({ id: 2 }), false)
  })

  it('offers nothing to remove on the Default built-in that is in effect because none is set', () => {
    const { meta } = renderRows([profile(1, { builtin: true }), profile(2)], { defaultIds: new Set([1]) })
    const star = screen.getByTestId('filter-profile-builtin-default-1')
    expect(star).toHaveAttribute('aria-disabled', 'true')
    fireEvent.click(star)
    expect(meta.onOrgDefault).not.toHaveBeenCalled()
    expect(screen.queryByTestId('filter-profile-set-default-1')).not.toBeInTheDocument()
    expect(screen.queryByTestId('filter-profile-unset-default-1')).not.toBeInTheDocument()
  })

  it('offers no org default on a regex text configuration, which no project picks', () => {
    renderRows([profile(3, { format: 'regex', extensions: ['.dat'], options: { regex: { rules: [{ name: '', pattern: '(?P<source>a)' }] } } })])
    expect(screen.queryByTestId('filter-profile-set-default-3')).not.toBeInTheDocument()
    expect(screen.getByTestId('filter-profile-copy-3')).toBeInTheDocument()
    expect(screen.getByTestId('filter-profile-summary-3')).toHaveTextContent('1 rule')
    expect(screen.getByTestId('filter-profile-extensions-3')).toHaveTextContent('.dat')
    // It reads nothing but its endings: no "Also".
    expect(screen.getByText('Reads')).toBeInTheDocument()
  })

  it('keeps the label and drops the actions for a reader', () => {
    renderRows([profile(1, { builtin: true })], { canWrite: false, defaultIds: new Set([1]) })
    expect(screen.getByTestId('filter-profile-org-default-1')).toBeInTheDocument()
    expect(screen.queryByTestId('filter-profile-builtin-default-1')).not.toBeInTheDocument()
    expect(screen.queryByTestId('filter-profile-copy-1')).not.toBeInTheDocument()
  })

  it("shows a configuration's extra file endings under its name", () => {
    renderRows([profile(1, { builtin: true, extensions: [] }), profile(2, { extensions: ['.arb', '.arb-src'] })])
    expect(screen.getByTestId('filter-profile-extensions-2')).toHaveTextContent('.arb, .arb-src')
    expect(screen.getByTestId('filter-profile-extensions-2').parentElement).toHaveTextContent('Also reads .arb, .arb-src')
    expect(screen.queryByTestId('filter-profile-extensions-1')).not.toBeInTheDocument()
  })
})
