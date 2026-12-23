import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import MCPSettingsPage from './MCPSettingsPage'
import { setPortalHost } from '../lib/portal-host'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))

const listAIVendors = vi.fn()
const listAPITokens = vi.fn()
const getMe = vi.fn()
vi.mock('../api', () => ({
  getMe: () => getMe(),
  listAIVendors: () => listAIVendors(),
  listAPITokens: () => listAPITokens(),
  listOAuthConnections: () => Promise.resolve([]),
  revokeOAuthConnection: vi.fn(),
  getAppConfig: () => Promise.resolve({ app_url: 'https://app.example.com', docs_url: '', docs_host: false, developer_url: '', developer_host: false, playground: false, issues: false }),
}))

function renderPage() {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(<MemoryRouter><QueryClientProvider client={qc}><MCPSettingsPage /></QueryClientProvider></MemoryRouter>)
}

beforeEach(() => {
  vi.clearAllMocks()
  getMe.mockResolvedValue({ role: 'owner', tenant_kind: 'customer' })
  listAIVendors.mockResolvedValue([])
})

const ALL_ON = { mcp: true, assistant: true, edits: true }
const vendorMe = (role: string, vendor_ai_access = ALL_ON) => ({ role, tenant_kind: 'vendor', vendor_ai_access })

// The page is per user, so it holds only the AI tools and Connections: the
// org's provider keys live on Integrations, personal access keys on Access keys.
describe('MCPSettingsPage', () => {
  it('shows the AI tools, then Connections open, and nothing else', async () => {
    renderPage()
    expect(screen.getByRole('heading', { level: 1, name: 'MCP settings' })).toBeInTheDocument()
    expect(screen.getByText('Connect to use OpenLoc from your AI tools. The AI tool signs in as you: no key to copy or keep secret.')).toBeInTheDocument()
    const tools = screen.getByTestId('connect-ai-tools-section')
    const connected = screen.getByTestId('connected-apps')
    // The AI tools sit under the header with no section of their own.
    expect(screen.queryByRole('button', { name: /^Connect\b/ })).not.toBeInTheDocument()
    expect(within(tools).getByRole('group', { name: 'AI tools' })).toBeInTheDocument()
    expect(within(connected).getByRole('button', { name: /^Connections\b/ })).toBeInTheDocument()
    expect(tools.compareDocumentPosition(connected) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(await within(connected).findByTestId('connected-apps-empty')).toHaveTextContent('No AI tools connected yet')
    expect(screen.queryByTestId('ai-connection-panel')).not.toBeInTheDocument()
    expect(screen.queryByTestId('api-tokens-section')).not.toBeInTheDocument()
    expect(listAIVendors).not.toHaveBeenCalled()
    expect(listAPITokens).not.toHaveBeenCalled()
  })
})

// A vendor org's assistant keys are on its Integrations page, not here.
describe('MCPSettingsPage in a vendor org', () => {
  it.each(['admin', 'linguist'])('shows a vendor %s no keys, and does not ask for them', async role => {
    getMe.mockResolvedValue(vendorMe(role))
    renderPage()
    await screen.findByTestId('connected-apps-empty')
    expect(screen.getByTestId('connect-ai-tools-section')).toBeInTheDocument()
    expect(screen.queryByTestId('vendor-assistant-keys-section')).not.toBeInTheDocument()
    expect(listAIVendors).not.toHaveBeenCalled()
  })

  // What the client switched off is said at the top, so nobody sets up tools
  // that cannot work; the sections stay.
  it('says on top what the client switched off', async () => {
    getMe.mockResolvedValue(vendorMe('linguist', { ...ALL_ON, mcp: false }))
    renderPage()
    expect(await screen.findByTestId('vendor-ai-access-notice')).toHaveTextContent('AI tools over MCP are off')
    expect(screen.getByTestId('connect-ai-tools-section')).toBeInTheDocument()
  })
})

describe("MCPSettingsPage on the Portal's own host", () => {
  it('speaks of an access key, not of signing in from the AI tool', async () => {
    setPortalHost(true, 'https://portal.example.com')
    try {
      getMe.mockResolvedValue({ role: 'customer', tenant_kind: 'customer' })
      renderPage()
      expect(screen.getByText('Connect to use OpenLoc from your AI tools, with an access key. The AI tool acts as you.')).toBeInTheDocument()
      const empty = await screen.findByTestId('connected-apps-empty')
      expect(empty).toHaveTextContent('The access keys you gave to AI tools are on the API page.')
      expect(empty).not.toHaveTextContent('approve')
    } finally {
      setPortalHost(false)
    }
  })
})
