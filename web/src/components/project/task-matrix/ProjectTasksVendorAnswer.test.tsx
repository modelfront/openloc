// The client's Tasks tab for tasks sent to a vendor: a task waiting for the
// vendor's answer, a decline and a proposed deadline each show their chip.
// The selection bar approves or rejects the proposed deadline of the picked
// tasks only; so does the menu of a "Proposed due: <date>" chip, for its own task,
// without picking it.

import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, cleanup, fireEvent, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'

import { ProjectTasksTab } from './ProjectTasksTab'
import { makeJob } from '@/test/fixtures/job'
import { makeProjectTask } from '@/test/fixtures/project-task'
import { formatDayMonth } from '@/lib/datetime-format'

const mockListProjectTasks = vi.fn()
const mockAnswer = vi.fn()

vi.mock('@/api', async (importOriginal) => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listProjectTasks: (...a: unknown[]) => mockListProjectTasks(...a),
  answerVendorDeadlines: (...a: unknown[]) => mockAnswer(...a),
  listClientAssignCandidates: vi.fn().mockResolvedValue({ members: [], vendor_orgs: [] }),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))
vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count, estimateSize }: { count: number; estimateSize: () => number }) => ({
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({
      index, key: index, size: estimateSize(), start: index * estimateSize(), end: (index + 1) * estimateSize(),
    })),
    getTotalSize: () => count * estimateSize(),
    measure: () => {},
  }),
}))

const STEP = { workflow_step_id: 100, step_name: 'translate', step_order: 0 }
const active = (id: number) => ({ id, step_name: 'translate', step_order: 0, status: 'in_progress', is_last_step: true, is_first_step: true, is_ai_step: false, deadline: null })
const jobs = [1, 2, 3, 4].map(id => makeJob({ id, file_id: 10 + id, file_name: `file-${id}.docx`, target_language: 'de', workflow_step: active(id * 10) }))
const tasks = [
  makeProjectTask({ id: 10, job_id: 1, ...STEP, status: 'in_progress', vendor_org_id: 31, vendor_org_name: 'Acme', vendor_answer: 'waiting' }),
  makeProjectTask({ id: 20, job_id: 2, ...STEP, status: 'in_progress', vendor_org_id: 31, vendor_org_name: 'Acme', vendor_answer: 'proposed', vendor_proposed_deadline: '2099-01-02T17:00:00Z' }),
  makeProjectTask({ id: 30, job_id: 3, ...STEP, status: 'in_progress', vendor_answer: 'declined', declined_by_vendor_name: 'Acme', vendor_decline_reason: 'No reviewer' }),
  makeProjectTask({ id: 40, job_id: 4, ...STEP, status: 'in_progress', vendor_org_id: 31, vendor_org_name: 'Acme', vendor_answer: 'proposed', vendor_proposed_deadline: '2099-01-03T17:00:00Z' }),
]

beforeEach(() => {
  mockListProjectTasks.mockReset().mockResolvedValue(tasks)
  mockAnswer.mockReset().mockResolvedValue({ answered: 1, approved: true })
})
afterEach(() => {
  cleanup()
  localStorage.clear()
})

async function renderExpanded({ isManager = true } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects/42']}>
        <Routes>
          <Route path="/projects/:projectId" element={<ProjectTasksTab projectId={42} jobs={jobs} jobsUpdatedAt={0} isManager={isManager} />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  await userEvent.click(await screen.findByTestId('task-matrix-expand'))
  await within(await screen.findByTestId('task-matrix-modal')).findByTestId('task-matrix')
}

const cell = (key: string) => screen.getByTestId(`task-cell-${key}`)
const answerChip = (key: string) => within(cell(key)).getByTestId('task-vendor-answer-chip')

describe('ProjectTasksTab, vendor answers', () => {
  it('shows where each vendor task stands, by the vendor\'s name', async () => {
    await renderExpanded()
    expect(answerChip('job:1|100')).toHaveTextContent('Waiting for Acme')
    expect(answerChip('job:2|100')).toHaveTextContent(`Proposed due: ${formatDayMonth('2099-01-02T17:00:00Z')}`)
    expect(answerChip('job:3|100')).toHaveTextContent('Declined by Acme')
  })

  it('approves the proposed deadline of the picked task only', async () => {
    await renderExpanded()
    fireEvent.click(cell('job:1|100'))
    // A task with no proposal offers no verdict.
    expect(screen.queryByTestId('bulk-approve-deadline')).toBeNull()
    fireEvent.click(cell('job:2|100'), { metaKey: true })
    await userEvent.click(screen.getByTestId('bulk-approve-deadline'))
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledTimes(1))
    expect(mockAnswer).toHaveBeenCalledWith([20], true)
  })

  it('answers several proposals in one request', async () => {
    await renderExpanded()
    fireEvent.click(cell('job:2|100'))
    fireEvent.click(cell('job:4|100'), { metaKey: true })
    await userEvent.click(screen.getByTestId('bulk-approve-deadline'))
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledTimes(1))
    expect(mockAnswer).toHaveBeenCalledWith([20, 40], true)
  })

  it('rejects a proposed deadline', async () => {
    await renderExpanded()
    fireEvent.click(cell('job:2|100'))
    await userEvent.click(screen.getByTestId('bulk-reject-deadline'))
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith([20], false))
  })

  it("approves from the chip's menu, for that task only, without picking it", async () => {
    await renderExpanded()
    await userEvent.click(answerChip('job:2|100'))
    const menu = await screen.findByTestId('proposed-deadline-menu')
    expect(menu).toHaveTextContent('The vendor asks for')
    // The click stays on the chip: the cell under it is not picked.
    expect(cell('job:2|100')).toHaveAttribute('aria-selected', 'false')
    await userEvent.click(within(menu).getByTestId('chip-approve-deadline'))
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledTimes(1))
    expect(mockAnswer).toHaveBeenCalledWith([20], true)
    expect(cell('job:2|100')).toHaveAttribute('aria-selected', 'false')
    expect(screen.queryByTestId('bulk-approve-deadline')).toBeNull()
  })

  it("rejects from the chip's menu", async () => {
    await renderExpanded()
    await userEvent.click(answerChip('job:4|100'))
    await userEvent.click(within(await screen.findByTestId('proposed-deadline-menu')).getByTestId('chip-reject-deadline'))
    await waitFor(() => expect(mockAnswer).toHaveBeenCalledWith([40], false))
  })

  it('gives a viewer who may not answer a plain chip', async () => {
    await renderExpanded({ isManager: false })
    expect(answerChip('job:2|100').tagName).toBe('SPAN')
    expect(answerChip('job:2|100')).toHaveTextContent(`Proposed due: ${formatDayMonth('2099-01-02T17:00:00Z')}`)
  })

  it('starts a step column wide enough for its vendor answer chips; a width you drag wins', async () => {
    await renderExpanded()
    const width = () => parseInt(screen.getByTestId('task-matrix-col-step-100').style.width)
    const fitted = width()
    // 190px is a step column's plain default.
    expect(fitted).toBeGreaterThan(190)

    const edge = screen.getByTestId('task-matrix-resize-step-100')
    fireEvent.mouseDown(edge, { clientX: 500 })
    fireEvent.mouseMove(document.body, { clientX: 440 })
    fireEvent.mouseUp(document.body, { clientX: 440 })
    expect(width()).toBe(fitted - 60)
  })
})
