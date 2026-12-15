import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { fireEvent, screen } from '@testing-library/react'

import type { VendorAnalysis, VendorProjectDetail } from '../../api'
import { renderAtRoute } from '@/test/router'
import { makeJob } from '@/test/fixtures/job'
import { makeProjectTask } from '@/test/fixtures/project-task'

const getProject = vi.fn()
const listAnalyses = vi.fn()
vi.mock('../../api', async importOriginal => ({
  ...(await importOriginal<typeof import('../../api')>()),
  getVendorProject: (...a: unknown[]) => getProject(...a),
}))
vi.mock('@/api/vendor-work', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api/vendor-work')>()),
  listVendorAnalyses: (...a: unknown[]) => listAnalyses(...a),
}))
vi.mock('@tanstack/react-virtual', () => ({
  useVirtualizer: ({ count, estimateSize }: { count: number; estimateSize: () => number }) => ({
    getVirtualItems: () => Array.from({ length: count }, (_, index) => ({
      index, key: index, size: estimateSize(), start: index * estimateSize(), end: (index + 1) * estimateSize(),
    })),
    getTotalSize: () => count * estimateSize(),
    measure: () => {},
  }),
}))

import VendorProjectPage, { vendorOpenBlocked } from './VendorProjectPage'

const detail = (status: 'in_progress' | 'completed', handedIn = false): VendorProjectDetail => ({
  project: { id: 2, name: 'Handbook', source_language: 'en', target_languages: ['de'] },
  jobs: [makeJob({
    id: 9, file_id: 3, file_name: 'guide.docx', target_language: 'de',
    workflow_step: status === 'in_progress'
      ? { id: 5, step_name: 'Review', step_order: 1, status, is_last_step: false, is_first_step: false, is_ai_step: false, deadline: null }
      : undefined,
  })],
  tasks: [makeProjectTask({
    id: 5, job_id: 9, workflow_step_id: 200, step_name: 'Review', step_order: 1, status,
    assigned_to: 7, assignee_name: 'Lina', vendor_ready_at: handedIn ? '2026-11-11T10:00:00Z' : null,
    vendor_answer: 'accepted',
  })],
})

const analysis = (over: Partial<VendorAnalysis>): VendorAnalysis => ({
  id: 1, project_id: 2, name: 'Run', status: 'completed', source_language: 'en', job_ids: [9],
  created_at: '2026-11-01T10:00:00Z', completed_at: '2026-11-01T10:01:00Z', own: false, ...over,
})

// A row opens the editor in a new tab with window.open, which jsdom lacks.
const openSpy = vi.fn<(url?: string | URL, target?: string) => Window | null>(() => ({}) as Window)
beforeEach(() => { openSpy.mockClear(); vi.stubGlobal('open', openSpy) })
afterEach(() => vi.unstubAllGlobals())

describe('VendorProjectPage', () => {
  it("shows the project's name and languages, and its own tasks with its own people", async () => {
    getProject.mockResolvedValue(detail('in_progress'))
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })

    expect(await screen.findByText('Handbook')).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Tasks' })).toBeInTheDocument()
    expect(screen.getByRole('link', { name: 'Analyses' })).toBeInTheDocument()
    expect(await screen.findByText('Lina')).toBeInTheDocument()

    fireEvent.click(screen.getByTestId('task-select-job:9'))
    expect(screen.getByTestId('vendor-project-actions-bar')).toBeInTheDocument()
    expect(screen.getByTestId('vendor-project-assign')).not.toHaveAttribute('aria-disabled', 'true')
  })

  it('offers Assign for up to 200 open tasks at once', async () => {
    const ids = Array.from({ length: 201 }, (_, i) => i + 1)
    getProject.mockResolvedValue({
      project: { id: 2, name: 'Handbook', source_language: 'en', target_languages: ['de'] },
      jobs: ids.map(id => makeJob({
        id, file_id: id, file_name: `file-${id}.docx`, target_language: 'de',
        workflow_step: { id: 1000 + id, step_name: 'Review', step_order: 1, status: 'in_progress', is_last_step: false, is_first_step: false, is_ai_step: false, deadline: null },
      })),
      tasks: ids.map(id => makeProjectTask({
        id: 1000 + id, job_id: id, workflow_step_id: 200, step_name: 'Review', step_order: 1, status: 'in_progress',
        assigned_to: null, assignee_name: null, vendor_answer: 'accepted',
      })),
    } satisfies VendorProjectDetail)
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })

    fireEvent.click(await screen.findByTestId('task-select-all-200'))
    expect(screen.getByTestId('vendor-project-assign')).toHaveAttribute('aria-disabled', 'true')

    fireEvent.click(screen.getByTestId('task-select-job:201'))
    expect(screen.getByTestId('vendor-project-assign')).not.toHaveAttribute('aria-disabled', 'true')
  })

  it('names a done task Delivered and offers no Assign for it', async () => {
    getProject.mockResolvedValue(detail('completed'))
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })

    fireEvent.click(await screen.findByTestId('task-select-job:9'))
    expect(screen.getByTestId('vendor-project-assign')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('task-done-chip')).toHaveTextContent(/^Delivered/)
    expect(screen.getByTestId('task-done-chip')).toHaveClass('bg-blue-100')
    expect(screen.getByTestId('task-legend-completed')).toHaveTextContent('Delivered 1')
  })

  it('opens an open task in the editor, but never a delivered one', async () => {
    getProject.mockResolvedValue(detail('in_progress'))
    const { unmount } = renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })
    fireEvent.click(await screen.findByTestId('task-row-job:9'))
    expect(openSpy).toHaveBeenCalledWith('/projects/2/jobs/9/edit', '_blank')
    unmount()

    openSpy.mockClear()
    getProject.mockResolvedValue(detail('completed'))
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })
    const row = await screen.findByTestId('task-row-job:9')
    expect(row).toHaveClass('cursor-not-allowed')
    fireEvent.click(row)
    expect(openSpy).not.toHaveBeenCalled()
  })

  it('shows a task its linguist handed in as green Completed, still open to assign', async () => {
    getProject.mockResolvedValue(detail('in_progress', true))
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2', path: '/projects/:projectId' })

    const chip = await screen.findByTestId('task-handed-in-chip')
    expect(chip).toHaveTextContent('Completed')
    expect(chip).toHaveClass('bg-emerald-100')
    expect(screen.getByTestId('task-legend-handed_in')).toHaveTextContent('Completed 1')
    expect(screen.getByTestId('task-legend-in_progress')).toHaveTextContent('In progress 0')
    expect(screen.getByTestId('task-legend-completed')).toHaveTextContent('Delivered 0')
    fireEvent.click(screen.getByTestId('task-select-job:9'))
    expect(screen.getByTestId('vendor-project-assign')).not.toHaveAttribute('aria-disabled', 'true')
  })

  it("lists the client's analyses and its own, and offers Delete on its own only", async () => {
    getProject.mockResolvedValue(detail('in_progress'))
    listAnalyses.mockResolvedValue([
      analysis({ id: 1, name: 'Client run' }),
      analysis({ id: 2, name: 'Our run', own: true }),
    ])
    renderAtRoute(<VendorProjectPage />, { url: '/projects/2/analyses', path: '/projects/:projectId/analyses' })

    expect(await screen.findByTestId('analysis-row-1')).toHaveTextContent('Client run')
    expect(screen.getByTestId('analysis-row-2')).toHaveTextContent('Our run')
    expect(listAnalyses).toHaveBeenCalledWith(2)
    expect(screen.queryByRole('button', { name: 'Delete Client run' })).toBeNull()
    expect(screen.getByRole('button', { name: 'Delete Our run' })).toBeInTheDocument()
  })

  it('says why a job does not open: delivered, sent back to an earlier step, or not accepted yet', () => {
    const task = (job_id: number, status: 'pending' | 'in_progress' | 'completed' | 'rejected', answer: 'accepted' | 'waiting' = 'accepted') =>
      makeProjectTask({ id: job_id * 10, job_id, status, vendor_answer: answer })
    const blocked = vendorOpenBlocked([task(1, 'in_progress'), task(2, 'pending'), task(3, 'completed'), task(4, 'rejected'), task(5, 'in_progress', 'waiting')])
    const job = (id: number) => makeJob({ id })
    expect(blocked(job(1))).toBeNull()
    expect(blocked(job(2))).toBeNull()
    expect(blocked(job(3))).toBe('Delivered. The client has the file now.')
    expect(blocked(job(4))).toBe('Sent back to an earlier step. It opens when the job comes back to this one.')
    expect(blocked(job(5))).toBe('Not accepted yet. Accept the task to open it.')
  })
})
