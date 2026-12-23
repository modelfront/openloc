import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor } from '@testing-library/react'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import APIPage from './APIPage'
import { setPortalHost } from '../lib/portal-host'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listAPITokens = vi.fn()
const getMe = vi.fn()
const getAppConfig = vi.fn()
vi.mock('../api', () => ({
  getMe: () => getMe(),
  listAPITokens: () => listAPITokens(),
  createAPIToken: vi.fn(),
  revokeAPIToken: vi.fn(),
  getAppConfig: () => getAppConfig(),
}))

beforeEach(() => {
  vi.clearAllMocks()
  getAppConfig.mockResolvedValue({})
  getMe.mockResolvedValue({ role: 'linguist', tenant_kind: 'customer' })
  listAPITokens.mockResolvedValue([{
    id: 1, name: 'Claude Desktop', prefix: 'eltm_pat_abc123', capability: 'read', last_used_at: null,
    expires_at: '2027-01-01T00:00:00Z', revoked_at: null, created_at: '2026-08-01T00:00:00Z',
  }])
})

const renderPage = () => {
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  render(<MemoryRouter><QueryClientProvider client={qc}><APIPage /></QueryClientProvider></MemoryRouter>)
}

describe('APIPage', () => {
  // People come here for their keys, so the section opens without a click.
  it('shows the access keys section open, with the user keys listed', async () => {
    renderPage()
    expect(screen.getByRole('heading', { level: 1, name: 'API' })).toBeInTheDocument()
    expect(screen.getByRole('heading', { name: 'Your keys' })).toBeInTheDocument()
    expect(screen.getByTestId('api-tokens-section')).toBeInTheDocument()
    expect(await screen.findByText('Claude Desktop')).toBeInTheDocument()
    expect(screen.getByTestId('create-token-btn')).toBeInTheDocument()
  })

  // A vendor org's member creating a key for nothing is told first.
  it('says on top that a vendor org’s client switched MCP off', async () => {
    getMe.mockResolvedValue({ role: 'linguist', tenant_kind: 'vendor', vendor_ai_access: { mcp: false, assistant: true, edits: true } })
    renderPage()
    expect(await screen.findByTestId('vendor-ai-access-notice')).toHaveTextContent('access keys do not work')
    expect(screen.getByTestId('api-tokens-section')).toBeInTheDocument()
  })

  // The page links its docs: the developer site on its own host when there is one.
  it('links the developer docs in a new tab', async () => {
    getAppConfig.mockResolvedValue({ developer_url: 'https://developers.example.com' })
    renderPage()
    const link = screen.getByTestId('api-page-docs')
    expect(link).toHaveTextContent('Developer docs')
    expect(link).toHaveAttribute('target', '_blank')
    await waitFor(() => expect(link).toHaveAttribute('href', 'https://developers.example.com/'))
  })

  it('links the developer docs on the app without a developer host', () => {
    renderPage()
    expect(screen.getByTestId('api-page-docs')).toHaveAttribute('href', '/api-docs')
  })

  // A customer uses the portal only: their keys default to read and write,
  // with the portal API guide.
  it('fits the keys to a customer', async () => {
    getMe.mockResolvedValue({ role: 'customer', tenant_kind: 'customer' })
    renderPage()
    expect(await screen.findByTestId('api-tokens-portal-guide')).toHaveTextContent('How to use the portal API')
  })

  // On the Portal's own host an AI tool connects with a key too.
  it.each([
    [true, 'your own scripts and AI tools send translations'],
    [false, 'your own scripts send translations'],
  ])('says what a customer uses a key for (Portal host: %s)', async (portalHost, text) => {
    setPortalHost(portalHost)
    try {
      getMe.mockResolvedValue({ role: 'customer', tenant_kind: 'customer' })
      renderPage()
      await screen.findByTestId('api-tokens-portal-guide')
      expect(screen.getByTestId('api-tokens-section')).toHaveTextContent(text)
    } finally {
      setPortalHost(false)
    }
  })
})
