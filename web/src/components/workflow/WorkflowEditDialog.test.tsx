// WorkflowEditDialog: the name is validated inline (zod + FormField) and the
// save goes through useMutationWithToast — success closes the dialog and
// invalidates the workflow + step-definition lists. A refetch of the workflow
// keeps the edits in progress.
import { describe, it, expect, vi, afterEach, beforeEach } from 'vitest'
import { act, render, screen, cleanup, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { WorkflowEditDialog } from './WorkflowEditDialog'
import type { WorkflowDetail, WorkflowDefinitionStepRow } from '../../api'
import type { WorkflowStep } from '../WorkflowStepsEditor'
import { queryKeys } from '../../lib/query-keys'

const step: WorkflowDefinitionStepRow = {
  id: 1, workflow_id: 7, step_order: 1, default_assignee: null, step_definition_id: 3,
  name: 'Translation', step_type: 'human', role_required: 'translator', ai_router_id: null,
  definition_deleted: false, assignee_name: null,
}
const workflow: WorkflowDetail = {
  id: 7, tenant_id: 1, name: 'Standard', created_at: '', updated_at: '', deleted_at: '', steps: [step],
}

const getWorkflow = vi.fn()
const updateWorkflow = vi.fn()
vi.mock('../../api', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../api')>()
  return {
    ...actual,
    getWorkflow: (...args: unknown[]) => getWorkflow(...args),
    updateWorkflow: (...args: unknown[]) => updateWorkflow(...args),
  }
})
// The steps editor is its own component; here it shows the draft's rows and adds one.
vi.mock('../WorkflowStepsEditor', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../WorkflowStepsEditor')>()
  return {
    ...actual,
    WorkflowStepsEditor: ({ steps, onChange }: { steps: WorkflowStep[]; onChange: (s: WorkflowStep[]) => void }) => (
      <div>
        <span data-testid="draft-steps">{steps.map(s => s.name || '-').join(',')}</span>
        <button type="button" onClick={() => onChange([...steps, { step_definition_id: null, name: '', step_type: 'human' }])}>Add step</button>
      </div>
    ),
  }
})

beforeEach(() => {
  getWorkflow.mockReset().mockResolvedValue(workflow)
  updateWorkflow.mockReset().mockResolvedValue(workflow)
})
afterEach(cleanup)

function setup() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  const onClose = vi.fn()
  render(
    <QueryClientProvider client={qc}>
      <WorkflowEditDialog workflowId={7} onClose={onClose} />
    </QueryClientProvider>,
  )
  return { qc, onClose, invalidate }
}

/**
 * The name input renders as soon as the query resolves, but its value arrives
 * one tick later from `reset({ name })` in a `useEffect`. `findByTestId`
 * therefore can return the element while it still holds the `''` default, so
 * every test waits for the SEEDED value rather than just for existence.
 *
 * Do not simplify this back to a bare `findByTestId` + one-shot assertion:
 * testing-library usually flushes the effect first, so the empty-value window
 * only opens under load, where it is intermittent rather than reproducible.
 */
async function seededNameInput(): Promise<HTMLElement> {
  const name = await screen.findByTestId('workflow-edit-name')
  await waitFor(() => expect(name).toHaveValue('Standard'))
  return name
}

describe('WorkflowEditDialog', () => {
  it('seeds the name from the workflow and refuses an empty name inline', async () => {
    const user = userEvent.setup()
    const { onClose } = setup()
    const name = await seededNameInput()
    await user.clear(name)
    await user.click(screen.getByTestId('workflow-edit-save'))
    expect(await screen.findByText('Workflow name is required')).toBeInTheDocument()
    expect(updateWorkflow).not.toHaveBeenCalled()
    expect(onClose).not.toHaveBeenCalled()
  })

  it('saves the trimmed name with the steps, invalidates lists and closes', async () => {
    const user = userEvent.setup()
    const { onClose, invalidate } = setup()
    const name = await seededNameInput()
    await user.clear(name)
    await user.type(name, '  Renamed  ')
    await user.click(screen.getByTestId('workflow-edit-save'))
    await waitFor(() => expect(onClose).toHaveBeenCalled())
    expect(updateWorkflow).toHaveBeenCalledWith(7, {
      name: 'Renamed',
      steps: [{ step_definition_id: 3, default_assignee: null }],
    })
    const keys = invalidate.mock.calls.map(c => c[0]?.queryKey)
    expect(keys).toContainEqual(['workflows'])
    expect(keys).toContainEqual(['step-definitions'])
  })

  it('stays open when the save is rejected', async () => {
    updateWorkflow.mockRejectedValue(new Error('boom'))
    const user = userEvent.setup()
    const { onClose } = setup()
    await seededNameInput()
    await user.click(screen.getByTestId('workflow-edit-save'))
    await waitFor(() => expect(updateWorkflow).toHaveBeenCalled())
    await waitFor(() => expect(screen.getByTestId('workflow-edit-save')).toBeEnabled())
    expect(onClose).not.toHaveBeenCalled()
  })

  it('keeps the edits in progress when the workflow is fetched again', async () => {
    const user = userEvent.setup()
    const { qc } = setup()
    const name = await seededNameInput()
    await user.type(name, ' v2')
    await user.click(screen.getByRole('button', { name: 'Add step' }))
    expect(screen.getByTestId('draft-steps')).toHaveTextContent('Translation,-')

    getWorkflow.mockResolvedValue({ ...workflow, name: 'Renamed elsewhere' })
    await act(() => qc.refetchQueries({ queryKey: queryKeys.workflows.detail(7) }))
    await waitFor(() => expect(qc.getQueryData<WorkflowDetail>(queryKeys.workflows.detail(7))?.name).toBe('Renamed elsewhere'))
    expect(name).toHaveValue('Standard v2')
    expect(screen.getByTestId('draft-steps')).toHaveTextContent('Translation,-')
  })

  it('reopens on the workflow as fetched now, not on the copy cached at the last open', async () => {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    const dialog = (workflowId: number | null) => (
      <QueryClientProvider client={qc}>
        <WorkflowEditDialog workflowId={workflowId} onClose={() => {}} />
      </QueryClientProvider>
    )
    const { rerender } = render(dialog(null))
    rerender(dialog(7))
    await seededNameInput()
    rerender(dialog(null))
    await waitFor(() => expect(screen.queryByTestId('workflow-edit-name')).not.toBeInTheDocument())

    let arrive: (w: WorkflowDetail) => void = () => {}
    getWorkflow.mockReturnValue(new Promise<WorkflowDetail>((resolve) => { arrive = resolve }))
    rerender(dialog(7))
    await waitFor(() => expect(getWorkflow).toHaveBeenCalledTimes(2))
    expect(screen.queryByTestId('workflow-edit-name')).not.toBeInTheDocument()

    await act(async () => { arrive({ ...workflow, name: 'Saved by someone else' }) })
    const name = await screen.findByTestId('workflow-edit-name')
    await waitFor(() => expect(name).toHaveValue('Saved by someone else'))
  })
})
