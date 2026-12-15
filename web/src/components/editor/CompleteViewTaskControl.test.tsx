// The multi-file editor's Complete task: it completes the one task the
// Tasks card opened, never the user's other task of the view; with several
// open tasks and none named, or on an archived project, it is off.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'

import type { FilteredView, FilteredViewTask } from '@/api'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { expectTooltip } from '@/test/tooltip'
import { CompleteViewTaskControl } from './CompletePartControl'

const completeFilteredViewTask = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  completeFilteredViewTask: (...a: unknown[]) => completeFilteredViewTask(...a),
  getFilteredView: () => Promise.resolve({ tasks: [] }),
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

const task = (id: number, kind: FilteredViewTask['kind']): FilteredViewTask => ({
  id, order: id, kind, min_match: null, max_match: null, assigned_to: 7, assignee_name: 'Ann',
  deadline: null, status: 'open', completed_at: null,
})
const reps = task(1, 'repetitions')
const rest = task(2, 'rest')
const view: FilteredView = {
  id: 9, project_id: 1, target_language: 'de', workflow_step_id: 1, step_name: 'Translate', state: 'ready', failure_reason: null, done_at: null, created_at: '',
  members: [], tasks: [reps, rest],
}

function renderControl(current: FilteredViewTask | null, ambiguous: boolean, archived = false) {
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter>
        <CompleteViewTaskControl view={view} mine={[reps, rest]} current={current} ambiguous={ambiguous} archived={archived} />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

describe('CompleteViewTaskControl', () => {
  it('names and completes only the task the card opened', async () => {
    completeFilteredViewTask.mockResolvedValue({ completed: true })
    renderControl(rest, false)
    expect(screen.getByTestId('view-actions')).toHaveTextContent('Your task: Not captured')
    expect(screen.getByTestId('view-actions')).not.toHaveTextContent('Repetitions')
    await userEvent.click(screen.getByTestId('view-complete-btn'))
    await userEvent.click(await screen.findByTestId('view-complete-confirm'))
    await waitFor(() => expect(completeFilteredViewTask).toHaveBeenCalledTimes(1))
    expect(completeFilteredViewTask).toHaveBeenCalledWith(9, 2)
  })

  it('is off on an archived project, and says why', async () => {
    renderControl(rest, false, true)
    const btn = screen.getByTestId('view-complete-btn')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    await expectTooltip(btn, ARCHIVED_HINT)
    await userEvent.click(btn)
    expect(screen.queryByTestId('view-complete-confirm')).not.toBeInTheDocument()
    expect(completeFilteredViewTask).not.toHaveBeenCalled()
  })

  it('is off with several open tasks and none named', async () => {
    renderControl(null, true)
    const btn = screen.getByTestId('view-complete-btn')
    expect(btn).toHaveAttribute('aria-disabled', 'true')
    await userEvent.click(btn)
    expect(screen.queryByTestId('view-complete-confirm')).not.toBeInTheDocument()
    expect(completeFilteredViewTask).not.toHaveBeenCalled()
  })
})
