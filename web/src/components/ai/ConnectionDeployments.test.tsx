import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AIVendorStatus } from '../../api'
import { ProviderKeysPanel } from './ProviderKeysPanel'
import { ApiError } from '@/api/request'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const updateAIConnection = vi.fn()
vi.mock('../../api', () => ({
  // No Store Terms to accept here (ConnectionKeys.test.tsx covers them).
  getStoreTermsStatus: vi.fn(), storeTermsPending: () => false,
  createAIConnection: vi.fn(),
  updateAIConnection: (...args: unknown[]) => updateAIConnection(...args),
  uploadExtension: vi.fn(), deleteExtension: vi.fn(),
  createVendorToken: vi.fn(), deleteVendorToken: vi.fn(),
  listEnginesUsingKey: vi.fn(), listKeylessEngines: vi.fn(), attachKeyToEngines: vi.fn(),
  listAIKeyUsage: () => Promise.resolve([]),
}))

const AZURE_CONNECTION = {
  id: 7, provider: 'azure', name: 'Microsoft Azure', base_url: 'https://acme.openai.azure.com/openai',
  token_count: 1, created_at: '2026-01-01',
  deployments: [{ name: 'prod-gpt5', base_model: 'gpt-5' }],
  models: [{ id: 'prod-gpt5', label: 'prod-gpt5 (gpt-5)', params: [] }],
}
const azure = (connections: unknown[]) => ({
  provider: 'azure', display_name: 'Microsoft Azure',
  settings: [{ key: 'token', label: 'API key', secret: true }, { key: 'base_url', label: 'Endpoint' }], connected: connections.length > 0, models: [], connections,
  tokens: connections.length ? [{ id: 11, connection_id: 7, name: 'Default', key_last4: 'a1b2', purpose: 'engine', has_license_key: false, created_at: '2026-01-01' }] : [],
}) as AIVendorStatus

function renderPanel(vendor: AIVendorStatus) {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  return render(
    <QueryClientProvider client={qc}>
      <ProviderKeysPanel provider="azure" purpose="engine" vendor={vendor} installed={new Set()} canWrite />
    </QueryClientProvider>,
  )
}

beforeEach(() => {
  vi.clearAllMocks()
  updateAIConnection.mockResolvedValue(AZURE_CONNECTION)
})

describe('Azure connection panel', () => {
  // Azure has no public default, so a key and its deployments wait for the
  // endpoint they belong to.
  it('asks for the endpoint before a key or a deployment', async () => {
    renderPanel(azure([]))

    expect(screen.getByTestId('ai-token-add')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.getByTestId('ai-deployment-add')).toHaveAttribute('aria-disabled', 'true')
    expect(within(screen.getByTestId('ai-connection-endpoint')).getByTestId('ai-connection-base-url')).toHaveValue('')

    await userEvent.hover(screen.getByTestId('ai-token-add'))
    expect(await screen.findByText('Save the endpoint below first.')).toBeInTheDocument()
  })

  it.each([['without an endpoint', []], ['with one', [AZURE_CONNECTION]]])(
    'puts the keys first, then the deployments, and the endpoint last (%s)', (_, connections) => {
      renderPanel(azure(connections))
      const after = (a: HTMLElement, b: HTMLElement) => Boolean(a.compareDocumentPosition(b) & Node.DOCUMENT_POSITION_FOLLOWING)
      const keys = screen.getByTestId('ai-tokens')
      const deployments = screen.getByTestId('ai-deployments')
      const endpoint = screen.getByTestId('ai-connection-endpoint')
      expect(after(keys, deployments)).toBe(true)
      expect(after(deployments, endpoint)).toBe(true)
      expect(endpoint).toContainElement(screen.getByTestId('ai-connection-form'))
    })

  it('adds a deployment by saving the whole list', async () => {
    renderPanel(azure([AZURE_CONNECTION]))
    // With the endpoint saved, a key can be added.
    expect(screen.getByTestId('ai-token-add')).not.toHaveAttribute('aria-disabled')
    expect(screen.getByTestId('ai-deployment-row-prod-gpt5')).toHaveTextContent('prod-gpt5runs gpt-5')

    await userEvent.click(screen.getByTestId('ai-deployment-add'))
    await userEvent.type(screen.getByTestId('ai-deployment-name'), 'cheap-4o')
    await userEvent.type(screen.getByTestId('ai-deployment-base-model'), 'GPT-4o-mini')
    await userEvent.click(screen.getByTestId('ai-deployment-save'))

    await waitFor(() => expect(updateAIConnection).toHaveBeenCalledWith('azure', 7, {
      deployments: [{ name: 'prod-gpt5', base_model: 'gpt-5' }, { name: 'cheap-4o', base_model: 'gpt-4o-mini' }],
    }))
  })

  it('refuses a name already listed before asking the server', async () => {
    renderPanel(azure([AZURE_CONNECTION]))
    await userEvent.click(screen.getByTestId('ai-deployment-add'))
    await userEvent.type(screen.getByTestId('ai-deployment-name'), 'prod-gpt5')
    await userEvent.type(screen.getByTestId('ai-deployment-base-model'), 'gpt-5')

    expect(await screen.findByText('This deployment is already listed.')).toBeInTheDocument()
    expect(screen.getByTestId('ai-deployment-save')).toHaveAttribute('aria-disabled', 'true')
    expect(updateAIConnection).not.toHaveBeenCalled()
  })

  // The server keeps a deployment an engine runs; the panel says why it stayed.
  it('removes a deployment, and shows why when the server refuses', async () => {
    updateAIConnection.mockRejectedValueOnce(new ApiError(409, 'Deployment "prod-gpt5" is used by an AI engine. Change the engine\'s model first.', {
      error: { field: 'deployments' },
    }))
    renderPanel(azure([AZURE_CONNECTION]))
    await userEvent.click(screen.getByRole('button', { name: 'Remove deployment prod-gpt5' }))

    expect(updateAIConnection).toHaveBeenCalledWith('azure', 7, { deployments: [] })
    expect(await screen.findByTestId('ai-deployment-error')).toHaveTextContent('is used by an AI engine')
  })
})
