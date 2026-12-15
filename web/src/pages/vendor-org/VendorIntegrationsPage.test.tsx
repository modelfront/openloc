import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AIVendorStatus } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listAIVendors: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(),
    listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(),
  }
})

import { getAppStoreCatalog, getMe, listAIVendors, listConnections, listConnectors, listMTEngineCatalog, listPreinstalledIntegrations } from '@/api'
import VendorIntegrationsPage from './VendorIntegrationsPage'

const CLAUDE: AIVendorStatus = {
  provider: 'claude', display_name: 'Claude', settings: [], connected: true, models: [],
  connections: [{ id: 8, provider: 'claude', name: 'Claude', base_url: '', token_count: 1, created_at: '', deployments: [], models: [] }],
  tokens: [{ id: 2, name: 'chat-key', key_last4: 'c3d4', connection_id: 8, purpose: 'assistant', has_license_key: false, created_at: '' }],
}

const ALL_ON = { mcp: true, assistant: true, edits: true }
const vendorMe = (role: string, vendor_ai_access = ALL_ON) =>
  ({ role, tenant_kind: 'vendor', vendor_ai_access }) as unknown as Awaited<ReturnType<typeof getMe>>

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<MemoryRouter><QueryClientProvider client={qc}><VendorIntegrationsPage /></QueryClientProvider></MemoryRouter>)
}

const row = (id: string) => screen.getAllByTestId('integration-row').find(r => r.dataset.integration === id)!

// The server refuses a vendor org these, as it does.
const refused = () => Promise.reject(Object.assign(new Error('Forbidden'), { status: 403 }))

beforeEach(() => {
  vi.clearAllMocks()
  vi.mocked(getMe).mockResolvedValue(vendorMe('admin'))
  vi.mocked(listAIVendors).mockResolvedValue([CLAUDE])
  vi.mocked(listConnectors).mockImplementation(refused)
  vi.mocked(listConnections).mockImplementation(refused)
  vi.mocked(listMTEngineCatalog).mockImplementation(refused)
  vi.mocked(getAppStoreCatalog).mockImplementation(refused)
})

// A vendor org's Integrations is the client's list, holding its four
// Assistant integrations only, each opening its own page.
describe('VendorIntegrationsPage', () => {
  it('lists the Assistant integrations only, with logos and assistant keys counted', async () => {
    renderPage()
    expect(screen.getByRole('heading', { level: 1, name: 'Integrations' })).toBeInTheDocument()
    await within(await screen.findByTestId('integrations-list')).findByText('1 key')
    expect(screen.getAllByTestId('integration-row').map(r => r.dataset.integration))
      .toEqual(['openai-assistant', 'claude-assistant', 'azure-assistant', 'gemini-assistant', 'langdock-assistant'])
    expect(within(row('openai-assistant')).getByTestId('integration-status')).toHaveTextContent('No keys')
    expect(row('claude-assistant').querySelector('img')).toHaveAttribute('src', '/api/ai/extensions/claude/icon')
  })

  // As in a client org: a row is a link to the integration's own page.
  it('opens each row on its own page', async () => {
    renderPage()
    await screen.findByText('1 key')
    expect(within(row('claude-assistant')).getByRole('link', { name: /Claude · Assistant/ }))
      .toHaveAttribute('href', '/integrations/claude-assistant')
    expect(screen.queryByTestId('integration-manage-keys')).not.toBeInTheDocument()
  })

  // The server refuses a vendor org these: the page shows its rows, not an
  // error, because it never asks for them.
  it('asks only for the AI providers: no connectors, connections, MT catalogue or store', async () => {
    renderPage()
    await screen.findByText('1 key')
    expect(screen.getAllByTestId('integration-row')).toHaveLength(5)
    expect(screen.queryByText(/Couldn't load/)).not.toBeInTheDocument()
    expect(listConnectors).not.toHaveBeenCalled()
    expect(listConnections).not.toHaveBeenCalled()
    expect(listMTEngineCatalog).not.toHaveBeenCalled()
    expect(getAppStoreCatalog).not.toHaveBeenCalled()
    expect(listPreinstalledIntegrations).not.toHaveBeenCalled()
  })

  // Nothing here can be added from a store or a zip.
  it('has no filter bar, store notice or New integration', async () => {
    renderPage()
    await screen.findByText('1 key')
    expect(screen.queryByTestId('integration-filter-bar')).not.toBeInTheDocument()
    expect(screen.queryByTestId('store-not-connected')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-new')).not.toBeInTheDocument()
  })

  // So nobody adds keys the assistant cannot use.
  it('says on top when the client switched the assistant off', async () => {
    vi.mocked(getMe).mockResolvedValue(vendorMe('admin', { ...ALL_ON, assistant: false }))
    renderPage()
    expect(await screen.findByTestId('vendor-ai-access-notice')).toHaveTextContent('The AI assistant is off')
    expect(await screen.findByTestId('integrations-list')).toBeInTheDocument()
  })

  it('shows no notice while every switch is on', async () => {
    renderPage()
    await screen.findByText('1 key')
    expect(screen.queryByTestId('vendor-ai-access-notice')).not.toBeInTheDocument()
  })
})
