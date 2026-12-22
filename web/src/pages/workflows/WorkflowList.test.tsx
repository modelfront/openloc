// The workflow list: a click on a row opens it, as on the other lists;
// its delete asks first and does not open it. The New workflow dialog keeps
// its draft while the step library is fetched again.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { act, cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import WorkflowList from './WorkflowList'
import type { StepDefinitionRow } from '../../api'
import type { WorkflowStep } from '../../components/WorkflowStepsEditor'
import { queryKeys } from '../../lib/query-keys'

const listStepDefinitions = vi.fn((): Promise<StepDefinitionRow[]> => Promise.resolve([]))

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/api', () => ({
  listWorkflows: () => Promise.resolve([{ id: 4, name: 'Legal', steps: [] }]),
  listStepDefinitions: () => listStepDefinitions(),
  createWorkflow: vi.fn(),
  deleteWorkflow: vi.fn(),
}))
vi.mock('../../components/workflow/WorkflowStepChips', () => ({ WorkflowStepChips: () => null }))
// The edit dialog loads its own workflow; here it only says which one is open.
vi.mock('../../components/workflow/WorkflowEditDialog', () => ({
  WorkflowEditDialog: ({ workflowId }: { workflowId: number | null }) =>
    workflowId == null ? null : <div data-testid="edit-open">{workflowId}</div>,
}))

// The steps editor is its own component; here it shows the draft's rows, adds
// one, and reads the step library as the real one does.
vi.mock('../../components/WorkflowStepsEditor', async (importOriginal) => {
  const actual = await importOriginal<typeof import('../../components/WorkflowStepsEditor')>()
  const { useQuery } = await import('@tanstack/react-query')
  return {
    ...actual,
    WorkflowStepsEditor: function StepsEditorStub({ steps, onChange }: { steps: WorkflowStep[]; onChange: (s: WorkflowStep[]) => void }) {
      const { data } = useQuery({ queryKey: queryKeys.stepDefinitions.all, queryFn: () => listStepDefinitions() })
      return (
        <div>
          <span data-testid="library-size">{data?.length ?? 0}</span>
          <span data-testid="draft-steps">{steps.map(s => s.name || '-').join(',')}</span>
          <button type="button" onClick={() => onChange([...steps, { step_definition_id: null, name: '', step_type: 'human' }])}>Add step</button>
        </div>
      )
    },
  }
})

afterEach(() => {
  cleanup()
  listStepDefinitions.mockReset().mockResolvedValue([])
})

const definition = (id: number, name: string) =>
  ({ id, name, step_type: 'human', ai_router_id: null }) as unknown as StepDefinitionRow

function renderList() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(
    <QueryClientProvider client={client}>
      <MemoryRouter initialEntries={['/workflows']}><WorkflowList /></MemoryRouter>
    </QueryClientProvider>,
  )
  return client
}

describe('WorkflowList', () => {
  it('opens a workflow from a click on its row, with no pen to aim at', async () => {
    renderList()
    const row = await screen.findByTestId('workflow-4')
    expect(screen.queryByRole('button', { name: 'Edit' })).toBeNull()
    await userEvent.click(row)
    expect(screen.getByTestId('edit-open')).toHaveTextContent('4')
  })

  it('opens a workflow from the keyboard', async () => {
    renderList()
    const row = await screen.findByTestId('workflow-4')
    row.focus()
    await userEvent.keyboard('{Enter}')
    expect(screen.getByTestId('edit-open')).toHaveTextContent('4')
  })

  it('asks before deleting, and the delete does not open the workflow', async () => {
    renderList()
    await userEvent.click(await screen.findByTestId('delete-workflow-4'))
    expect(screen.queryByTestId('edit-open')).toBeNull()
    expect(await screen.findByRole('alertdialog')).toHaveTextContent('Legal')
  })

  it('keeps the New workflow draft when the step library is fetched again', async () => {
    const library = [definition(1, 'Translation'), definition(2, 'Review')]
    listStepDefinitions.mockResolvedValue(library)
    const client = renderList()
    const create = await screen.findByTestId('new-workflow')
    await vi.waitFor(() => expect(create).toBeEnabled())
    await userEvent.click(create)
    expect(screen.getByTestId('draft-steps')).toHaveTextContent('Translation,Review')
    await userEvent.click(screen.getByRole('button', { name: 'Add step' }))
    expect(screen.getByTestId('draft-steps')).toHaveTextContent('Translation,Review,-')

    // Someone else adds a library step; the list arrives again as a new array.
    listStepDefinitions.mockResolvedValue([...library, definition(3, 'Proofreading')])
    await act(() => client.refetchQueries({ queryKey: queryKeys.stepDefinitions.all }))
    await vi.waitFor(() => expect(screen.getByTestId('library-size')).toHaveTextContent('3'))
    expect(screen.getByTestId('draft-steps')).toHaveTextContent('Translation,Review,-')
  })
})
