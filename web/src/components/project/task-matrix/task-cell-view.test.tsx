// The Assignee cell of a task joined in a filtered view: a chip names the
// view's linguists; its menu lists each task of the view with its filter,
// linguist and status; a view is changed and cancelled from the step's
// Views list, so the menu offers no action.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'

import type { FilteredViewTask } from '@/api'
import type { CellView } from '@/lib/task-matrix'
import { formatDayMonth } from '@/lib/datetime-format'
import { FilteredViewAssignee, StepTableContext, ViewManagerContext } from './task-cell-view'

const getFilteredView = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  getFilteredView: (...a: unknown[]) => getFilteredView(...a),
}))
const toastError = vi.fn()
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: (m: string) => toastError(m), warning: vi.fn() } }))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

const task = (id: number, kind: FilteredViewTask['kind'], name: string, status: FilteredViewTask['status']): FilteredViewTask => ({
  id, order: id, kind, min_match: kind === 'tm_match' ? 99 : null, max_match: kind === 'tm_match' ? 101 : null,
  assigned_to: id, assignee_name: name, deadline: null, status, completed_at: null,
})

function renderChip(manager: boolean, state: CellView['state'] = 'ready') {
  const failure = state === 'failed' ? 'Task 2 has no segments.' : null
  getFilteredView.mockResolvedValue({
    id: 9, project_id: 1, state, failure_reason: null, step_name: 'Translate',
    members: [{ task_id: 50, job_id: 100, file_id: 1, file_name: 'a', status: 'in_progress' }],
    tasks: [task(1, 'repetitions', 'Ann', 'completed'), task(2, 'tm_match', 'Bob', 'open')],
  })
  render(
    <QueryClientProvider client={new QueryClient()}>
      <ViewManagerContext.Provider value={manager ? 1 : null}>
        <FilteredViewAssignee view={{ id: 9, number: 1, names: ['Ann', 'Bob'], done: 1, state, failure }} />
      </ViewManagerContext.Provider>
    </QueryClientProvider>,
  )
}

describe('FilteredViewAssignee', () => {
  it('is the view\'s chip, with its name and how many of its tasks are done, and names the linguists in the menu', async () => {
    renderChip(true)
    const chip = screen.getByTestId('task-cell-view')
    expect(chip).toHaveTextContent(/^View 1 · 1\/2 tasks done$/)
    await userEvent.click(chip)
    expect(await screen.findByText('In a view with 2 tasks: Ann, Bob')).toBeInTheDocument()
  })

  it("lists the view's tasks when opened, as lines with nothing to click, even for a manager", async () => {
    renderChip(true)
    await userEvent.click(screen.getByTestId('task-cell-view'))
    const list = await screen.findByTestId('task-cell-view-task-1')
    expect(list).toHaveTextContent('Repetitions')
    expect(list).toHaveTextContent('Ann')
    expect(list).toHaveTextContent('Completed')
    expect(screen.getByTestId('task-cell-view-task-2')).toHaveTextContent('TM match 99–101 %')
    expect(screen.queryAllByRole('menuitem')).toEqual([])
  })

  it("names each task's due date", async () => {
    getFilteredView.mockResolvedValue({
      id: 9, project_id: 1, state: 'ready', failure_reason: null, step_name: 'Translate',
      members: [{ task_id: 50, job_id: 100, file_id: 1, file_name: 'a', status: 'in_progress' }],
      tasks: [{ ...task(2, 'tm_match', 'Bob', 'open'), deadline: '2026-09-27T09:00:00Z' }, task(3, 'rest', 'Cy', 'open')],
    })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <ViewManagerContext.Provider value={1}>
          <FilteredViewAssignee view={{ id: 9, number: 1, names: ['Bob', 'Cy'], done: 0, state: 'ready', failure: null }} />
        </ViewManagerContext.Provider>
      </QueryClientProvider>,
    )
    await userEvent.click(screen.getByTestId('task-cell-view'))
    expect(await screen.findByTestId('task-cell-view-task-2')).toHaveTextContent(`Due ${formatDayMonth('2026-09-27T09:00:00Z')}`)
    expect(screen.getByTestId('task-cell-view-task-3')).toHaveTextContent('No due date')
  })

  it('says nothing in a step table: the step groups the view\'s files instead', () => {
    render(
      <QueryClientProvider client={new QueryClient()}>
        <StepTableContext.Provider value>
          <span data-testid="cell"><FilteredViewAssignee view={{ id: 9, number: 1, names: ['Ann', 'Bob'], done: 0, state: 'ready', failure: null }} /></span>
        </StepTableContext.Provider>
      </QueryClientProvider>,
    )
    expect(screen.getByTestId('cell')).toBeEmptyDOMElement()
  })

  it('says the view is being created, or failed with why', async () => {
    renderChip(true, 'creating')
    expect(screen.getByTestId('task-cell-view')).toHaveTextContent('View 1 · creating…')
    await userEvent.click(screen.getByTestId('task-cell-view'))
    await screen.findByTestId('task-cell-view-task-2')
    cleanup()
    renderChip(true, 'failed')
    expect(screen.getByTestId('task-cell-view')).toHaveTextContent('View 1 · failed')
  })

  it('says the view is being cancelled', () => {
    renderChip(true, 'cancelling')
    expect(screen.getByTestId('task-cell-view')).toHaveTextContent('View 1 · cancelling…')
  })
})
