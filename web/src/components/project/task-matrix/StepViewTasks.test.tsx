// The Tasks tab's Tasks | Views toggle: only a step with a view has it; on
// Tasks a view's files sit under one group row whose Show views switches the
// step to its Views list; the list shows one row per task the view created,
// laid out like the step's own rows, and a manager ticks tasks to act on them
// from their own selection bar.
import { afterEach, beforeEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter, Route, Routes } from 'react-router-dom'
import { toast } from 'sonner'

import type { FilteredView } from '@/api'
import { ProjectTasksTab } from './ProjectTasksTab'
import { queryKeys } from '@/lib/query-keys'
import { makeJob } from '@/test/fixtures/job'
import { makeProjectTask } from '@/test/fixtures/project-task'
import { clickPreset, openPicker } from '@/test/deadline-picker'
import { expectTooltip } from '@/test/tooltip'

const listProjectTasks = vi.fn()
const listFilteredViews = vi.fn()
const reopenFilteredViewTask = vi.fn()
const completeFilteredViewTask = vi.fn()
const updateFilteredViewTask = vi.fn()
const downloadFilteredViewTask = vi.fn()
const cancelFilteredView = vi.fn()
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listProjectTasks: (...a: unknown[]) => listProjectTasks(...a),
  listFilteredViews: (...a: unknown[]) => listFilteredViews(...a),
  reopenFilteredViewTask: (...a: unknown[]) => reopenFilteredViewTask(...a),
  completeFilteredViewTask: (...a: unknown[]) => completeFilteredViewTask(...a),
  updateFilteredViewTask: (...a: unknown[]) => updateFilteredViewTask(...a),
  downloadFilteredViewTask: (...a: unknown[]) => downloadFilteredViewTask(...a),
  cancelFilteredView: (...a: unknown[]) => cancelFilteredView(...a),
  listClientAssignCandidates: () => Promise.resolve({
    members: [{ id: 9, name: 'Cara', role: 'linguist', qualified: true, reasons: [] }],
    vendor_orgs: [{ id: 4, name: 'Acme Vendors', qualified: true, language_pairs: [] }],
  }),
}))
vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn(), warning: vi.fn() } }))

const TRANSLATE = { workflow_step_id: 100, step_name: 'translate', step_order: 0 }
const REVIEW = { workflow_step_id: 200, step_name: 'review', step_order: 1 }
const active = (id: number) => ({ id, step_name: 'translate', step_order: 0, status: 'in_progress', is_last_step: false, is_first_step: true, is_ai_step: false, deadline: null })
const IN_VIEW = { task_view_id: 5, task_view_assignee_names: ['Ann', 'Bob', ''], task_view_done: 1, task_view_state: 'ready', task_view_failure: '' }

const jobs = [
  makeJob({ id: 1, file_id: 10, file_name: 'guide.docx', target_language: 'de', word_count: 120, workflow_step: active(11) }),
  makeJob({ id: 2, file_id: 20, file_name: 'api.md', target_language: 'de', word_count: 40, workflow_step: active(21) }),
  makeJob({ id: 3, file_id: 30, file_name: 'faq.txt', target_language: 'fr', word_count: 80, workflow_step: active(31) }),
]
const tasks = [
  makeProjectTask({ id: 11, job_id: 1, ...TRANSLATE, status: 'in_progress', ...IN_VIEW }),
  makeProjectTask({ id: 12, job_id: 1, ...REVIEW, status: 'pending' }),
  makeProjectTask({ id: 21, job_id: 2, ...TRANSLATE, status: 'in_progress', ...IN_VIEW }),
  makeProjectTask({ id: 22, job_id: 2, ...REVIEW, status: 'pending' }),
  makeProjectTask({ id: 31, job_id: 3, ...TRANSLATE, status: 'in_progress', assigned_to: 9, assignee_name: 'Cara' }),
  makeProjectTask({ id: 32, job_id: 3, ...REVIEW, status: 'pending' }),
]
const task = (id: number, order: number, kind: 'repetitions' | 'tm_match' | 'rest', name: string | null, status: 'open' | 'completed', segments: number, words: number) => ({
  id, order, kind, min_match: kind === 'tm_match' ? 99 : null, max_match: kind === 'tm_match' ? 101 : null,
  assigned_to: name ? id : null, assignee_name: name, deadline: null, status, completed_at: null, segments, words, confirmed: 0,
})
const view: FilteredView = {
  id: 5, project_id: 42, target_language: 'de', workflow_step_id: 100, step_name: 'translate', state: 'ready', failure_reason: null,
  created_at: '2026-12-08T10:00:00Z',
  members: [
    { task_id: 11, job_id: 1, file_id: 10, file_name: 'guide.docx', status: 'in_progress' },
    { task_id: 21, job_id: 2, file_id: 20, file_name: 'api.md', status: 'in_progress' },
  ],
  tasks: [task(51, 0, 'repetitions', 'Ann', 'open', 30, 204), task(52, 1, 'tm_match', 'Bob', 'completed', 12, 96), task(53, 2, 'rest', null, 'open', 128, 1024)],
} as FilteredView

beforeEach(() => {
  listProjectTasks.mockReset().mockResolvedValue(tasks)
  listFilteredViews.mockReset().mockResolvedValue([view])
  reopenFilteredViewTask.mockReset().mockResolvedValue({ reopened: true })
  completeFilteredViewTask.mockReset().mockResolvedValue({ completed: true })
  updateFilteredViewTask.mockReset().mockResolvedValue(view)
  downloadFilteredViewTask.mockReset().mockResolvedValue(undefined)
  cancelFilteredView.mockReset().mockResolvedValue({ ...view, state: 'cancelling' })
})
afterEach(() => {
  cleanup()
  localStorage.clear()
  vi.useRealTimers()
})

const withState = (state: string, failure = '') => tasks.map(t => (t.task_view_id ? { ...t, task_view_state: state, task_view_failure: failure } : t))

function renderTab(isManager = true, tabJobs = jobs) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={['/projects/42']}>
        <Routes>
          <Route path="/projects/:projectId" element={<ProjectTasksTab projectId={42} jobs={tabJobs} jobsUpdatedAt={0} isManager={isManager} />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return qc
}

async function openSection(stepId: number) {
  const section = await screen.findByTestId(`task-step-section-${stepId}`)
  const header = section.querySelector<HTMLElement>('[aria-expanded="false"]')
  if (header) await userEvent.click(header)
  return section
}

const mode = (stepId: number) => screen.getByTestId(`task-step-mode-${stepId}`)

describe('the Tasks | Views toggle', () => {
  it('leaves a joined file\'s Assignee empty on Tasks, and the toggle opens the Views list', async () => {
    renderTab()
    await openSection(100)
    expect(within(mode(100)).getByRole('radio', { name: 'Tasks' })).toBeChecked()
    expect(within(screen.getByTestId('task-row-job:1')).queryByTestId('task-cell-view')).not.toBeInTheDocument()
    expect(screen.getByTestId('task-row-job:1')).not.toHaveTextContent('View')
    expect(screen.getByTestId('task-row-job:3')).toHaveTextContent('Cara')
    expect(listFilteredViews).not.toHaveBeenCalled()

    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    expect(within(mode(100)).getByRole('radio', { name: 'Views' })).toBeChecked()
    const list = await screen.findByTestId('step-view-5')
    expect(within(list).getByTestId('view-chip')).toHaveTextContent('View 1')
    expect(list).toHaveTextContent('2 files: guide.docx, api.md')
    expect(listFilteredViews).toHaveBeenCalledWith(42, { progress: true })
    expect(screen.queryByTestId('task-row-job:1')).not.toBeInTheDocument()
    const rows = ['51', '52', '53'].map(id => screen.getByTestId(`step-view-task-${id}`))
    expect(rows[0]).toHaveTextContent('1 · Repetitions')
    expect(rows[0]).toHaveTextContent('Ann')
    // One line, like the step's own rows: the words, the segments on hover.
    expect(screen.getByTestId('step-view-task-size-51')).toHaveTextContent(/^204$/)
    expect(rows[1]).toHaveTextContent('2 · TM match 99–101 %')
    expect(rows[1]).toHaveTextContent('Done')
    expect(rows[2]).toHaveTextContent('3 · Not captured')
    expect(rows[2]).toHaveTextContent('Unassigned')
    expect(rows[2]).toHaveTextContent('No due date')

    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Tasks' }))
    expect(screen.getByTestId('task-row-job:1')).toBeInTheDocument()
    expect(screen.queryByTestId('step-view-5')).not.toBeInTheDocument()
  })

  it('groups the joined files of each view on Files, the other files last', async () => {
    renderTab()
    const section = await openSection(100)
    // By name the files read api.md, faq.txt, guide.docx; grouped, the view's two come first.
    // Row by row: jsdom does not keep page order across a selector list.
    const order = [...section.querySelectorAll<HTMLElement>('tbody tr')]
      .map(tr => tr.dataset.testid)
      .filter(id => id?.startsWith('data-table-group-') || id?.startsWith('task-row-job:'))
    expect(order).toEqual(['data-table-group-view-5', 'task-row-job:2', 'task-row-job:1', 'data-table-group-files', 'task-row-job:3'])
    // Each group is named by a chip.
    expect(within(screen.getByTestId('data-table-group-view-5')).getByTestId('view-chip')).toHaveTextContent('View 1')
    expect(screen.getByTestId('data-table-group-view-5')).toHaveTextContent('2 files')
    expect(within(screen.getByTestId('data-table-group-files')).getByTestId('other-tasks-chip')).toHaveTextContent('Other tasks')
    await userEvent.click(within(screen.getByTestId('data-table-group-view-5')).getByRole('button', { name: 'Show views' }))
    expect(await screen.findByTestId('step-view-5')).toBeInTheDocument()
  })

  it('selects a view\'s files with one box on its group row, never one by one', async () => {
    renderTab()
    await openSection(100)
    expect(screen.queryByTestId('task-select-job:1')).not.toBeInTheDocument()
    expect(screen.queryByTestId('task-select-job:2')).not.toBeInTheDocument()
    expect(screen.getByTestId('task-select-job:3')).toBeInTheDocument()
    // A click on a joined file's first cell selects nothing either.
    await userEvent.click(screen.getByTestId('task-row-job:1').querySelector('td')!)
    expect(screen.queryByTestId('bulk-selected-count')).not.toBeInTheDocument()

    const box = within(screen.getByTestId('data-table-group-view-5')).getByRole('checkbox', { name: 'Select the 2 files of this view' })
    await userEvent.click(box)
    expect(box).toBeChecked()
    expect(screen.getByTestId('bulk-selected-count')).toHaveTextContent('2')
    await userEvent.click(box)
    expect(screen.queryByTestId('bulk-selected-count')).not.toBeInTheDocument()
  })

  it('says on the group row that a view is being created, or failed', async () => {
    listProjectTasks.mockResolvedValue(withState('creating'))
    renderTab()
    await openSection(100)
    expect(screen.getByTestId('data-table-group-view-5')).toHaveTextContent('2 filescreating…')
    cleanup()
    listProjectTasks.mockResolvedValue(withState('failed', 'Task 2 has no segments.'))
    renderTab()
    await openSection(100)
    const group = screen.getByTestId('data-table-group-view-5')
    expect(group).toHaveTextContent('failed')
    expect(group).not.toHaveTextContent('creating')
  })

  it('highlights and focuses the view Show views came from, until the next click', async () => {
    const second = {
      ...view, id: 6,
      members: [{ task_id: 31, job_id: 3, file_id: 30, file_name: 'faq.txt', status: 'in_progress' }],
      tasks: [task(61, 0, 'repetitions', 'Cara', 'open', 4, 20)],
    } as FilteredView
    listFilteredViews.mockResolvedValue([view, second])
    renderTab()
    await openSection(100)
    await userEvent.click(within(screen.getByTestId('data-table-group-view-5')).getByRole('button', { name: 'Show views' }))
    const group = await screen.findByTestId('step-view-5')
    expect(group).toHaveAttribute('data-attention', 'hold')
    expect(group).toHaveFocus()
    expect(screen.getByTestId('step-view-6')).not.toHaveAttribute('data-attention')
    // Any next click ends it.
    await userEvent.click(screen.getByTestId('step-view-6'))
    expect(group).not.toHaveAttribute('data-attention')
  })

  it('highlights nothing when the header toggle opens the list', async () => {
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    expect(await screen.findByTestId('step-view-5')).not.toHaveAttribute('data-attention')
  })

  it("offers only the view's actions while its files are ticked, and cancels it after asking", async () => {
    renderTab()
    await openSection(100)
    await userEvent.click(within(screen.getByTestId('data-table-group-view-5')).getByRole('checkbox'))
    const bar = screen.getByTestId('bulk-actions-bar')
    for (const id of ['bulk-open-editor-btn', 'bulk-cancel-view-btn', 'bulk-clear-btn', 'bulk-delete-btn']) {
      expect(within(bar).getByTestId(id)).toBeInTheDocument()
    }
    for (const id of ['bulk-download-btn', 'bulk-reimport-btn', 'bulk-pretranslate-btn', 'bulk-complete-btn', 'bulk-assign-btn', 'bulk-split-btn', 'bulk-filtered-view-btn']) {
      expect(within(bar).queryByTestId(id)).not.toBeInTheDocument()
    }
    expect(within(bar).getByTestId('bulk-cancel-view-btn')).toHaveTextContent('Cancel view')
    await userEvent.click(within(bar).getByTestId('bulk-cancel-view-btn'))
    expect(cancelFilteredView).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('bulk-cancel-view-confirm'))
    await waitFor(() => expect(cancelFilteredView).toHaveBeenCalledWith(5))
    expect(cancelFilteredView).toHaveBeenCalledTimes(1)
    // The server cancels in the background: the toast says it has begun.
    await waitFor(() => expect(toast.success).toHaveBeenCalledWith('Cancelling the view…'))
  })

  it('holds one kind of pick at a time: a view\'s files or other files', async () => {
    renderTab()
    await openSection(100)
    const viewBox = within(screen.getByTestId('data-table-group-view-5')).getByRole('checkbox')
    await userEvent.click(screen.getByTestId('task-select-job:3'))
    expect(screen.getByTestId('bulk-selected-count')).toHaveTextContent('1 task')
    await userEvent.click(viewBox)
    expect(screen.getByTestId('task-select-job:3')).not.toBeChecked()
    expect(screen.getByTestId('bulk-selected-count')).toHaveTextContent('2 tasks')
    await userEvent.click(screen.getByTestId('task-select-job:3'))
    expect(viewBox).not.toBeChecked()
    expect(screen.getByTestId('bulk-selected-count')).toHaveTextContent('1 task')
    expect(screen.getByTestId('bulk-assign-btn')).toBeInTheDocument()
  })

  it('has no toggle on a step without a view', async () => {
    listProjectTasks.mockResolvedValue(tasks.map(t => ({ ...t, task_view_id: 0, task_view_assignee_names: [], task_view_done: 0, task_view_state: '' })))
    renderTab()
    await openSection(100)
    expect(screen.getByTestId('task-row-job:1')).toBeInTheDocument()
    expect(screen.queryByTestId('task-step-mode-100')).not.toBeInTheDocument()
  })

  it('groups each view with its own tasks when a step has two views', async () => {
    const second = {
      ...view, id: 6,
      members: [{ task_id: 31, job_id: 3, file_id: 30, file_name: 'faq.txt', status: 'in_progress' }],
      tasks: [task(61, 0, 'repetitions', 'Cara', 'open', 4, 20), task(62, 1, 'rest', 'Cara', 'open', 9, 60)],
    } as FilteredView
    // Newest first, as the server lists them: the list numbers and orders them oldest first.
    listFilteredViews.mockResolvedValue([second, view])
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    const groups = await screen.findAllByRole('group')
    expect(groups.map(g => g.getAttribute('aria-label'))).toEqual([
      'View 1 · 2 files: guide.docx, api.md',
      'View 2 · 1 file: faq.txt',
    ])
    expect(groups.map(g => within(g).getByTestId('view-chip').textContent)).toEqual(['View 1', 'View 2'])
    expect(within(groups[0]).getAllByTestId(/^step-view-task-\d+$/).map(r => r.dataset.testid)).toEqual(['step-view-task-51', 'step-view-task-52', 'step-view-task-53'])
    expect(within(groups[1]).getAllByTestId(/^step-view-task-\d+$/).map(r => r.dataset.testid)).toEqual(['step-view-task-61', 'step-view-task-62'])
  })

  it('cancels a view from the bar once all its tasks are ticked, after asking', async () => {
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await userEvent.click(await screen.findByTestId('step-view-select-51'))
    // One task of three: the view itself is not picked.
    expect(screen.queryByTestId('bulk-cancel-view-btn')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('step-view-select-all-5'))
    await userEvent.click(screen.getByTestId('bulk-cancel-view-btn'))
    expect(cancelFilteredView).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('bulk-cancel-view-confirm'))
    await waitFor(() => expect(cancelFilteredView).toHaveBeenCalledWith(5))
    expect(cancelFilteredView).toHaveBeenCalledTimes(1)
  })
})

describe('the view tasks selection bar', () => {
  async function openList() {
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
  }

  it('reopens the completed tasks and completes the open ones, each skipping the other kind', async () => {
    await openList()
    await userEvent.click(screen.getByTestId('step-view-select-51'))
    await userEvent.click(screen.getByTestId('step-view-select-52'))
    const bar = screen.getByTestId('view-task-actions-bar')
    expect(within(bar).getByTestId('view-task-selected-count')).toHaveTextContent('2 tasks selected')
    // One task at a time: two are ticked.
    for (const id of ['view-task-open-editor-btn', 'view-task-reimport-btn']) {
      expect(within(bar).getByTestId(id)).toHaveAttribute('aria-disabled', 'true')
    }
    expect(within(bar).getByTestId('view-task-download-btn')).toBeDisabled()
    await userEvent.click(within(bar).getByTestId('view-task-reopen-btn'))
    await waitFor(() => expect(reopenFilteredViewTask).toHaveBeenCalledWith(5, 52))
    expect(reopenFilteredViewTask).toHaveBeenCalledTimes(1)

    await userEvent.click(within(bar).getByTestId('view-task-complete-btn'))
    expect(completeFilteredViewTask).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('view-task-complete-confirm'))
    await waitFor(() => expect(completeFilteredViewTask).toHaveBeenCalledWith(5, 51))
    expect(completeFilteredViewTask).toHaveBeenCalledTimes(1)
  })

  it('assigns the open tasks to a member, keeping their due dates, and offers no vendor', async () => {
    await openList()
    await userEvent.click(screen.getByTestId('step-view-select-all-5'))
    expect(screen.getByTestId('view-task-selected-count')).toHaveTextContent('3 tasks selected')
    await userEvent.click(screen.getByTestId('bulk-assign-btn'))
    await userEvent.click(await screen.findByTestId('bulk-assign-user-9'))
    expect(screen.queryByTestId('bulk-assign-vendor-4')).not.toBeInTheDocument()
    expect(updateFilteredViewTask).not.toHaveBeenCalled()
    await userEvent.click(await screen.findByTestId('view-task-assign-confirm'))
    await waitFor(() => expect(updateFilteredViewTask).toHaveBeenCalledTimes(2))
    // 52 is completed: it keeps its linguist.
    expect(updateFilteredViewTask).toHaveBeenCalledWith(5, 51, { assigned_to: 9, deadline: null })
    expect(updateFilteredViewTask).toHaveBeenCalledWith(5, 53, { assigned_to: 9, deadline: null })
  })

  it('sets the due date of the open tasks only, keeping their linguists', async () => {
    await openList()
    await userEvent.click(screen.getByTestId('step-view-select-all-5'))
    openPicker('bulk-deadline-btn')
    clickPreset('2 days')
    await waitFor(() => expect(updateFilteredViewTask).toHaveBeenCalledTimes(2))
    const due = expect.stringMatching(/^\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:00\.000Z$/)
    // 52 is completed: it is skipped.
    expect(updateFilteredViewTask).toHaveBeenCalledWith(5, 51, { assigned_to: 51, deadline: due })
    expect(updateFilteredViewTask).toHaveBeenCalledWith(5, 53, { assigned_to: null, deadline: due })
  })

  it('turns its write actions off on an archived project, and keeps Open in editor and Download on', async () => {
    renderTab(true, jobs.map(j => ({ ...j, project_archived: true })))
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
    const isOff = (el: HTMLElement) => el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true'
    // One task: Update from file would take it on a live project.
    await userEvent.click(screen.getByTestId('step-view-select-51'))
    let bar = screen.getByTestId('view-task-actions-bar')
    expect(isOff(within(bar).getByTestId('view-task-reimport-btn'))).toBe(true)
    expect(within(bar).getByTestId('view-task-open-editor-btn')).toBeEnabled()
    expect(within(bar).getByTestId('view-task-download-btn')).toBeEnabled()
    // An open task and a completed one: Complete and Reopen would each take
    // one on a live project.
    await userEvent.click(screen.getByTestId('step-view-select-52'))
    bar = screen.getByTestId('view-task-actions-bar')
    for (const id of ['view-task-complete-btn', 'view-task-reopen-btn', 'bulk-assign-btn', 'bulk-deadline-btn']) {
      expect(isOff(within(bar).getByTestId(id)), id).toBe(true)
    }
  })

  it('downloads one ticked task in the task download menu\'s bilingual formats only', async () => {
    await openList()
    await userEvent.click(screen.getByTestId('step-view-select-53'))
    await userEvent.click(screen.getByTestId('view-task-download-btn'))
    // A task holds some segments of its files: no translated file, no upload.
    for (const kind of ['xliff', 'sdlxliff', 'review_docx', 'review_xlsx']) {
      expect(await screen.findByTestId(`view-task-download-${kind}`)).toBeInTheDocument()
    }
    expect(screen.queryByTestId('view-task-download-source')).not.toBeInTheDocument()
    expect(screen.queryByTestId('view-task-download-original')).not.toBeInTheDocument()
    await userEvent.click(screen.getByTestId('view-task-download-sdlxliff'))
    await waitFor(() => expect(downloadFilteredViewTask).toHaveBeenCalledWith(5, 53, 'sdlxliff'))
    expect(screen.getByTestId('view-task-reimport-btn')).toBeEnabled()
    expect(screen.getByTestId('view-task-open-editor-btn')).toBeEnabled()
  })

  it('clears every tick when the step switches between Tasks and Views, so no bar stays behind', async () => {
    await openList()
    await userEvent.click(screen.getByTestId('step-view-select-51'))
    expect(screen.getByTestId('view-task-actions-bar')).toBeInTheDocument()
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Tasks' }))
    expect(screen.queryByTestId('view-task-actions-bar')).not.toBeInTheDocument()
    expect(screen.queryByTestId('bulk-actions-bar')).not.toBeInTheDocument()

    await userEvent.click(screen.getByTestId('task-select-job:3'))
    expect(screen.getByTestId('bulk-selected-count')).toHaveTextContent('1 task')
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    expect(screen.queryByTestId('bulk-actions-bar')).not.toBeInTheDocument()
    expect(screen.getByTestId('step-view-select-51')).not.toBeChecked()

    // Show views switches too.
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Tasks' }))
    await userEvent.click(screen.getByTestId('task-select-job:3'))
    await userEvent.click(within(screen.getByTestId('data-table-group-view-5')).getByRole('button', { name: 'Show views' }))
    expect(screen.queryByTestId('bulk-actions-bar')).not.toBeInTheDocument()
  })

  it('shows no boxes to a non-manager', async () => {
    renderTab(false)
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
    expect(screen.queryByTestId('step-view-select-51')).not.toBeInTheDocument()
  })
})

describe('a view being cancelled', () => {
  it('says cancelling… on the group row, with no box to tick it again', async () => {
    listProjectTasks.mockResolvedValue(withState('cancelling'))
    renderTab()
    await openSection(100)
    const group = screen.getByTestId('data-table-group-view-5')
    expect(group).toHaveTextContent('2 filescancelling…')
    expect(within(group).queryByRole('checkbox')).not.toBeInTheDocument()
  })

  it('reads the jobs, the Tasks lists and the views again once the cancel ends', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    listProjectTasks.mockResolvedValue(withState('cancelling'))
    const qc = renderTab()
    // One read under each key the cancel makes stale, with no screen on it,
    // so it stays marked stale once invalidated.
    const stale = [queryKeys.jobs.byProject(42), [...queryKeys.tasks.all, 'probe'], [...queryKeys.filteredView.all, 'probe']]
    for (const key of stale) qc.setQueryData(key, [])
    const invalidated = () => stale.map(key => qc.getQueryState(key)?.isInvalidated)
    await openSection(100)
    expect(screen.getByTestId('data-table-group-view-5')).toHaveTextContent('cancelling…')
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(invalidated()).toEqual([false, false, false])

    listProjectTasks.mockResolvedValue(tasks.map(t => ({ ...t, task_view_id: 0 })))
    await act(() => vi.advanceTimersByTimeAsync(3100))
    await waitFor(() => expect(screen.queryByTestId('data-table-group-view-5')).not.toBeInTheDocument())
    expect(invalidated()).toEqual([true, true, true])
  })

  it('offers no box on the Views list while the view is being cancelled', async () => {
    listFilteredViews.mockResolvedValue([{ ...view, state: 'cancelling' }])
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    const list = await screen.findByTestId('step-view-5')
    expect(list).toHaveTextContent('Cancelling…')
    expect(screen.getByTestId('step-view-task-51')).toBeInTheDocument()
    expect(screen.queryByTestId('step-view-select-51')).not.toBeInTheDocument()
    expect(screen.queryByTestId('step-view-select-all-5')).not.toBeInTheDocument()
  })

  it('reads the tasks and the views again while a view is being cancelled, and not once it is ready', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    listProjectTasks.mockResolvedValue(withState('cancelling'))
    listFilteredViews.mockResolvedValue([{ ...view, state: 'cancelling' }])
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
    const [tasksBefore, viewsBefore] = [listProjectTasks.mock.calls.length, listFilteredViews.mock.calls.length]
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(listProjectTasks.mock.calls.length).toBeGreaterThan(tasksBefore)
    expect(listFilteredViews.mock.calls.length).toBeGreaterThan(viewsBefore)

    cleanup()
    listProjectTasks.mockClear().mockResolvedValue(tasks)
    listFilteredViews.mockClear().mockResolvedValue([view])
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(listProjectTasks).toHaveBeenCalledTimes(1)
    expect(listFilteredViews).toHaveBeenCalledTimes(1)
  })
})

describe('a view whose files are moving on', () => {
  // Every task the view created is completed. Until the background moves
  // the files on, the joined tasks are in progress at the view's step; once
  // moved, they are completed and the next step is in progress. `done`: the
  // view has moved its files on before (a send back brought them back).
  const rows = (moved: boolean, done = moved) => tasks.map(t => {
    if (t.task_view_id) return { ...t, task_view_done: 3, task_view_moved_on: done, status: moved ? 'completed' : 'in_progress' }
    if (t.job_id !== 3 && t.workflow_step_id === 200) return { ...t, status: moved ? 'in_progress' : 'pending' }
    return t
  })
  const viewRead = (moved: boolean, done = moved): FilteredView => ({
    ...view,
    done_at: done ? '2026-12-10T10:00:00Z' : null,
    tasks: view.tasks.map(t => ({ ...t, status: 'completed' as const })),
    members: view.members.map(m => ({ ...m, status: moved ? 'completed' : 'in_progress' })),
  })

  async function expectPollsUntilMoved(sentBack: boolean) {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    listProjectTasks.mockResolvedValue(rows(false, sentBack))
    listFilteredViews.mockResolvedValue([viewRead(false, sentBack)])
    const qc = renderTab()
    const stale = [queryKeys.jobs.byProject(42), [...queryKeys.tasks.all, 'probe'], [...queryKeys.filteredView.all, 'probe']]
    for (const key of stale) qc.setQueryData(key, [])
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await screen.findByTestId('step-view-5')
    const [tasksBefore, viewsBefore] = [listProjectTasks.mock.calls.length, listFilteredViews.mock.calls.length]
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(listProjectTasks.mock.calls.length).toBeGreaterThan(tasksBefore)
    expect(listFilteredViews.mock.calls.length).toBeGreaterThan(viewsBefore)

    listProjectTasks.mockResolvedValue(rows(true))
    listFilteredViews.mockResolvedValue([viewRead(true)])
    await act(() => vi.advanceTimersByTimeAsync(3100))
    await waitFor(() => expect(qc.getQueryState(queryKeys.jobs.byProject(42))?.isInvalidated).toBe(true))
    for (const key of stale) expect(qc.getQueryState(key)?.isInvalidated, JSON.stringify(key)).toBe(true)
    const [tasksAfter, viewsAfter] = [listProjectTasks.mock.calls.length, listFilteredViews.mock.calls.length]
    await act(() => vi.advanceTimersByTimeAsync(10_000))
    expect(listProjectTasks.mock.calls.length).toBe(tasksAfter)
    expect(listFilteredViews.mock.calls.length).toBe(viewsAfter)
  }

  it('reads the tasks and the views again until the files moved on, then reads everything again', async () => {
    await expectPollsUntilMoved(false)
  })

  it('does the same when the files move on again after a send back to a done view', async () => {
    await expectPollsUntilMoved(true)
  })

  it('reads less often once the files have waited for minutes, so a move that failed for good is not read every 3 s', async () => {
    vi.useFakeTimers({ shouldAdvanceTime: true })
    listProjectTasks.mockResolvedValue(rows(false))
    renderTab()
    await openSection(100)
    await act(() => vi.advanceTimersByTimeAsync(3 * 60_000))
    const calls = listProjectTasks.mock.calls.length
    await act(() => vi.advanceTimersByTimeAsync(3100))
    expect(listProjectTasks.mock.calls.length).toBe(calls)
    await act(() => vi.advanceTimersByTimeAsync(30_000))
    expect(listProjectTasks.mock.calls.length).toBeGreaterThan(calls)
  })
})

describe('a done view', () => {
  const DONE_REASON = 'The view is done: its files have moved on to their next step, so it can no longer be cancelled.'
  const isOff = (el: HTMLElement) => el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true'

  it('offers Cancel view on the Tasks bar off, with the reason', async () => {
    listProjectTasks.mockResolvedValue(tasks.map(t => (t.task_view_id ? { ...t, task_view_done: 3, task_view_moved_on: true } : t)))
    renderTab()
    await openSection(100)
    await userEvent.click(within(screen.getByTestId('data-table-group-view-5')).getByRole('checkbox'))
    const btn = screen.getByTestId('bulk-cancel-view-btn')
    expect(isOff(btn)).toBe(true)
    await expectTooltip(btn, DONE_REASON)
    await userEvent.click(btn)
    expect(screen.queryByTestId('bulk-cancel-view-confirm')).not.toBeInTheDocument()
  })

  it('offers Cancel view on the Views list bar off, with the reason', async () => {
    listFilteredViews.mockResolvedValue([{ ...view, done_at: '2026-12-10T10:00:00Z', tasks: view.tasks.map(t => ({ ...t, status: 'completed' as const })) }])
    renderTab()
    await openSection(100)
    await userEvent.click(within(mode(100)).getByRole('radio', { name: 'Views' }))
    await userEvent.click(await screen.findByTestId('step-view-select-all-5'))
    const btn = screen.getByTestId('bulk-cancel-view-btn')
    expect(isOff(btn)).toBe(true)
    await expectTooltip(btn, DONE_REASON)
  })
})
