import { describe, it, expect, vi, beforeEach } from 'vitest'
import { render, screen, waitFor, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { ConnectedAppsList, aiToolIcon } from './ConnectedAppsList'
import { queryKeys } from '@/lib/query-keys'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const listOAuthConnections = vi.fn()
const revokeOAuthConnection = vi.fn()
vi.mock('../../api', () => ({
  listOAuthConnections: (...a: unknown[]) => listOAuthConnections(...a),
  revokeOAuthConnection: (...a: unknown[]) => revokeOAuthConnection(...a),
}))

function renderSection() {
  // No refetch on focus by default, as in the app (lib/query-client.ts).
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false, refetchOnWindowFocus: false } } })
  const view = render(
    <QueryClientProvider client={qc}>
      <ConnectedAppsList />
    </QueryClientProvider>,
  )
  return { ...view, qc }
}

beforeEach(() => {
  vi.clearAllMocks()
})

describe('ConnectedAppsList', () => {
  it('with no apps, says the list is empty', async () => {
    listOAuthConnections.mockResolvedValueOnce([])
    renderSection()

    expect(await screen.findByTestId('connected-apps-empty')).toHaveTextContent('No AI tools connected yet')
  })

  it('a failed load shows the error with a Retry, not "No AI tools connected"', async () => {
    const user = userEvent.setup()
    listOAuthConnections.mockRejectedValueOnce(new Error('server unavailable'))
    renderSection()

    expect(await screen.findByRole('alert')).toHaveTextContent("Couldn't load the connected AI tools: server unavailable")
    expect(screen.queryByTestId('connected-apps-empty')).not.toBeInTheDocument()

    listOAuthConnections.mockResolvedValueOnce([
      { family_id: 'fam-1', client_name: 'Claude', scope: 'read', created_at: '2026-10-01T10:00:00Z', last_used_at: null },
    ])
    await user.click(screen.getByRole('button', { name: 'Retry' }))

    expect(await screen.findByTestId('connected-app-row')).toHaveTextContent('Claude')
    expect(screen.queryByRole('alert')).not.toBeInTheDocument()
  })

  // Each row says what the AI tool may do, and Disconnect asks before it acts.
  it('shows the access level per AI tool, and Disconnect asks to confirm', async () => {
    const user = userEvent.setup()
    listOAuthConnections.mockResolvedValueOnce([
      { family_id: 'fam-1', client_name: 'Claude', scope: 'write', created_at: '2026-10-01T10:00:00Z', last_used_at: null },
      { family_id: 'fam-2', client_name: 'ChatGPT', scope: 'read', created_at: '2026-10-02T10:00:00Z', last_used_at: null },
    ])
    renderSection()

    const [claude, chatgpt] = await screen.findAllByTestId('connected-app-row')
    expect(claude).toHaveTextContent('Read and write')
    expect(chatgpt).toHaveTextContent('Read only')
    const disconnect = within(chatgpt).getByRole('button', { name: 'Disconnect ChatGPT' })
    // The trash button, as on the API page's access keys: an icon, no label.
    expect(disconnect).toHaveTextContent('')
    expect(disconnect.querySelector('svg.lucide-trash-2')).not.toBeNull()
    await user.click(disconnect)
    expect(await screen.findByRole('alertdialog', { name: 'Disconnect ChatGPT?' })).toBeInTheDocument()
  })

  it('shows an AI tool connected in another window once the person is back', async () => {
    listOAuthConnections.mockResolvedValueOnce([])
    renderSection()
    expect(await screen.findByTestId('connected-apps-empty')).toBeInTheDocument()
    listOAuthConnections.mockResolvedValueOnce([
      { family_id: 'fam-1', client_name: 'Claude', scope: 'read', created_at: '2026-10-01T10:00:00Z', last_used_at: null },
    ])
    window.dispatchEvent(new Event('focus'))
    expect(await screen.findByTestId('connected-app-row')).toHaveTextContent('Claude')
  })

  // Get started's Connect MCP step reads the same connections.
  it('Disconnect makes the Get started status stale', async () => {
    const user = userEvent.setup()
    revokeOAuthConnection.mockResolvedValue(undefined)
    listOAuthConnections.mockResolvedValue([
      { family_id: 'fam-1', client_name: 'Claude', scope: 'read', created_at: '2026-10-01T10:00:00Z', last_used_at: null },
    ])
    const { qc } = renderSection()
    qc.setQueryData(queryKeys.getStarted, { steps: [] })
    await user.click(await screen.findByRole('button', { name: 'Disconnect Claude' }))
    await user.click(await screen.findByRole('button', { name: 'Disconnect' }))
    await waitFor(() => expect(qc.getQueryState(queryKeys.getStarted)?.isInvalidated).toBe(true))
    expect(revokeOAuthConnection).toHaveBeenCalledWith('fam-1')
  })

  // The row shows the AI tool's badge: Copilot's mark, here.
  it('shows the badge of the AI tool in its row', async () => {
    listOAuthConnections.mockResolvedValueOnce([
      { family_id: 'fam-3', client_name: 'Microsoft Copilot Studio', scope: 'read', created_at: '2026-10-03T10:00:00Z', last_used_at: null },
    ])
    renderSection()
    const row = await screen.findByTestId('connected-app-row')
    expect(row.querySelector('[aria-hidden="true"] radialGradient')).not.toBeNull()
  })
})

// A connected AI tool gets the same badge as its tile on MCP settings.
describe('aiToolIcon', () => {
  it.each([
    ['Claude', 'claude'],
    ['Claude Desktop', 'claude'],
    ['ChatGPT', 'openai'],
    ['Microsoft Copilot Studio', 'copilot'],
    // Any other name, which the AI tool picks itself, gets the generic MCP
    // badge: never another provider's mark or an extension's icon.
    ['Cursor', 'mcp'],
    ['Google', 'mcp'],
    ['mock', 'mcp'],
    ['ext:acme-qe', 'mcp'],
  ])('%s → %s', (name, icon) => {
    expect(aiToolIcon(name)).toBe(icon)
  })
})
