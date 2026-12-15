import { describe, it, expect, vi, beforeEach } from 'vitest'
import { screen, fireEvent, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { waitForSave } from '@/test/debounced-save'
import { renderSection } from '@/test/tm-assignment-section'
import { reorderInGroup, type TMAssignmentItem } from './TMAssignmentSection'

// TMs in the reverse language pair in the project's TM list.

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/components/ui/combobox', async () => (await import('@/test/combobox-mock')).comboboxSelectMock)
vi.mock('@/components/ui/tooltip', async () => (await import('@/test/tooltip-mock')).tooltipPassthroughMock)

beforeEach(() => { vi.clearAllMocks() })

describe('TMAssignmentSection with TMs in the reverse pair', () => {
  it('offers a TM in the reverse pair and adds it read only', async () => {
    const user = userEvent.setup()
    const { onSave } = renderSection()
    expect(within(screen.getByTestId('add-tm-select')).getByRole('option', { name: 'FR source TM' })).toBeInTheDocument()
    await user.selectOptions(screen.getByTestId('add-tm-select'), '3')
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    expect(onSave.mock.calls.at(-1)![0]).toEqual([expect.objectContaining({ tmId: 3, mode: 'read' })])
  })

  it('shows a reversed TM row as Reversed, read only, with no overlap warning', () => {
    renderSection({ items: [{ id: 1, tmId: 3, mode: 'read_write', priority: 0 }] })
    expect(within(screen.getByTestId('tm-assignment-langs-3')).getByTestId('tm-assignment-reversed')).toBeInTheDocument()
    expect(screen.queryByTestId('tm-assignment-no-overlap')).toBeNull()
    const write = screen.getByTestId('tm-assignment-write-3') as HTMLInputElement
    expect(write.checked).toBe(false)
    expect(write.disabled).toBe(true)
    // Read stays on: a stored read_write must not let Read be unticked into a
    // row that does nothing.
    const read = screen.getByTestId('tm-assignment-read-3') as HTMLInputElement
    expect(read.checked).toBe(true)
    expect(read.disabled).toBe(true)
  })

  it('lets Read be ticked on a reversed row stored write-only, which is not read', async () => {
    const user = userEvent.setup()
    const { onSave } = renderSection({ items: [{ id: 1, tmId: 3, mode: 'write', priority: 0 }] })
    const read = screen.getByTestId('tm-assignment-read-3') as HTMLInputElement
    expect(read.checked).toBe(false)
    expect(read.disabled).toBe(false)
    await user.click(read)
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    expect(onSave.mock.calls.at(-1)![0]).toEqual([expect.objectContaining({ tmId: 3, mode: 'read_write' })])
  })

  // TM 3 is in the reverse pair and stored first; TM 1 is in the project's pair.
  const reversedStoredFirst: TMAssignmentItem[] = [
    { id: 1, tmId: 3, mode: 'read', priority: 0 },
    { id: 2, tmId: 1, mode: 'read_write', priority: 1 },
  ]
  const rowOrder = () => screen.getAllByTestId(/^tm-assignment-row-/).map(r => r.getAttribute('data-testid'))

  it('lists a reversed TM under the others, numbered top to bottom, never Master', () => {
    renderSection({ items: reversedStoredFirst })
    expect(rowOrder()).toEqual(['tm-assignment-row-1', 'tm-assignment-row-3'])
    const reversed = screen.getByTestId('tm-assignment-sequence-3')
    const forward = screen.getByTestId('tm-assignment-sequence-1')
    expect(forward).toHaveTextContent(/^1Master$/)
    expect(reversed).toHaveTextContent(/^2$/)
    expect(within(reversed).queryByTestId('tm-assignment-master')).toBeNull()
  })

  it('adds a TM in the project pair above the reversed ones', async () => {
    const user = userEvent.setup()
    const { onSave } = renderSection({ items: [{ id: 1, tmId: 3, mode: 'read', priority: 0 }] })
    await user.selectOptions(screen.getByTestId('add-tm-select'), '1')
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    expect(onSave.mock.calls.at(-1)![0]).toEqual([
      expect.objectContaining({ tmId: 1, mode: 'read_write', priority: 0 }),
      expect.objectContaining({ tmId: 3, mode: 'read', priority: 1 }),
    ])
    expect(rowOrder()).toEqual(['tm-assignment-row-1', 'tm-assignment-row-3'])
  })

  it('edits the row that was clicked when a reversed TM is stored above it', async () => {
    const user = userEvent.setup()
    const { onSave } = renderSection({ items: reversedStoredFirst })
    await user.click(screen.getByTestId('tm-assignment-write-1'))
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    const saved = onSave.mock.calls.at(-1)![0] as TMAssignmentItem[]
    expect(saved.find(r => r.tmId === 1)!.mode).toBe('read')
    expect(saved.find(r => r.tmId === 3)!.mode).toBe('read')
  })

  it('saves a penalty on the row it was typed in when a reversed TM is stored above it', async () => {
    // TM 3 already has the penalty typed on TM 1: a save that read the stored
    // order would see no change and send nothing.
    const { onSave } = renderSection({ items: [{ ...reversedStoredFirst[0], penaltyPct: 5 }, reversedStoredFirst[1]] })
    const penalty = screen.getByRole('spinbutton', { name: 'Penalty for EN→ES/FR TM' })
    fireEvent.change(penalty, { target: { value: '5' } })
    fireEvent.blur(penalty, { target: { value: '5' } })
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    const saved = onSave.mock.calls.at(-1)![0] as TMAssignmentItem[]
    expect(saved.find(r => r.tmId === 1)!.penaltyPct).toBe(5)
    expect(saved.find(r => r.tmId === 3)!.penaltyPct).toBe(5)
  })

  it('removing a row saves the rest in the order shown', async () => {
    const user = userEvent.setup()
    const { onSave } = renderSection({ items: [...reversedStoredFirst, { id: 3, tmId: 2, mode: 'read_write', priority: 2 }] })
    await user.click(screen.getByTestId('tm-assignment-remove-1'))
    await waitForSave(() => expect(onSave).toHaveBeenCalled())
    expect(onSave.mock.calls.at(-1)![0]).toEqual([
      expect.objectContaining({ tmId: 2, priority: 0 }),
      expect.objectContaining({ tmId: 3, priority: 1 }),
    ])
  })

  it('names both directions when no TM is left to add', () => {
    renderSection({
      projectTargetLanguages: ['es'],
      items: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0 }, { id: 2, tmId: 2, mode: 'read_write', priority: 1 }],
    })
    expect(screen.getByTestId('tm-assignment-add-row')).toHaveTextContent(/^No unassigned TMs for en → es or es → en\.$/)
  })

  it('names the project pairs "or the reverse" when the project has several targets', () => {
    renderSection({ items: [1, 2, 3].map((tmId, i) => ({ id: tmId, tmId, mode: 'read', priority: i })) })
    expect(screen.getByTestId('tm-assignment-add-row')).toHaveTextContent(/^No unassigned TMs for en → es, fr or the reverse\.$/)
  })

  it('names only the source when the project has no target yet', () => {
    renderSection({
      projectTargetLanguages: [],
      items: [{ id: 1, tmId: 1, mode: 'read_write', priority: 0 }, { id: 2, tmId: 2, mode: 'read_write', priority: 1 }],
    })
    expect(screen.getByTestId('tm-assignment-add-row')).toHaveTextContent(/^No unassigned TMs with source en\.$/)
  })

  // A drop reports positions inside the dragged row's own group.
  it('reorderInGroup moves a row inside its group and leaves the other group alone', () => {
    const row = (tmId: number, priority: number): TMAssignmentItem => ({ id: tmId, tmId, mode: 'read', priority })
    // Stored with the reversed TMs first: the list shows 1, 2, 5, then 3, 4.
    const groups = { forward: [row(1, 2), row(2, 3), row(5, 4)], reversed: [row(3, 0), row(4, 1)] }
    const order = (rows: TMAssignmentItem[]) => rows.map(r => [r.tmId, r.priority])
    expect(order(reorderInGroup(groups, 'reversed', 1, 0))).toEqual([[1, 0], [2, 1], [5, 2], [4, 3], [3, 4]])
    expect(order(reorderInGroup(groups, 'forward', 0, 1))).toEqual([[2, 0], [1, 1], [5, 2], [3, 3], [4, 4]])
  })
})
