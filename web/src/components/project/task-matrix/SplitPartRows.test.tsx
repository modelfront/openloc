// A split task's parts are rows under its job, in the step table and in the
// Expand view: each with its segments, words, linguist and due date, so the
// manager sees who has which part without hovering. The words come in a
// request of their own, which the task list's refetches do not repeat.

import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'

import { ProjectTasksTab } from './ProjectTasksTab'
import { makeJob } from '@/test/fixtures/job'
import { makeProjectTask } from '@/test/fixtures/project-task'
import { expectTooltip } from '@/test/tooltip'

const listProjectTasks = vi.fn()
const listProjectPartWords = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listProjectTasks: (...a: unknown[]) => listProjectTasks(...a),
  listProjectPartWords: (...a: unknown[]) => listProjectPartWords(...a),
  listMembers: vi.fn().mockResolvedValue([]),
}))

// jsdom has no layout, so the virtualizer would mount no rows. Render all of them.
vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count, estimateSize }: { count: number; estimateSize: (i: number) => number }) => ({
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({
      index, key: index, size: estimateSize(index), start: index * estimateSize(index), end: (index + 1) * estimateSize(index),
    })),
    getTotalSize: () => count * estimateSize(0),
    measure: () => {},
  }),
}))

const STEP = { workflow_step_id: 100, step_name: 'translate', step_order: 0 }
const step = { id: 11, step_name: 'translate', step_order: 0, status: 'in_progress', is_first_step: true, is_last_step: true, is_ai_step: false, deadline: null }
const jobs = [
  makeJob({ id: 1, file_id: 10, file_name: 'guide.docx', target_language: 'de', word_count: 120, workflow_step: step }),
  makeJob({ id: 2, file_id: 20, file_name: 'api.md', target_language: 'de', word_count: 40, workflow_step: { ...step, id: 21 } }),
]
const tasks = [
  makeProjectTask({
    id: 11, job_id: 1, ...STEP, status: 'in_progress',
    part_starts: [0, 20, 40], part_assignee_ids: [7, 8, 0], part_assignee_names: ['Ann', 'Bob', ''],
    part_statuses: ['completed', 'open', 'open'], part_deadlines: ['', '2030-01-15T12:00:00Z', ''],
  }),
  makeProjectTask({ id: 21, job_id: 2, ...STEP, status: 'in_progress', assigned_to: 9, assignee_name: 'Cara' }),
]

const partWords = [
  { task_id: 11, start_position: 0, words: 60 }, { task_id: 11, start_position: 20, words: 50 }, { task_id: 11, start_position: 40, words: 10 },
]

beforeEach(() => {
  listProjectTasks.mockResolvedValue(tasks)
  listProjectPartWords.mockResolvedValue(partWords)
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.clearAllMocks()
})

function renderTab() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const ui = (jobsUpdatedAt: number) => (
    <QueryClientProvider client={qc}>
      <MemoryRouter>
        <ProjectTasksTab projectId={42} jobs={jobs} jobsUpdatedAt={jobsUpdatedAt} isManager />
      </MemoryRouter>
    </QueryClientProvider>
  )
  const { rerender } = render(ui(0))
  // The jobs list moved (a pipeline poll): the tab refetches its tasks.
  return { jobsPolled: () => rerender(ui(Date.now())) }
}

const partRows = (root: HTMLElement) => within(root).queryAllByTestId(/^task-part-row-/)

describe('Split task part rows', () => {
  it('lists each part under its job in the step table, and none under a task that is not split', async () => {
    renderTab()
    const section = await screen.findByTestId('task-step-section-100')
    await within(section).findAllByTestId(/^task-part-row-/)
    const rows = partRows(section)
    expect(rows).toHaveLength(3)
    // Right under the split job (the rows sort by file name).
    const order = within(section).getAllByTestId(/^task-(part-)?row-job:\d+(:\d+:\d+)?$/).map(r => r.dataset.testid)
    expect(order).toEqual(['task-row-job:2', 'task-row-job:1', ...rows.map(r => r.dataset.testid)])
    // The Words column says "words" in its header: the rows show the number, as the task's does.
    await within(rows[0]).findByText('60')
    expect(rows[0]).toHaveTextContent(/Segments 1–20\s*60\s*Ann.*Done/)
    expect(rows[1]).toHaveTextContent(/Segments 21–40\s*50\s*Bob.*Due /)
    expect(rows[2]).toHaveTextContent(/Segments 41 to end\s*10\s*Unassigned.*No due date/)
    expect(section).not.toHaveTextContent(/\d words/)
  })

  it('opens the editor at the first segment of the part whose row is clicked', async () => {
    const open = vi.spyOn(window, 'open').mockReturnValue({} as Window)
    renderTab()
    const section = await screen.findByTestId('task-step-section-100')
    await within(section).findAllByTestId(/^task-part-row-/)
    await userEvent.click(partRows(section)[1]!)
    expect(open).toHaveBeenCalledWith('/projects/42/jobs/1/edit?pos=20', '_blank')
    open.mockRestore()
  })

  it('lists each part under its job in the Expand view, under the split step', async () => {
    renderTab()
    await userEvent.click(await screen.findByTestId('task-matrix-expand'))
    const grid = await within(await screen.findByTestId('task-matrix-modal')).findByTestId('task-matrix')
    const rows = partRows(grid)
    expect(rows).toHaveLength(3)
    const linguists = rows.map(r => within(r).getByTestId('task-part-linguist').textContent)
    expect(linguists).toEqual(['Ann', 'Bob', 'Unassigned'])
    await waitFor(() => expect(within(rows[0]).getByTestId(/^task-part-cell-/)).toHaveTextContent(/Done.*60 words/))
  })

  it('loads the words once, not again when the tasks refetch with the jobs poll', async () => {
    const { jobsPolled } = renderTab()
    const section = await screen.findByTestId('task-step-section-100')
    await within(section).findByText('60')
    // The poll's answer: the same splits, in new objects.
    let answer!: (t: typeof tasks) => void
    listProjectTasks.mockReturnValue(new Promise(resolve => { answer = resolve }))
    jobsPolled()
    await waitFor(() => expect(listProjectTasks).toHaveBeenCalledTimes(2))
    await act(async () => { answer(tasks.map(t => ({ ...t }))) })
    await within(section).findByText('60')
    expect(listProjectPartWords).toHaveBeenCalledTimes(1)
    expect(listProjectPartWords).toHaveBeenCalledWith(42)
  })

  // jsdom has no layout: report each text of the last part row as wider than
  // its box, as a narrow column cuts it, and expect its full text on hover.
  async function expectCutTextsTooltip(root: HTMLElement, texts: string[]) {
    for (const text of texts) {
      const rows = within(root).getAllByTestId(/^task-part-row-/)
      const el = within(rows[2]!).getByText(text)
      Object.defineProperty(el, 'scrollWidth', { configurable: true, value: 300 })
      Object.defineProperty(el, 'clientWidth', { configurable: true, value: 100 })
      await expectTooltip(el, text)
    }
  }

  it('shows the full label, linguist and due date on hover when a narrow column cuts them', async () => {
    renderTab()
    const section = await screen.findByTestId('task-step-section-100')
    await within(section).findAllByTestId(/^task-part-row-/)
    await expectCutTextsTooltip(section, ['Segments 41 to end', 'Unassigned', 'No due date'])
  })

  it('shows the full label, linguist and due date on hover in the Expand view too', async () => {
    renderTab()
    await userEvent.click(await screen.findByTestId('task-matrix-expand'))
    const grid = await within(await screen.findByTestId('task-matrix-modal')).findByTestId('task-matrix')
    await expectCutTextsTooltip(grid, ['Part 3 · Segments 41 to end', 'Unassigned', 'No due date'])
  })

  it('keeps the tab and shows "—" for the words when they could not load', async () => {
    let fail!: (e: Error) => void
    listProjectPartWords.mockReturnValue(new Promise((_, reject) => { fail = reject }))
    renderTab()
    await screen.findByTestId('task-step-section-100')
    await waitFor(() => expect(listProjectPartWords).toHaveBeenCalled())
    await act(async () => { fail(new Error('down')) })
    // Read again after the failure: the tab is still there, rows and all.
    const rows = within(screen.getByTestId('task-step-section-100')).getAllByTestId(/^task-part-row-/)
    expect(rows).toHaveLength(3)
    expect(rows[0]).toHaveTextContent(/Segments 1–20\s*—.*Ann.*Done/)
  })

  it('loads the words again when the tasks show a split changed elsewhere', async () => {
    const { jobsPolled } = renderTab()
    const section = await screen.findByTestId('task-step-section-100')
    await within(section).findByText('60')
    // Another manager moved the second border: segments 1–30 and 31 on.
    listProjectTasks.mockResolvedValue([{ ...tasks[0], part_starts: [0, 30, 40] }, tasks[1]])
    listProjectPartWords.mockResolvedValue([
      { task_id: 11, start_position: 0, words: 80 }, { task_id: 11, start_position: 30, words: 30 }, { task_id: 11, start_position: 40, words: 10 },
    ])
    jobsPolled()
    await within(section).findByText('80')
    expect(listProjectPartWords).toHaveBeenCalledTimes(2)
  })

  it('asks for no words when no task is split', async () => {
    listProjectTasks.mockResolvedValue([tasks[1]])
    renderTab()
    await screen.findByTestId('task-step-section-100')
    expect(listProjectPartWords).not.toHaveBeenCalled()
  })
})
