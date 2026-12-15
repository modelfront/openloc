import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { LabelManager } from './LabelManager'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listLabels = vi.fn()
const deleteLabel = vi.fn()
vi.mock('../../api', () => ({
  listLabels: (...a: unknown[]) => listLabels(...a),
  createLabel: vi.fn(),
  deleteLabel: (...a: unknown[]) => deleteLabel(...a),
  createLabelValue: vi.fn(),
  deleteLabelValue: vi.fn(),
}))

function renderManager({ canDelete = false } = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <LabelManager canEdit canDelete={canDelete} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('LabelManager', () => {
  it('a failed load shows the error with a Retry, not "No labels yet"', async () => {
    const user = userEvent.setup()
    listLabels.mockRejectedValueOnce(new Error('server unavailable'))
    renderManager()

    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the labels: server unavailable")
    expect(screen.queryByText(/No labels yet/)).not.toBeInTheDocument()

    listLabels.mockResolvedValueOnce([
      { id: 1, name: 'Country', system: false, in_use: false, values: [] },
    ])
    await user.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByTestId('label-row-1')).toHaveTextContent('Country')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })
})

describe('LabelManager add form', () => {
  it('keeps Add disabled until a name is typed, and says why', async () => {
    const user = userEvent.setup()
    listLabels.mockResolvedValue([])
    renderManager()
    await user.click(await screen.findByTestId('add-label-button'))
    const add = () => screen.getByTestId('new-label-submit')
    expect(add()).toHaveAttribute('aria-disabled', 'true')
    await user.hover(add())
    expect(await screen.findByText('Enter a label name first.')).toBeInTheDocument()
    await user.type(screen.getByTestId('new-label-name'), '   ')
    expect(add()).toHaveAttribute('aria-disabled', 'true')
    await user.type(screen.getByTestId('new-label-name'), 'Country')
    expect(add()).not.toHaveAttribute('aria-disabled')
    expect(add()).toBeEnabled()
  })
})

describe('LabelManager delete', () => {
  beforeEach(() => {
    listLabels.mockResolvedValue([
      { id: 1, name: 'Customer', system: true, in_use: false, values: [] },
      { id: 2, name: 'Country', system: false, in_use: false, values: [{ id: 20, value: 'Japan', in_use: false, project_count: 0 }] },
    ])
    deleteLabel.mockResolvedValue(undefined)
  })

  it('asks first, and deletes only on confirm', async () => {
    const user = userEvent.setup()
    renderManager({ canDelete: true })

    await user.click(await screen.findByTestId('label-delete-2'))
    expect(screen.getByText('Delete label Country?')).toBeInTheDocument()
    await user.click(screen.getByRole('button', { name: 'Cancel' }))
    expect(deleteLabel).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('label-delete-2'))
    await user.click(screen.getByTestId('label-delete-confirm'))
    await waitFor(() => expect(deleteLabel).toHaveBeenCalledTimes(1))
    expect(deleteLabel.mock.calls[0][0]).toBe(2)
  })

  it('a built-in label has no bin, but keeps the empty slot', async () => {
    renderManager({ canDelete: true })
    const row = await screen.findByTestId('label-row-1')
    expect(screen.queryByTestId('label-delete-1')).not.toBeInTheDocument()
    expect(row.querySelector('span[aria-hidden].size-8')).not.toBeNull()
    expect(screen.getByTestId('label-delete-2')).toBeInTheDocument()
  })
})
