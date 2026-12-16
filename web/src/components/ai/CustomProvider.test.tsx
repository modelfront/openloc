import { describe, it, expect, vi, beforeEach } from 'vitest'
import { cleanup, render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AIVendorStatus } from '../../api'
import { ApiError } from '../../api/request'
import { ProviderKeysPanel } from './ProviderKeysPanel'

const toastSuccess = vi.fn()
vi.mock('sonner', () => ({ toast: { success: (...a: unknown[]) => toastSuccess(...a), error: vi.fn(), info: vi.fn() } }))

const uploadExtension = vi.fn()
vi.mock('../../api', () => ({
  // No Store Terms to accept here (ConnectionKeys.test.tsx covers them).
  getStoreTermsStatus: vi.fn(), storeTermsPending: () => false,
  uploadExtension: (file: File) => uploadExtension(file),
  createAIConnection: vi.fn(), updateAIConnection: vi.fn(),
  createVendorToken: vi.fn(), deleteVendorToken: vi.fn(),
  listEnginesUsingKey: vi.fn(), listKeylessEngines: vi.fn(), attachKeyToEngines: vi.fn(),
  listAIKeyUsage: () => Promise.resolve([]),
}))

const MOCK_QE = {
  id: 'mockqe', name: 'Mock QE', version: '1.0.0', provider: 'ext:mockqe', capabilities: ['qe', 'ape'],
  settings: [{ key: 'token', label: 'API token', secret: true }, { key: 'base_url', label: 'Endpoint' }],
  allowed_hosts: ['api.example.com', '{settings.base_url}'], tier: 'verified',
  created_at: '2026-10-01T00:00:00Z', updated_at: '2026-10-01T00:00:00Z',
}
const MOCK_QE_VENDOR = {
  provider: 'ext:mockqe', display_name: 'Mock QE', settings: [], connected: false, tokens: [], connections: [], models: [],
  extension: {
    id: 'mockqe', version: '1.0.0', capabilities: ['qe', 'ape'],
    settings: MOCK_QE.settings, allowed_hosts: MOCK_QE.allowed_hosts, tier: 'verified',
  },
} as AIVendorStatus

function renderPanel(canWrite: boolean, vendor: AIVendorStatus = MOCK_QE_VENDOR) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  const invalidate = vi.spyOn(qc, 'invalidateQueries')
  render(
    <QueryClientProvider client={qc}>
      <ProviderKeysPanel provider={vendor.provider} purpose="engine" vendor={vendor}
        installed={new Set(['ext:mockqe'])} canWrite={canWrite} />
    </QueryClientProvider>,
  )
  return { invalidate, user: userEvent.setup() }
}

const zip = () => new File(['PK'], 'mockqe.zip', { type: 'application/zip' })
const invalidatedKeys = (invalidate: { mock: { calls: unknown[][] } }) =>
  invalidate.mock.calls.map(c => (c[0] as { queryKey?: unknown } | undefined)?.queryKey)

beforeEach(() => vi.clearAllMocks())

describe('custom provider details', () => {
  it('shows the version and where it sends data, read-only without write access', () => {
    renderPanel(false)
    const details = screen.getByTestId('ai-custom-provider-details')
    expect(details).toHaveTextContent('Version 1.0.0')
    // The template host is put in words, never shown raw.
    expect(within(details).getByText('Sends data to: api.example.com, the endpoint set on its key')).toBeInTheDocument()
    expect(screen.queryByTestId('ai-custom-provider-replace')).not.toBeInTheDocument()
    expect(screen.queryByTestId('ai-custom-provider-replace-file')).not.toBeInTheDocument()
    expect(screen.queryByTestId('ai-custom-provider-replace-risk')).not.toBeInTheDocument()
  })

  // Remove lives on the integration's page, and adding one is the Custom
  // integration dialog, so the panel offers neither.
  it('offers Replace to an owner or admin, and no Remove or Add', () => {
    renderPanel(true)
    expect(screen.getByTestId('ai-custom-provider-replace')).toHaveTextContent('Replace')
    expect(screen.queryByTestId('ai-custom-provider-remove')).not.toBeInTheDocument()
    expect(screen.queryByTestId('ai-custom-provider-add')).not.toBeInTheDocument()
  })

  it('says next to Replace that the upload is at your own risk, only for an uploaded one', () => {
    renderPanel(true)
    expect(screen.queryByTestId('ai-custom-provider-replace-risk')).not.toBeInTheDocument()
    cleanup()
    renderPanel(true, { ...MOCK_QE_VENDOR, extension: { ...MOCK_QE_VENDOR.extension!, tier: 'sideloaded' } })
    const note = within(screen.getByTestId('ai-custom-provider-details')).getByTestId('ai-custom-provider-replace-risk')
    expect(note).toHaveTextContent('At your own risk')
    expect(note).toHaveTextContent('ModelFront is not responsible for it.')
  })

  it('has no details block on a catalogued provider', () => {
    renderPanel(true, { provider: 'openai', display_name: 'OpenAI', settings: [], connected: false, tokens: [], connections: [], models: [] })
    expect(screen.queryByTestId('ai-custom-provider-details')).not.toBeInTheDocument()
  })

  it('replaces a custom provider with a new version', async () => {
    uploadExtension.mockResolvedValue({ ...MOCK_QE, version: '1.1.0' })
    const { invalidate, user } = renderPanel(true)
    const file = zip()
    await user.upload(screen.getByTestId('ai-custom-provider-replace-file'), file)

    await waitFor(() => expect(uploadExtension).toHaveBeenCalledWith(file))
    await waitFor(() => expect(toastSuccess).toHaveBeenCalledWith('Mock QE updated to 1.1.0'))
    expect(invalidatedKeys(invalidate)).toContainEqual(['ai-vendors'])
  })

  it('shows why the server refused a replacement zip', async () => {
    uploadExtension.mockRejectedValue(new ApiError(400, 'manifest.json: capabilities must include qe or ape.', {
      error: { code: 'Bad Request', message: 'manifest.json: capabilities must include qe or ape.', field: 'file' },
    }))
    const { user } = renderPanel(true)
    await user.upload(screen.getByTestId('ai-custom-provider-replace-file'), zip())
    expect(await screen.findByTestId('ai-custom-provider-replace-error'))
      .toHaveTextContent('manifest.json: capabilities must include qe or ape.')
    expect(toastSuccess).not.toHaveBeenCalled()
  })
})
