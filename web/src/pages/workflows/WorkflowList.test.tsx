// The workflow list: a click on a row opens it, as on the other lists;
// its delete asks first and does not open it.

import { afterEach, describe, expect, it, vi } from 'vitest'
import { cleanup, render, screen } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { MemoryRouter } from 'react-router-dom'
import WorkflowList from './WorkflowList'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))
vi.mock('@/api', () => ({
  listWorkflows: () => Promise.resolve([{ id: 4, name: 'Legal', steps: [] }]),
  listStepDefinitions: () => Promise.resolve([]),
  createWorkflow: vi.fn(),
  deleteWorkflow: vi.fn(),
}))
vi.mock('../../components/workflow/WorkflowStepChips', () => ({ WorkflowStepChips: () => null }))
// The edit dialog loads its own workflow; here it only says which one is open.
vi.mock('../../components/workflow/WorkflowEditDialog', () => ({
  WorkflowEditDialog: ({ workflowId }: { workflowId: number | null }) =>
    workflowId == null ? null : <div data-testid="edit-open">{workflowId}</div>,
}))

afterEach(cleanup)

function renderList() {
  render(
    <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
      <MemoryRouter initialEntries={['/workflows']}><WorkflowList /></MemoryRouter>
    </QueryClientProvider>,
  )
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
})
