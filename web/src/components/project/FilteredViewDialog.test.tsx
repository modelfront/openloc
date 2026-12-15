// The Create view dialog: the server's preview counts each task and draws
// the repeated words and the others' at each TM match percent, the Not
// captured task appears only when segments are left, Start from fills in a
// set of filters, and Create sends the tasks in order with their filters,
// linguists and the rest's linguist.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import { FilteredViewDialog } from './FilteredViewDialog'

const previewFilteredView = vi.fn()
const createFilteredView = vi.fn()
const fetchFilteredViewMatchSpread = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  previewFilteredView: (...a: unknown[]) => previewFilteredView(...a),
  fetchFilteredViewMatchSpread: (...a: unknown[]) => fetchFilteredViewMatchSpread(...a),
  createFilteredView: (...a: unknown[]) => createFilteredView(...a),
  listClientAssignCandidates: () => Promise.resolve({ members: [], vendor_orgs: [] }),
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

beforeEach(() => {
  fetchFilteredViewMatchSpread.mockResolvedValue({ repetitions: { segments: 0, words: 0 }, matches: [] })
})

function renderDialog(onOpenChange = vi.fn()) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <FilteredViewDialog open onOpenChange={onOpenChange} projectId={1} taskIds={[11, 12, 13]} subject="3 files" />
    </QueryClientProvider>,
  )
  return onOpenChange
}

describe('FilteredViewDialog', () => {
  it('opens with one Repetitions task only, and Add task adds a TM match 99–101 task', async () => {
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: unknown[]) =>
      Promise.resolve({ tasks: filters.map(() => ({ segments: 2, words: 4 })), rest: { segments: 5, words: 20 } }))
    renderDialog()
    expect(await screen.findByTestId('view-task-size-0')).toBeInTheDocument()
    expect(screen.queryByTestId('view-task-1')).not.toBeInTheDocument()
    expect(previewFilteredView).toHaveBeenCalledWith(1, [11, 12, 13], [{ kind: 'repetitions', min_match: null, max_match: null }])
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(screen.getByTestId('view-task-range-label-1')).toHaveTextContent('99–101 %')
  })

  it('shows each task\'s counts and the rest task, and creates the tasks in order', async () => {
    previewFilteredView.mockResolvedValue({ tasks: [{ segments: 2, words: 4 }, { segments: 3, words: 9 }], rest: { segments: 5, words: 20 } })
    createFilteredView.mockResolvedValue({ id: 9, tasks: [{}, {}, {}] })
    const onOpenChange = renderDialog()
    await userEvent.click(screen.getByTestId('view-add-task'))
    // Segments over words, one line each.
    const sizeOf = (key: string) => [...screen.getByTestId(`view-task-size-${key}`).children].map(c => c.textContent)
    await waitFor(() => expect(sizeOf('1')).toEqual(['3 segments', '9 words']))
    expect(sizeOf('0')).toEqual(['2 segments', '4 words'])
    expect(sizeOf('rest')).toEqual(['5 segments', '20 words'])
    expect(previewFilteredView).toHaveBeenCalledWith(1, [11, 12, 13], [
      { kind: 'repetitions', min_match: null, max_match: null },
      { kind: 'tm_match', min_match: 99, max_match: 101 },
    ])
    await userEvent.click(screen.getByTestId('view-create'))
    await waitFor(() => expect(createFilteredView).toHaveBeenCalled())
    const [projectId, taskIds, tasks, rest] = createFilteredView.mock.calls[0]
    expect(projectId).toBe(1)
    expect(taskIds).toEqual([11, 12, 13])
    expect(tasks.map((t: { kind: string }) => t.kind)).toEqual(['repetitions', 'tm_match'])
    expect(rest).toEqual({ assigned_to: null, deadline: null })
    await waitFor(() => expect(onOpenChange).toHaveBeenCalledWith(false))
  })

  it('draws the words at each TM match percent, and Start from replaces the filters', async () => {
    const matches = [{ match: 101, segments: 1, words: 3 }, { match: 95, segments: 2, words: 5 }, { match: null, segments: 3, words: 16 }]
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: unknown[]) =>
      Promise.resolve({ tasks: filters.map(() => ({ segments: 2, words: 4 })), rest: { segments: 5, words: 20 } }))
    fetchFilteredViewMatchSpread.mockResolvedValue({ repetitions: { segments: 2, words: 6 }, matches })
    renderDialog()
    const bar = await screen.findByTestId('view-match-bar')
    expect(bar).toHaveTextContent('Repetitions and TM matches of the 30 words')
    expect(bar).toHaveTextContent('Repetitions · 6 words')
    expect(bar).toHaveTextContent('No match · 16 words')
    const slices = [...bar.querySelectorAll('[data-testid^="view-match-"]')].map(e => e.getAttribute('data-testid'))
    expect(slices).toEqual(['view-match-repetitions', 'view-match-101', 'view-match-95', 'view-match-none'])
    expect(screen.getByTestId('view-match-95').style.width).toBe(`${(5 / 30) * 100}%`)
    expect(screen.queryByTestId('view-preset-high')).not.toBeInTheDocument()
    expect(screen.getByTestId('view-preset-repetitions')).toHaveTextContent('Repetitions + Not captured')
    expect(screen.getByTestId('view-preset-repetitions')).toHaveAttribute('aria-pressed', 'true')
    await userEvent.click(screen.getByTestId('view-preset-bands'))
    expect(screen.getByTestId('view-preset-bands')).toHaveAttribute('aria-pressed', 'true')
    expect(screen.getByTestId('view-preset-repetitions')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.getByTestId('view-task-range-label-1')).toHaveTextContent(/^101–101 %$/)
    expect(screen.getByTestId('view-task-range-label-5')).toHaveTextContent('75–84 %')
    await waitFor(() => expect(previewFilteredView).toHaveBeenLastCalledWith(1, [11, 12, 13], [
      { kind: 'repetitions', min_match: null, max_match: null },
      { kind: 'tm_match', min_match: 101, max_match: 101 },
      { kind: 'tm_match', min_match: 100, max_match: 100 },
      { kind: 'tm_match', min_match: 95, max_match: 99 },
      { kind: 'tm_match', min_match: 85, max_match: 94 },
      { kind: 'tm_match', min_match: 75, max_match: 84 },
    ]))
    // The bar depends on the tasks only: changing the filters reads it no more.
    expect(fetchFilteredViewMatchSpread).toHaveBeenCalledTimes(1)
    expect(fetchFilteredViewMatchSpread).toHaveBeenCalledWith(1, [11, 12, 13])
    await waitFor(() => expect(screen.getByTestId('view-create')).toHaveTextContent('Create 7 tasks'))
    expect(screen.getByTestId('view-task-rest')).toHaveTextContent('Not captured')
  })

  it('keeps the Not captured task, with its last counts, while the new counts load', async () => {
    previewFilteredView.mockResolvedValueOnce({ tasks: [{ segments: 2, words: 4 }], rest: { segments: 5, words: 20 } })
    renderDialog()
    expect(await screen.findByTestId('view-task-size-rest')).toHaveTextContent('5 segments')
    // The next preview never answers: the dialog is still counting.
    previewFilteredView.mockReturnValue(new Promise(() => {}))
    await userEvent.click(screen.getByTestId('view-add-task'))
    await waitFor(() => expect(previewFilteredView).toHaveBeenCalledTimes(2))
    expect(screen.getByTestId('view-task-rest')).toBeInTheDocument()
    expect(screen.getByTestId('view-task-size-rest')).toHaveTextContent('5 segments')
  })

  it('shows no Not captured task when the filters take every segment', async () => {
    previewFilteredView.mockResolvedValue({ tasks: [{ segments: 2, words: 4 }, { segments: 3, words: 9 }], rest: { segments: 0, words: 0 } })
    renderDialog()
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(await screen.findByTestId('view-no-rest')).toBeInTheDocument()
    expect(screen.queryByTestId('view-task-size-rest')).not.toBeInTheDocument()
    expect(screen.getByTestId('view-create')).toHaveTextContent('Create 2 tasks')
  })

  it('refuses to create a task that would hold no segment', async () => {
    previewFilteredView.mockResolvedValue({ tasks: [{ segments: 2, words: 4 }, { segments: 0, words: 0 }], rest: { segments: 5, words: 20 } })
    renderDialog()
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(await screen.findByText(/Task 2 has no segments/)).toBeInTheDocument()
    expect(screen.getByTestId('view-create')).toHaveAttribute('aria-disabled', 'true')
  })

  it('adds the Repetitions task back at the top after it was removed, once only', async () => {
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: unknown[]) =>
      Promise.resolve({ tasks: filters.map(() => ({ segments: 2, words: 4 })), rest: { segments: 5, words: 20 } }))
    renderDialog()
    await screen.findByTestId('view-task-size-0')
    expect(screen.getByTestId('view-add-repetitions')).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(screen.getByTestId('view-add-task'))
    await userEvent.click(screen.getByTestId('view-task-remove-0'))
    expect(screen.getByTestId('view-task-0')).toHaveTextContent('1 · TM match')
    await userEvent.click(screen.getByTestId('view-add-repetitions'))
    expect(screen.getByTestId('view-task-0')).toHaveTextContent('1 · Repetitions')
    expect(screen.getByTestId('view-task-1')).toHaveTextContent('2 · TM match')
    expect(screen.getByTestId('view-add-repetitions')).toHaveAttribute('aria-disabled', 'true')
  })

  it('removes the tasks that hold no segment in one click', async () => {
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: { kind: string }[]) =>
      Promise.resolve({ tasks: filters.map(f => (f.kind === 'repetitions' ? { segments: 2, words: 4 } : { segments: 0, words: 0 })), rest: { segments: 5, words: 20 } }))
    renderDialog()
    await screen.findByTestId('view-task-size-0')
    await userEvent.click(screen.getByTestId('view-preset-bands'))
    expect(await screen.findByText(/Task 2 has no segments/)).toBeInTheDocument()
    await userEvent.click(screen.getByTestId('view-remove-empty'))
    expect(screen.queryByTestId('view-task-1')).not.toBeInTheDocument()
    await waitFor(() => expect(screen.getByTestId('view-create')).toHaveTextContent('Create 2 tasks'))
    expect(screen.queryByTestId('view-remove-empty')).not.toBeInTheDocument()
  })

  it('offers no removal when every task is empty', async () => {
    previewFilteredView.mockResolvedValue({ tasks: [{ segments: 0, words: 0 }], rest: { segments: 5, words: 20 } })
    renderDialog()
    expect(await screen.findByText(/Task 1 has no segments/)).toBeInTheDocument()
    expect(screen.queryByTestId('view-remove-empty')).not.toBeInTheDocument()
  })

  it('moves a TM match range with the slider thumbs, and asks the server for the new range', async () => {
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: unknown[]) =>
      Promise.resolve({ tasks: filters.map(() => ({ segments: 2, words: 4 })), rest: { segments: 5, words: 20 } }))
    renderDialog()
    await userEvent.click(screen.getByTestId('view-add-task'))
    const [lower, upper] = within(screen.getByTestId('view-task-range-1')).getAllByRole('slider')
    expect(lower).toHaveAccessibleName('Task 2 lowest TM match')
    expect(upper).toHaveAccessibleName('Task 2 highest TM match')
    lower.focus()
    await userEvent.keyboard('{PageDown}{ArrowLeft}')
    expect(screen.getByTestId('view-task-range-label-1')).toHaveTextContent('88–101 %')
    await waitFor(() => expect(previewFilteredView).toHaveBeenLastCalledWith(1, [11, 12, 13], [
      { kind: 'repetitions', min_match: null, max_match: null },
      { kind: 'tm_match', min_match: 88, max_match: 101 },
    ]))
  })

  it('warns on a task whose range overlaps an earlier one, and still lets it be created', async () => {
    previewFilteredView.mockImplementation((_p: number, _ids: number[], filters: unknown[]) =>
      Promise.resolve({ tasks: filters.map(() => ({ segments: 2, words: 4 })), rest: { segments: 5, words: 20 } }))
    renderDialog()
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(screen.queryByTestId('view-task-overlap-1')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(screen.getByTestId('view-task-overlap-2')).toHaveTextContent('Overlaps task 2 (99–101 %): those segments go to task 2.')
    // A second overlapping task waits until the first one is settled.
    await userEvent.click(screen.getByTestId('view-add-task'))
    expect(screen.queryByTestId('view-task-overlap-3')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('view-task-remove-2'))
    expect(screen.getByTestId('view-task-overlap-2')).toHaveTextContent('Overlaps task 2 (99–101 %)')
    expect(screen.getByTestId('view-create')).toHaveTextContent('Create 4 tasks')
    // Create turns on once the new counts are back.
    await waitFor(() => expect(screen.getByTestId('view-create')).not.toHaveAttribute('aria-disabled', 'true'))
  })
})
