// The Split task dialog: the number of parts cuts the draft, and Save sends
// as many parts as the table shows.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import { toast } from 'sonner'
import { queryKeys } from '@/lib/query-keys'
import { SplitTaskDialog } from './SplitTaskDialog'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const setTaskParts = vi.fn()
const listTaskParts = vi.fn()
const getPartsLayout = vi.fn()
const reopenTaskPart = vi.fn()
const layout = (n: number) => ({ positions: Array.from({ length: n }, (_, i) => ({ position: i, words: 10 })) })
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  listTaskParts: (...a: unknown[]) => listTaskParts(...a),
  getPartsLayout: (...a: unknown[]) => getPartsLayout(...a),
  reopenTaskPart: (...a: unknown[]) => reopenTaskPart(...a),
  listClientAssignCandidates: () => Promise.resolve({ members: [], vendor_orgs: [] }),
  setTaskParts: (...a: unknown[]) => setTaskParts(...a),
}))

beforeEach(() => {
  getPartsLayout.mockResolvedValue(layout(9))
})

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

function renderDialog(onOpenChange: (open: boolean) => void = vi.fn()) {
  const client = new QueryClient()
  const ui = (open: boolean) => (
    <QueryClientProvider client={client}>
      <SplitTaskDialog open={open} onOpenChange={onOpenChange} projectId={1} jobId={2} taskId={3} subject="file.txt" />
    </QueryClientProvider>
  )
  const { rerender } = render(ui(true))
  // The bar keeps the dialog mounted between opens.
  return { client, reopen: () => { rerender(ui(false)); rerender(ui(true)) } }
}

const part = (id: number, start: number, end: number | null) => ({
  id, start_position: start, end_position: end, assigned_to: null, assignee_name: null, deadline: null,
  status: 'open' as const, completed_at: null, segments: 0, words: 0, confirmed: 0,
})

describe('SplitTaskDialog', () => {
  it('cuts the draft into the number of parts typed, and saves that many', async () => {
    listTaskParts.mockResolvedValue([])
    setTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    const count = screen.getByTestId('split-part-count')
    await userEvent.clear(count)
    await userEvent.type(count, '3')
    await screen.findByTestId('split-part-range-2')
    expect(screen.getByTestId('split-part-range-0')).toHaveTextContent('1–3 · 30 words')
    await userEvent.click(screen.getByTestId('split-save'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalled())
    const sent = setTaskParts.mock.calls[0][2] as { start_position: number }[]
    expect(sent.map(p => p.start_position)).toEqual([0, 3, 6])
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Task split into 3 parts'))
  })

  it('opens a split task on its own parts, with Parts showing how many it has', async () => {
    // Uneven, so a re-cut into even thirds (0, 3, 6) would show.
    listTaskParts.mockResolvedValue([part(1, 0, 2), part(2, 2, 7), part(3, 7, null)])
    renderDialog()
    await screen.findByTestId('split-part-range-2')
    await waitFor(() => expect(screen.getByTestId('split-part-count')).toHaveValue(3))
    expect(screen.getByTestId('split-part-range-0')).toHaveTextContent('1–2 · 20 words')
    expect(screen.getByTestId('split-part-range-1')).toHaveTextContent('3–7 · 50 words')
    expect(screen.getByTestId('split-part-range-2')).toHaveTextContent('8–9 · 20 words')
  })

  const D1 = '2030-01-01T00:00:00.000Z'
  const D2 = '2030-02-01T00:00:00.000Z'
  const D3 = '2030-03-01T00:00:00.000Z'
  const sent = () => setTaskParts.mock.calls[0][2] as { id?: number; start_position: number; deadline: string | null }[]
  const typeCount = async (n: string) => {
    const count = screen.getByTestId('split-part-count')
    await userEvent.clear(count)
    await userEvent.type(count, n)
  }

  it('cuts an edited draft again when Parts changes, each row keeping its own due date', async () => {
    listTaskParts.mockResolvedValue([{ ...part(1, 0, 2), deadline: D1 }, { ...part(2, 2, 7), deadline: D2 }, part(3, 7, null)])
    setTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-2')
    // An edit first: part 2 now starts at segment 5.
    const from = screen.getByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '5')
    await typeCount('2')
    await waitFor(() => expect(screen.queryByTestId('split-part-range-2')).toBeNull())
    expect(screen.getByTestId('split-part-range-0')).toHaveTextContent('1–4 · 40 words')
    await userEvent.click(screen.getByTestId('split-save'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalled())
    expect(sent().map(p => [p.id, p.start_position, p.deadline])).toEqual([[1, 0, D1], [2, 4, D2]])
    // A change to a split says so, not that the task was split anew.
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Split updated: 2 parts'))
  })

  it('cuts a two-digit number from the draft as it was, not from the cut at its first digit', async () => {
    getPartsLayout.mockResolvedValue(layout(30))
    listTaskParts.mockResolvedValue([part(1, 0, 10), part(2, 10, 20), { ...part(3, 20, null), deadline: D3 }])
    setTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-2')
    // "2" cuts 2 parts on the way to "25".
    await typeCount('25')
    await screen.findByTestId('split-part-range-24')
    await userEvent.click(screen.getByTestId('split-save'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalled())
    expect(sent()).toHaveLength(25)
    expect([sent()[2]!.id, sent()[2]!.deadline]).toEqual([3, D3])
  })

  it('takes no number of parts until the parts and segments have loaded', async () => {
    getPartsLayout.mockReturnValue(new Promise(() => {}))
    listTaskParts.mockResolvedValue([part(1, 0, 4), part(2, 4, null)])
    renderDialog()
    await waitFor(() => expect(listTaskParts).toHaveBeenCalled())
    expect(screen.getByTestId('split-part-count')).toBeDisabled()
  })

  it('keeps Save off while Parts says a number the table does not show', async () => {
    getPartsLayout.mockResolvedValue(layout(30))
    listTaskParts.mockResolvedValue([part(1, 0, 10), part(2, 10, 20), part(3, 20, null)])
    renderDialog()
    await screen.findByTestId('split-part-range-2')
    const from = screen.getByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '6')
    await typeCount('31')
    expect(await screen.findByText('Pick 2 to 30 parts: the file has 30 segments.')).toBeInTheDocument()
    expect(screen.getByTestId('split-save')).toHaveAttribute('aria-disabled', 'true')
  })

  it('keeps a completed part in place, says why Parts does not change, and keeps Save off', async () => {
    listTaskParts.mockResolvedValue([{ ...part(1, 0, 4), status: 'completed' as const }, part(2, 4, null)])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    // An edit first, so only the number of parts holds Save back.
    const from = screen.getByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '6')
    await typeCount('3')
    expect(await screen.findByText('Reopen the completed parts to change the number of parts.')).toBeInTheDocument()
    expect(screen.queryByTestId('split-part-range-2')).toBeNull()
    expect(screen.getByTestId('split-save')).toHaveAttribute('aria-disabled', 'true')
  })

  it('cuts the number of parts asked for once the completed part is reopened', async () => {
    listTaskParts.mockResolvedValue([{ ...part(1, 0, 4), status: 'completed' as const }, part(2, 4, null)])
    reopenTaskPart.mockResolvedValue(undefined)
    setTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    await typeCount('3')
    await userEvent.click(screen.getByTestId('split-part-reopen-0'))
    await screen.findByTestId('split-part-range-2')
    await userEvent.click(screen.getByTestId('split-save'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalled())
    expect(sent().map(p => p.start_position)).toEqual([0, 3, 6])
  })

  it('shows the stored number of parts again after a cancelled edit', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 2), part(2, 2, 7), part(3, 7, null)])
    const { reopen } = renderDialog()
    await screen.findByTestId('split-part-range-2')
    const count = screen.getByTestId('split-part-count')
    await userEvent.clear(count)
    await userEvent.type(count, '5')
    reopen()
    await screen.findByTestId('split-part-range-2')
    expect(screen.getByTestId('split-part-count')).toHaveValue(3)
  })

  it('caps the number of parts at the number of segments, and says so', async () => {
    listTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    const count = screen.getByTestId('split-part-count')
    await userEvent.clear(count)
    await userEvent.type(count, '20')
    expect(screen.getByText('Pick 2 to 9 parts: the file has 9 segments.')).toBeInTheDocument()
    expect(screen.getByTestId('split-evenly')).toHaveAttribute('aria-disabled', 'true')
  })

  it('shows no range for a part whose start is not a segment', async () => {
    listTaskParts.mockResolvedValue([])
    renderDialog()
    const from = await screen.findByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '0')
    expect(screen.queryByTestId('split-part-range-1')).toBeNull()
    expect(screen.getByTestId('split-save')).toHaveAttribute('aria-disabled', 'true')
  })

  it('keeps Save off on a stored split until something changes', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 4), part(2, 4, null)])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    expect(screen.getByTestId('split-save')).toHaveAttribute('aria-disabled', 'true')
    const from = screen.getByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '4')
    expect(screen.getByTestId('split-save')).not.toHaveAttribute('aria-disabled')
  })

  it('keeps Save and Cancel off while a merge is on its way', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 4), part(2, 4, null)])
    setTaskParts.mockReturnValue(new Promise(() => {}))
    renderDialog()
    const from = await screen.findByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '3')
    expect(screen.getByTestId('split-save')).not.toHaveAttribute('aria-disabled')
    await userEvent.click(screen.getByTestId('split-merge'))
    await userEvent.click(await screen.findByTestId('split-merge-confirm'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalledWith(2, 3, []))
    expect(screen.getByTestId('split-save')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByRole('button', { name: 'Cancel' })).toBeDisabled()
  })

  it('closes on a click outside until the draft is edited, then stays open', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 4), part(2, 4, null)])
    const onOpenChange = vi.fn()
    renderDialog(onOpenChange)
    await screen.findByTestId('split-part-range-1')
    await userEvent.click(document.body)
    expect(onOpenChange).toHaveBeenCalledWith(false, expect.anything())
    onOpenChange.mockClear()
    const from = screen.getByTestId('split-part-from-1')
    await userEvent.clear(from)
    await userEvent.type(from, '6')
    await userEvent.click(document.body)
    expect(onOpenChange).not.toHaveBeenCalled()
    // Escape still closes it.
    await userEvent.keyboard('{Escape}')
    expect(onOpenChange).toHaveBeenCalledWith(false, expect.anything())
  })

  it('asks before Merge takes the parts away', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 4), part(2, 4, null)])
    setTaskParts.mockResolvedValue([])
    renderDialog()
    await screen.findByTestId('split-part-range-1')
    await userEvent.click(screen.getByTestId('split-merge'))
    expect(setTaskParts).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('split-merge-confirm'))
    await waitFor(() => expect(setTaskParts).toHaveBeenCalledWith(2, 3, []))
  })

  it('keeps showing the merged parts while it closes, not the empty task the refetch brings', async () => {
    listTaskParts.mockResolvedValue([part(1, 0, 2), part(2, 2, 7), part(3, 7, null)])
    setTaskParts.mockResolvedValue([])
    const { client } = renderDialog()
    await screen.findByTestId('split-part-range-2')
    // After the merge the task has no parts.
    listTaskParts.mockResolvedValue([])
    await userEvent.click(screen.getByTestId('split-merge'))
    await userEvent.click(await screen.findByTestId('split-merge-confirm'))
    // The refetch has landed: the task has no parts now.
    await waitFor(() => expect(client.getQueryData(queryKeys.job.parts(2, 3))).toEqual([]))
    expect(screen.getByTestId('split-part-range-1')).toHaveTextContent('3–7 · 50 words')
    expect(screen.getByTestId('split-part-range-2')).toHaveTextContent('8–9 · 20 words')
  })
})
