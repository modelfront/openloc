// The editor's Complete part control: completing the last part of the final
// step finishes the workflow, and then the job itself is closed, as Complete
// step does.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

import type { TaskPart } from '@/api'
import { makeJob } from '@/test/fixtures/job'
import { CompletePartControl } from './CompletePartControl'

const completeTaskPart = vi.fn()
const completeJob = vi.fn()
const listTaskParts = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  completeTaskPart: (...a: unknown[]) => completeTaskPart(...a),
  completeJob: (...a: unknown[]) => completeJob(...a),
  listTaskParts: (...a: unknown[]) => listTaskParts(...a),
}))

afterEach(() => {
  cleanup()
  vi.clearAllMocks()
})

const part: TaskPart = {
  id: 5, start_position: 0, end_position: null, assigned_to: 7, assignee_name: 'Ann', deadline: null,
  status: 'open', completed_at: null, segments: 3, words: 30, confirmed: 3,
}

function renderControl(parts: TaskPart[] = [part], allCompleted = false) {
  const job = makeJob({ id: 1, workflow_step: { id: 11, step_name: 'Translation', step_order: 0, status: 'in_progress', is_first_step: true, is_last_step: true, is_ai_step: false, deadline: null } })
  // The server's progress: 1 of the part's 3 segments is still unconfirmed.
  listTaskParts.mockResolvedValue(parts.map(p => ({ ...p, segments: 3, confirmed: 2 })))
  render(
    <QueryClientProvider client={new QueryClient()}>
      <MemoryRouter initialEntries={['/projects/1/jobs/1/edit']}>
        <Routes>
          <Route path="/projects/1/jobs/1/edit" element={<CompletePartControl job={job} parts={parts} allCompleted={allCompleted} numberOf={p => p + 1} lastNumber={3} />} />
          <Route path="/tasks" element={<p>Tasks page</p>} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

/** Complete part, then the dialog's confirm. */
async function completeThroughDialog() {
  await userEvent.click(screen.getByTestId('part-complete-btn'))
  await userEvent.click(await screen.findByTestId('part-complete-confirm'))
}

describe('CompletePartControl', () => {
  it('closes the job when the last part completes the final step', async () => {
    completeTaskPart.mockResolvedValue({ step_advanced: true, workflow_completed: true })
    completeJob.mockResolvedValue({})
    renderControl()
    await completeThroughDialog()
    await waitFor(() => expect(completeJob).toHaveBeenCalledWith(1))
  })

  it('leaves the job open while the workflow goes on', async () => {
    completeTaskPart.mockResolvedValue({ step_advanced: true, workflow_completed: false })
    renderControl()
    await completeThroughDialog()
    await waitFor(() => expect(completeTaskPart).toHaveBeenCalledWith(1, 11, 5))
    expect(completeJob).not.toHaveBeenCalled()
  })

  it('lets the linguist try the step again when every part is done but the step did not move on', async () => {
    completeTaskPart.mockResolvedValue({ step_advanced: true, workflow_completed: false })
    renderControl([{ ...part, status: 'completed' }], true)
    await completeThroughDialog()
    await waitFor(() => expect(completeTaskPart).toHaveBeenCalledWith(1, 11, 5))
  })

  it('shows a completed part with no button while other parts are open', () => {
    renderControl([{ ...part, status: 'completed' }], false)
    expect(screen.queryByTestId('part-complete-btn')).toBeNull()
    expect(screen.getByTestId('part-completed-chip')).toBeInTheDocument()
  })

  it('shows a user who holds no part of the task only that the file is read-only', () => {
    const job = makeJob({ id: 1 })
    render(
      <QueryClientProvider client={new QueryClient()}>
        <MemoryRouter>
          <CompletePartControl job={job} parts={[]} numberOf={p => p + 1} lastNumber={3} />
        </MemoryRouter>
      </QueryClientProvider>,
    )
    expect(screen.queryByTestId('part-actions')).toBeNull()
    expect(screen.getByTestId('part-read-only')).toHaveTextContent('Read-only')
  })

  it('asks first, with the part\'s unconfirmed segments, and completes nothing on Cancel', async () => {
    renderControl()
    await userEvent.click(screen.getByTestId('part-complete-btn'))
    expect(await screen.findByText(/1 segment of your part is not confirmed yet/)).toBeInTheDocument()
    await userEvent.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(completeTaskPart).not.toHaveBeenCalled()
  })

  it('goes back to the Tasks page once the part is completed', async () => {
    completeTaskPart.mockResolvedValue({ step_advanced: false, workflow_completed: false })
    renderControl()
    await completeThroughDialog()
    expect(await screen.findByText('Tasks page')).toBeInTheDocument()
  })
})
