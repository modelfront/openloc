import { useState } from 'react'
import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { SegmentFilterPanel } from './SegmentFilterPanel'
import { DEFAULT_FILTERS, type SegmentFilters } from '../lib/segment-filters'
import { clickDay, openPicker, PICKER_FLOW_TIMEOUT } from '@/test/deadline-picker'
import { expectTooltip } from '@/test/tooltip'

vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)

const mockGetEditorEdits = vi.fn()
vi.mock('../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../api')>()),
  getEditorEdits: (...args: unknown[]) => mockGetEditorEdits(...args),
}))

const EDITS = {
  segment_ids: [1, 2],
  user_ids: [7, 9],
  edited_at: ['2026-01-01T10:00:00Z', '2026-01-02T10:00:00Z'],
  editors: [{ id: 7, name: 'Ada' }, { id: 9, name: 'Grace' }],
}

// The editor owns the filters and hands the panel a patch callback; the
// harness merges each patch the same way.
function Harness({ initial, onChange }: { initial: Partial<SegmentFilters>; onChange: (f: SegmentFilters) => void }) {
  const [filters, setFilters] = useState<SegmentFilters>({ ...DEFAULT_FILTERS, ...initial })
  return (
    <SegmentFilterPanel editorId={42} filters={filters}
      onChange={patch => setFilters(f => { const next = { ...f, ...patch }; onChange(next); return next })} />
  )
}

function renderPanel(initial: Partial<SegmentFilters> = {}) {
  const onChange = vi.fn()
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<QueryClientProvider client={client}><Harness initial={initial} onChange={onChange} /></QueryClientProvider>)
  return { onChange }
}

beforeEach(() => {
  mockGetEditorEdits.mockReset()
})

describe('SegmentFilterPanel', () => {
  it.each([
    ['repeated', 'Repeated'],
    ['first', 'First occurrences'],
    ['hide_repeats', 'All except repeats'],
    ['repeats_only', 'Repetitions only'],
    ['unique', 'Unique only'],
  ] as const)('Repetitions: %s sets the repetition filter', async (value, label) => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderPanel()
    expect(screen.getByTestId('segment-filter-repetitions-all')).toHaveAttribute('aria-checked', 'true')
    await user.click(screen.getByRole('radio', { name: label }))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, repetitions: value })
    expect(screen.getByTestId(`segment-filter-repetitions-${value}`)).toHaveAttribute('aria-checked', 'true')
  })

  it.each(['locked', 'unlocked'] as const)('Locked: %s sets the lock filter', async value => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderPanel()
    await user.click(screen.getByTestId(`segment-filter-locked-${value}`))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, locked: value })
  })

  it('TM match %: typed bounds set the range, and emptying a bound removes it', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderPanel()
    await user.type(screen.getByTestId('segment-filter-match-min'), '75')
    await user.type(screen.getByTestId('segment-filter-match-max'), '99')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, tmMatchMin: 75, tmMatchMax: 99 })
    await user.clear(screen.getByTestId('segment-filter-match-min'))
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, tmMatchMin: null, tmMatchMax: 99 })
  })

  it('TM match %: a bound above 101 is clamped to 101', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderPanel()
    await user.type(screen.getByTestId('segment-filter-match-max'), '150')
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, tmMatchMax: 101 })
    expect(screen.getByTestId('segment-filter-match-max')).toHaveValue(101)
  })

  it('TM match %: a range whose start is above its end is marked invalid', () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    renderPanel({ tmMatchMin: 90, tmMatchMax: 80 })
    expect(screen.getByTestId('segment-filter-match-min')).toHaveAttribute('aria-invalid', 'true')
    expect(screen.getByTestId('segment-filter-match-max')).toHaveAttribute('aria-invalid', 'true')
  })

  it('Edited by: lists the job\'s editors once the edits load, and a pick sets the filter', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const user = userEvent.setup()
    const { onChange } = renderPanel()
    expect(mockGetEditorEdits).toHaveBeenCalledWith(42)
    const picker = await screen.findByRole('textbox', { name: 'Anyone' })
    await user.type(picker, '9')
    // The ids come back as numbers, as the row filter compares them.
    expect(onChange).toHaveBeenLastCalledWith({ ...DEFAULT_FILTERS, editedBy: [9] })
  })

  // A day picked as From starts at its first minute; as To, the bound takes in
  // the whole of its last minute, so an edit at 23:59:30 is still in.
  it('Edited: From starts the day, To ends it', async () => {
    mockGetEditorEdits.mockResolvedValue(EDITS)
    const { onChange } = renderPanel()
    await waitFor(() => expect(screen.getByTestId('segment-filter-edited-from')).toBeEnabled())

    openPicker('segment-filter-edited-from')
    clickDay('2026-01-02')
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ editedFrom: new Date(2026, 0, 2, 0, 0).getTime() }))

    openPicker('segment-filter-edited-to')
    clickDay('2026-01-03')
    expect(onChange).toHaveBeenLastCalledWith(expect.objectContaining({ editedTo: new Date(2026, 0, 3, 23, 59, 59, 999).getTime() }))
  }, PICKER_FLOW_TIMEOUT)

  it('Edited: the date bounds wait for the edits, and say so when they failed to load', async () => {
    mockGetEditorEdits.mockRejectedValue(new Error('boom'))
    renderPanel()
    const from = screen.getByTestId('segment-filter-edited-from')
    expect(from).toBeDisabled()
    expect(screen.getByTestId('segment-filter-edited-to')).toBeDisabled()
    // The hint sits on the frame around the disabled trigger, which still gets the pointer.
    await expectTooltip(from.parentElement!, /edits couldn't be loaded/i)
    await expectTooltip(screen.getByTestId('segment-filter-edited-to').parentElement!, /edits couldn't be loaded/i)
  })
})
