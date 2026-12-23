import { describe, it, expect, vi, beforeEach, afterEach } from 'vitest'
import { render, screen, within } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import { toast } from 'sonner'
import { ConnectAIToolsSection } from './ConnectAIToolsSection'
import { AttentionProvider } from '@/hooks/useAttention'
import { AI_APP_KEYS } from '@/lib/portal'
import { setPortalHost } from '@/lib/portal-host'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn() } }))

const getAppConfig = vi.fn()
const getMe = vi.fn()
vi.mock('@/api', () => ({
  getAppConfig: () => getAppConfig(),
  getMe: () => getMe(),
}))

const CONFIG = {
  app_url: 'https://app.example.com/',
  docs_url: 'https://docs.example.com',
  docs_host: false,
  developer_url: '',
  developer_host: false,
  playground: false,
  issues: false,
}

function renderSection() {
  const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
  return render(
    <QueryClientProvider client={client}>
      <MemoryRouter>
        <ConnectAIToolsSection />
      </MemoryRouter>
    </QueryClientProvider>,
  )
}

const tile = (id: string) => screen.getByTestId(`connect-tool-${id}`)

beforeEach(() => {
  vi.clearAllMocks()
  getAppConfig.mockResolvedValue(CONFIG)
  getMe.mockResolvedValue({ role: 'owner', tenant_kind: 'customer' })
})

describe('ConnectAIToolsSection', () => {
  it('shows a tile per AI tool, with More last', () => {
    renderSection()
    const group = screen.getByRole('group', { name: 'AI tools' })
    expect(within(group).getAllByRole('button').map(b => b.querySelector('.truncate')?.textContent))
      .toEqual(['Claude', 'Copilot', 'ChatGPT', 'More'])
  })

  // The page opens short: no AI tool chosen, no steps.
  it('starts with no AI tool chosen and no steps', () => {
    renderSection()
    for (const id of ['claude', 'copilot', 'chatgpt', 'more']) expect(tile(id)).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByTestId('mcp-server-url')).not.toBeInTheDocument()
    expect(screen.queryByRole('heading', { name: /^Connect / })).not.toBeInTheDocument()
  })

  it('shows the steps and address of the AI tool clicked, and hides them on a second click', async () => {
    renderSection()
    await userEvent.click(tile('claude'))
    expect(tile('claude')).toHaveAttribute('aria-pressed', 'true')
    const steps = screen.getByTestId('connect-claude')
    expect(within(steps).getByRole('heading', { name: 'Connect Claude' })).toBeInTheDocument()
    expect(await within(steps).findByDisplayValue('https://app.example.com/mcp')).toHaveAttribute('readonly')

    await userEvent.click(tile('claude'))
    expect(tile('claude')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByTestId('connect-claude')).not.toBeInTheDocument()
  })

  it('switches the steps to the AI tool clicked, one at a time', async () => {
    renderSection()
    await userEvent.click(tile('claude'))
    await userEvent.click(tile('chatgpt'))
    expect(tile('chatgpt')).toHaveAttribute('aria-pressed', 'true')
    expect(tile('claude')).toHaveAttribute('aria-pressed', 'false')
    expect(screen.queryByTestId('connect-claude')).not.toBeInTheDocument()
    expect(screen.getByTestId('connect-chatgpt')).toBeInTheDocument()
  })

  // The steps are numbered, and step 1 holds the address the others refer to.
  it('numbers the steps: copy the address, the AI tool steps, approve', async () => {
    renderSection()
    await userEvent.click(tile('claude'))
    const items = within(screen.getByTestId('connect-claude')).getAllByRole('listitem')
    expect(items).toHaveLength(3)
    expect(items[0]).toHaveTextContent('Copy the MCP server address')
    expect(items[1]).toHaveTextContent(/paste the address/i)
    expect(items[2]).toHaveTextContent('Approve the request in OpenLoc')
  })

  // Copying is the main action, so it is a labelled button, not a bare icon.
  it('copies the address with a labelled Copy button', async () => {
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    renderSection()
    await user.click(tile('claude'))
    await screen.findByDisplayValue('https://app.example.com/mcp')
    // The word shows on the button: an icon-only button has the same name but no text.
    expect(screen.getByTestId('copy-mcp-url')).toHaveTextContent('Copy')
    await user.click(screen.getByRole('button', { name: 'Copy' }))
    expect(writeText).toHaveBeenCalledWith('https://app.example.com/mcp')
    expect(toast.success).toHaveBeenCalledWith('Address copied')
  })

  it('names Copilot by its short name and gives the Copilot Studio steps', async () => {
    renderSection()
    await userEvent.click(tile('copilot'))
    expect(screen.getByTestId('connect-tool-steps')).toHaveTextContent(/^In Copilot Studio, open your agent/)
  })

  it("names ChatGPT's own controls in bold", async () => {
    renderSection()
    await userEvent.click(tile('chatgpt'))
    const steps = screen.getByTestId('connect-tool-steps')
    expect(steps).toHaveTextContent(/^Open ChatGPT plugins, click Add, then Add custom MCP server\./)
    expect(steps.querySelectorAll('b')[0]).toHaveTextContent(/^Add$/)
    expect(steps.querySelectorAll('b')[1]).toHaveTextContent(/^Add custom MCP server$/)
  })

  it('opens each named AI tool where a custom connector is added, in a new tab; More has no link', async () => {
    renderSection()
    const cases = [
      ['claude', /open claude connectors/i, 'https://claude.ai/customize/connectors?modal=add-custom-connector'],
      ['copilot', /open copilot studio/i, 'https://copilotstudio.microsoft.com'],
      ['chatgpt', /open chatgpt plugins/i, 'https://chatgpt.com/plugins'],
    ] as const
    for (const [id, name, href] of cases) {
      await userEvent.click(tile(id))
      const link = within(screen.getByTestId(`connect-${id}`)).getByRole('link', { name })
      expect(link).toHaveAttribute('href', href)
      expect(link).toHaveAttribute('target', '_blank')
      expect(link).toHaveAttribute('rel', expect.stringContaining('noopener'))
    }
    await userEvent.click(tile('more'))
    const more = screen.getByTestId('connect-more')
    expect(within(more).getByRole('heading', { name: 'Connect another AI tool' })).toBeInTheDocument()
    expect(more).toHaveTextContent(/Most AI tools that support MCP can connect/)
    expect(within(more).queryByRole('link')).not.toBeInTheDocument()
  })

  // With a docs host the guide lives there; the link must not point at /docs
  // on the app, which only redirects.
  it('links the docs on the docs site and the API page', async () => {
    renderSection()
    expect(await screen.findByRole('link', { name: 'Read the docs' })).toHaveAttribute('href', 'https://docs.example.com/guides/mcp')
    expect(screen.getByRole('link', { name: 'Connect via API' })).toHaveAttribute('href', '/api')
  })

  it('falls back to this address before the config loads', async () => {
    getAppConfig.mockReturnValue(new Promise(() => {}))
    renderSection()
    await userEvent.click(tile('more'))
    expect(screen.getByDisplayValue(`${window.location.origin}/mcp`)).toBeInTheDocument()
  })

  // The portal's AI tab links here with ?attention= naming one AI tool (or
  // the address any other tool pastes): that tool's steps open, even when the
  // page shows up after the link has arrived.
  it.each([
    [AI_APP_KEYS.chatgpt, 'chatgpt'],
    [AI_APP_KEYS.claude, 'claude'],
    [AI_APP_KEYS.copilot, 'copilot'],
    [AI_APP_KEYS.other, 'more'],
  ])('opens the steps a link points at (%s)', async (key, id) => {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } })
    // The page waits for sign-in while the link's ?attention= is read and
    // dropped from the address, as on a real page load.
    const ui = (shown: boolean) => (
      <QueryClientProvider client={client}>
        <MemoryRouter initialEntries={[`/mcp-settings?attention=${key}`]}>
          <AttentionProvider>{shown && <ConnectAIToolsSection />}</AttentionProvider>
        </MemoryRouter>
      </QueryClientProvider>
    )
    const { rerender } = render(ui(false))
    await new Promise(r => setTimeout(r, 20))
    rerender(ui(true))
    expect(await screen.findByTestId(`connect-${id}`)).toBeInTheDocument()
    expect(tile(id)).toHaveAttribute('aria-pressed', 'true')
    expect(await screen.findByDisplayValue('https://app.example.com/mcp')).toBeInTheDocument()
  })
})

// The approval page is on the app's host, where a customer has no
// organization, so the Portal's own host shows the way with an access key.
describe("ConnectAIToolsSection on the Portal's own host", () => {
  beforeEach(() => setPortalHost(true, 'https://portal.example.com'))
  afterEach(() => setPortalHost(false))

  it.each(['claude', 'copilot', 'chatgpt', 'more'])('starts the %s steps with an access key and never says to sign in or approve', async id => {
    renderSection()
    await userEvent.click(tile(id))
    const card = screen.getByTestId(`connect-${id}`)
    const items = await within(card).findAllByRole('listitem')
    expect(items[0]).toHaveTextContent('Create an access key on the API')
    expect(within(items[0]).getByRole('link')).toHaveAttribute('href', '/api')
    expect(within(items[0]).getByRole('link')).toHaveAttribute('target', '_blank')
    expect(card).not.toHaveTextContent(/OAuth|Approve/)
  })

  it.each([
    ['claude', 'claude mcp add --transport http --scope user openloc https://app.example.com/mcp --header "Authorization: Bearer <your access key>"'],
    ['chatgpt', 'export OPENLOC_KEY="<your access key>"\ncodex mcp add openloc --url https://app.example.com/mcp --bearer-token-env-var OPENLOC_KEY'],
  ])("gives the %s command with the app's address, and copies it", async (id, command) => {
    const user = userEvent.setup()
    const writeText = vi.spyOn(navigator.clipboard, 'writeText').mockResolvedValue()
    renderSection()
    await user.click(tile(id))
    expect((await screen.findByTestId('connect-command')).textContent).toBe(command)
    await user.click(screen.getByRole('button', { name: 'Copy command' }))
    expect(writeText).toHaveBeenCalledWith(command)
  })

  it.each([
    ['copilot', /Choose API key, then Header, and enter Authorization/],
    ['more', /Authorization: Bearer <your access key>/],
  ])("gives %s the app's address and says where the key goes", async (id, where) => {
    renderSection()
    await userEvent.click(tile(id))
    expect(await screen.findByTestId('mcp-server-url')).toHaveValue('https://app.example.com/mcp')
    expect(screen.getByTestId('connect-tool-steps')).toHaveTextContent(where)
  })

  // Those pages connect by sign-in; Copilot Studio takes a key.
  it('opens only a tool page that takes a key', async () => {
    renderSection()
    for (const id of ['claude', 'chatgpt']) {
      await userEvent.click(tile(id))
      expect(within(screen.getByTestId(`connect-${id}`)).queryByRole('link', { name: /^Open / })).not.toBeInTheDocument()
    }
    await userEvent.click(tile('copilot'))
    expect(screen.getByRole('link', { name: /open copilot studio/i })).toBeInTheDocument()
    expect(screen.queryByText(/cannot sign in\?/)).not.toBeInTheDocument()
  })

  // This address has no MCP server, so it is never offered as one.
  it("shows no address while the app's is unknown", async () => {
    getAppConfig.mockRejectedValue(new Error('server unavailable'))
    renderSection()
    await userEvent.click(tile('more'))
    expect(await screen.findByText(/Couldn't load the server address/)).toBeInTheDocument()
    expect(screen.queryByTestId('mcp-server-url')).not.toBeInTheDocument()
    getAppConfig.mockResolvedValue(CONFIG)
    await userEvent.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await screen.findByTestId('mcp-server-url')).toHaveValue('https://app.example.com/mcp')
  })
})
