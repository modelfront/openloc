// A filtered view's controls on an archived project: Create view, Cancel
// view and the view tasks' write actions are off and say why; Open in editor
// and Download stay on.
import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'

import type { FilteredView, FilteredViewTask, Job } from '@/api'
import { queryKeys } from '@/lib/query-keys'
import { ARCHIVED_HINT } from '@/lib/task-edit'
import { expectTooltip } from '@/test/tooltip'
import { BulkCancelViewButton } from './BulkCancelViewButton'
import { BulkFilteredViewButton } from './BulkFilteredViewButton'
import { ViewTaskActionsBar } from './ViewTaskActionsBar'
import type { StepTarget } from './bulk-job-actions-eligibility'

const task = (id: number, status: FilteredViewTask['status']): FilteredViewTask => ({
  id, order: id, kind: 'rest', min_match: null, max_match: null, assigned_to: 7, assignee_name: 'Ann',
  deadline: null, status, completed_at: null,
})
const view: FilteredView = {
  id: 5, project_id: 1, target_language: 'de', workflow_step_id: 100, step_name: 'Translate', state: 'ready', failure_reason: null, done_at: null,
  created_at: '', members: [{ task_id: 11, job_id: 1, file_id: 10, file_name: 'a.docx', status: 'in_progress' }],
  tasks: [task(51, 'open'), task(52, 'completed')],
}
vi.mock('@/api', async importOriginal => ({
  ...(await importOriginal<typeof import('@/api')>()),
  listFilteredViews: () => Promise.resolve([view]),
}))

afterEach(cleanup)

function renderIn(ui: React.ReactNode) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  qc.setQueryData(queryKeys.filteredView.byProject(1), [view])
  render(<QueryClientProvider client={qc}><MemoryRouter>{ui}</MemoryRouter></QueryClientProvider>)
}

// A button with a reason stays hoverable when off: aria-disabled, not disabled.
const isOff = (id: string) => {
  const el = screen.getByTestId(id)
  return el.hasAttribute('disabled') || el.getAttribute('aria-disabled') === 'true'
}

const target = (id: number): StepTarget => ({
  job: { id, file_name: `f${id}.txt`, target_language: 'de' } as Job,
  assignmentId: id, status: 'in_progress', stepType: 'translate', state: 'in_progress' as StepTarget['state'],
  stepName: 'Translate', deadline: null, assignedTo: null, vendorOrgId: null, holderName: null, split: false,
  workflowStepId: 100, viewId: null,
})

describe.each([false, true])('archived: %s', archived => {
  it('Create view and Cancel view', async () => {
    renderIn(<>
      <BulkFilteredViewButton projectId={1} targets={[target(1), target(2)]} disabled={false} archived={archived} onCreated={vi.fn()} />
      <BulkCancelViewButton projectId={1} viewIds={[5]} disabled={false} archived={archived} done={false} onDone={vi.fn()} />
    </>)
    for (const id of ['bulk-filtered-view-btn', 'bulk-cancel-view-btn']) {
      expect(isOff(id), id).toBe(archived)
      if (archived) await expectTooltip(screen.getByTestId(id), ARCHIVED_HINT)
    }
  })

  it("the view tasks' write actions, with every task of the view ticked", async () => {
    renderIn(<ViewTaskActionsBar projectId={1} archived={archived} picked={new Set([51, 52])} onClear={vi.fn()} />)
    const writes = ['bulk-assign-btn', 'bulk-deadline-btn', 'view-task-complete-btn', 'view-task-reopen-btn', 'bulk-cancel-view-btn']
    for (const id of writes) expect(isOff(id), id).toBe(archived)
    if (archived) for (const id of writes) await expectTooltip(screen.getByTestId(id), ARCHIVED_HINT)
  })

  it('one task: Update from file follows the project, Open in editor and Download stay on', async () => {
    renderIn(<ViewTaskActionsBar projectId={1} archived={archived} picked={new Set([51])} onClear={vi.fn()} />)
    expect(isOff('view-task-reimport-btn')).toBe(archived)
    if (archived) await expectTooltip(screen.getByTestId('view-task-reimport-btn'), ARCHIVED_HINT)
    expect(isOff('view-task-open-editor-btn')).toBe(false)
    expect(isOff('view-task-download-btn')).toBe(false)
  })
})
