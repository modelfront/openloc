import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import NewAnalysisModal from './NewAnalysisModal'

// listJobs is disabled while the modal is closed, so it returns `undefined`
// and the component's `jobs = []` destructuring default produces a fresh array
// each render — the condition an effect-synced selection loops on. Keep the
// mock returning data so the open-state path is also exercised.
vi.mock('../api/analytics', () => ({
  listJobs: () => Promise.resolve([
    { id: 1, file_name: 'a.docx', target_language: 'es' },
    { id: 2, file_name: 'b.docx', target_language: 'fr' },
  ]),
}))
const mockCreateAnalysis = vi.fn()
vi.mock('../api/analyses', () => ({
  createAnalysis: (...a: unknown[]) => mockCreateAnalysis(...a),
}))

function renderModal(props: Partial<React.ComponentProps<typeof NewAnalysisModal>> = {}) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const defaultProps = { open: false, projectId: 1, onOpenChange: vi.fn(), onCreated: vi.fn() }
  return render(
    <QueryClientProvider client={qc}>
      <NewAnalysisModal {...defaultProps} {...props} />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('NewAnalysisModal', () => {
  // Pins that a closed modal mounts and settles without an update-depth loop
  // ("Maximum update depth exceeded").
  it('mounts closed without an infinite render loop', () => {
    const errorSpy = vi.spyOn(console, 'error').mockImplementation(() => {})
    expect(() => renderModal({ open: false })).not.toThrow()
    const maxDepth = errorSpy.mock.calls.some(args =>
      args.some(a => typeof a === 'string' && a.includes('Maximum update depth')),
    )
    expect(maxDepth).toBe(false)
    errorSpy.mockRestore()
  })

  it('shows the job picker when opened', async () => {
    renderModal({ open: true })
    await waitFor(() => {
      expect(screen.getByText('a.docx')).toBeInTheDocument()
      expect(screen.getByText('b.docx')).toBeInTheDocument()
    })
  })

  it('analyses only the jobs left ticked; Clear and Select all change the selection', async () => {
    const user = userEvent.setup()
    mockCreateAnalysis.mockResolvedValue({ id: 9 })
    renderModal({ open: true })
    await screen.findByText('b.docx')

    await user.click(screen.getByText('Clear'))
    expect(screen.getByRole('button', { name: /Run analysis/ })).toBeDisabled()
    await user.click(screen.getByText('Select all'))
    await user.click(screen.getByText('b.docx'))
    await user.click(screen.getByRole('button', { name: 'Run analysis (1)' }))

    await waitFor(() => expect(mockCreateAnalysis).toHaveBeenCalled())
    expect(mockCreateAnalysis.mock.calls[0][1]).toMatchObject({ job_ids: [1] })
  })
})
