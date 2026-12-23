import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { render, screen, cleanup, within, waitFor } from '@testing-library/react'
import userEvent from '@testing-library/user-event'
import { MemoryRouter, Route, Routes, useLocation } from 'react-router-dom'
import { QueryClient, QueryClientProvider } from '@tanstack/react-query'
import type { AIVendorStatus, AppStoreCatalog, Connection, Extension, MTEngineCatalogEntry, StoreApp } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(), listAIVendors: vi.fn(),
    listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(), installStoreApp: vi.fn(), deleteExtension: vi.fn(),
    createAIConnection: vi.fn(), updateAIConnection: vi.fn(), uploadExtension: vi.fn(),
    createVendorToken: vi.fn(), deleteVendorToken: vi.fn(), updateExtensionDetails: vi.fn(),
    listEnginesUsingKey: vi.fn(), listKeylessEngines: vi.fn(), attachKeyToEngines: vi.fn(),
  }
})

vi.mock('@/api/trial-ai-credit', async importOriginal => ({ ...(await importOriginal<object>()), getTrialAICredit: vi.fn(async () => ({ offered: false, assistant: { offered: false, limit_cents: 0, on: false, spent_cents: 0 }, translation: { offered: false, limit_cents: 0, on: false, spent_cents: 0 } })) }))

import { getTrialAICredit } from '@/api/trial-ai-credit'
import {
  deleteExtension, getAppStoreCatalog, getMe, installStoreApp, listAIVendors, listConnections, listConnectors,
  listMTEngineCatalog, listPreinstalledIntegrations, updateExtensionDetails,
} from '@/api'
import { toast } from 'sonner'
import IntegrationPage from './IntegrationPage'

const GITHUB: Extension = {
  id: 'github', name: 'GitHub', version: '1.2.0', provider: 'ext:github', capabilities: ['cms_connector'],
  settings: [{ key: 'token', label: 'Access token', secret: true }], allowed_hosts: ['api.github.com'],
  config: [], tier: 'verified', created_at: '', updated_at: '',
}
const CONNECTION: Connection = {
  id: 7, ext_id: 'github', name: 'Docs site', has_token: true, key_last4: 'ab12', has_license_key: false, base_url: '',
  config: {}, template_id: 4, source_language: 'en', target_languages: ['de'], sync_interval_minutes: 60,
  next_sync_at: null, last_sync_at: null, last_error: '', auth_kind: 'key', sign_in_lost: false, available: true, created_at: '', updated_at: '',
}
const CLAUDE: AIVendorStatus = {
  provider: 'claude', display_name: 'Claude', settings: [], connected: true, models: [],
  connections: [{ id: 8, provider: 'claude', name: 'Claude', base_url: '', token_count: 2, created_at: '', deployments: [], models: [] }],
  tokens: [
    { id: 1, name: 'engine-key', key_last4: 'a1b2', connection_id: 8, purpose: 'engine', has_license_key: false, created_at: '' },
    { id: 2, name: 'chat-key', key_last4: 'c3d4', connection_id: 8, purpose: 'assistant', has_license_key: false, created_at: '' },
  ],
}
const ACME: AIVendorStatus = {
  provider: 'ext:acme', display_name: 'Acme QE', settings: [], connected: false, tokens: [], connections: [], models: [],
  extension: { id: 'acme', version: '1.0.0', capabilities: ['qe', 'ape'], settings: [], allowed_hosts: [], tier: 'verified' },
}
const storeApp = (over: Partial<StoreApp>): StoreApp => ({
  id: 'fresh', name: 'Fresh QE', summary: 'Scores translations.', description: 'Scores every translation before review.',
  developer: 'Example Ltd', tier: 'verified', capabilities: ['qe'], version: '1.0.0', updated_at: '', update_available: false, needs_newer_openloc: false, ...over,
})
const NOT_CONNECTED: AppStoreCatalog = { state: 'not_connected', message: 'Ask your platform admin to connect the Store.', sdk_level: 1, apps: [] }
const connected = (...apps: StoreApp[]): AppStoreCatalog => ({ state: 'connected', sdk_level: 1, apps })

function Where() {
  const { pathname } = useLocation()
  return <output data-testid="location">{pathname}</output>
}

function setup(id: string, { role = 'owner', tenantKind = 'customer', connectors = [] as Extension[], connections = [] as Connection[],
  vendors = [] as AIVendorStatus[], catalog = NOT_CONNECTED, mtCatalog = [] as string[], connectionsFail = false,
  preinstalled = [] as Extension[] } = {}) {
  vi.mocked(getMe).mockResolvedValue({ role, tenant_kind: tenantKind } as Awaited<ReturnType<typeof getMe>>)
  vi.mocked(listConnectors).mockResolvedValue(connectors)
  if (connectionsFail) vi.mocked(listConnections).mockRejectedValue(new Error('boom'))
  else vi.mocked(listConnections).mockResolvedValue(connections)
  vi.mocked(listAIVendors).mockResolvedValue(vendors)
  vi.mocked(listMTEngineCatalog).mockResolvedValue(mtCatalog.map(engine_type => ({ engine_type }) as MTEngineCatalogEntry))
  vi.mocked(getAppStoreCatalog).mockResolvedValue(catalog)
  vi.mocked(listPreinstalledIntegrations).mockResolvedValue(preinstalled)
  const qc = new QueryClient({ defaultOptions: { queries: { retry: false }, mutations: { retry: false } } })
  render(
    <QueryClientProvider client={qc}>
      <MemoryRouter initialEntries={[`/integrations/${id}`]}>
        <Where />
        <Routes>
          <Route path="/integrations" element={<p>The list</p>} />
          <Route path="/integrations/:integrationId" element={<IntegrationPage />} />
        </Routes>
      </MemoryRouter>
    </QueryClientProvider>,
  )
  return userEvent.setup()
}

/** The page of one integration, once its data is in. */
const summary = () => screen.findByTestId('integration-summary')
/** The page's top right corner: the controls beside the breadcrumbs. */
const actions = () => screen.getByRole('navigation', { name: 'Breadcrumb' }).nextElementSibling as HTMLElement
/**
 * An owner-or-admin control, once the user is known: until then it is
 * disabled with a reason, through `aria-disabled`.
 */
async function writable(testId: string) {
  await waitFor(() => expect(screen.getByTestId(testId)).not.toHaveAttribute('aria-disabled'))
  return screen.getByTestId(testId)
}

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

describe('IntegrationPage — what it shows', () => {
  it('marks a pre-installed integration and describes it from its manifest', async () => {
    setup('deepl', { preinstalled: [{
      id: 'deepl', name: 'DeepL Translator', description: 'Translates with DeepL.', developer_name: 'Example Ltd',
      capabilities: ['mt_engine'], preinstalled: true, tier: 'verified', version: '1.0.3',
    } as Extension] })
    const s = await summary()
    expect(within(s).getByTestId('extension-tier-verified')).toHaveTextContent(/^Verified$/)
    expect(within(s).queryByTestId('integration-source-reviewed')).toBeNull()
    expect(within(s).getByTestId('integration-preinstalled')).toHaveTextContent('Pre-installed')
    expect(screen.getByText('Translates with DeepL.')).toBeInTheDocument()
    expect(screen.getByTestId('integration-developer')).toHaveTextContent('By Example Ltd')
  })

  it('shows no Pre-installed mark on a provider the server does not install', async () => {
    setup('deepl')
    const s = await summary()
    expect(within(s).queryByTestId('integration-preinstalled')).not.toBeInTheDocument()
  })

  it('names the integration in the breadcrumbs, under a link back to the list', async () => {
    setup('github', { connectors: [GITHUB] })
    await summary()
    const crumbs = screen.getByRole('navigation', { name: 'Breadcrumb' })
    expect(within(crumbs).getByRole('link', { name: 'Integrations' })).toHaveAttribute('href', '/integrations')
    expect(within(crumbs).getByText('GitHub')).toHaveAttribute('aria-current', 'page')
  })

  it('sums the integration up: its types, who vouches for it and its status', async () => {
    setup('github', { connectors: [GITHUB], connections: [CONNECTION] })
    const top = await summary()
    expect(top).toHaveAttribute('data-integration', 'github')
    expect(within(top).getByTestId('integration-type')).toHaveTextContent(/^Content$/)
    expect(within(top).getByText('Verified')).toBeInTheDocument()
    expect(within(top).getByTestId('integration-status')).toHaveTextContent('1 repo')
    expect(within(top).getByTestId('integration-version')).toHaveTextContent(/^Version 1\.2\.0$/)
    const about = screen.getByTestId('integration-about')
    expect(about).not.toHaveTextContent('Version')
    expect(about).toHaveTextContent('Sends data to: api.github.com')
  })

  it('shows Source reviewed as a second chip after Verified, only when the Store says so', async () => {
    const hint = "The Store's team also read this version's source code and checked that the package is built from it."
    const user = setup('fresh', { catalog: connected(storeApp({ source_reviewed: true }), storeApp({ id: 'plain', name: 'Plain QE' })) })
    const verified = within(await summary()).getByTestId('extension-tier-verified')
    expect(verified).toHaveTextContent(/^Verified$/)
    const reviewed = within(await summary()).getByTestId('integration-source-reviewed')
    expect(reviewed).toHaveTextContent(/^Source reviewed$/)
    expect(verified.compareDocumentPosition(reviewed) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    await user.hover(reviewed)
    expect(await screen.findByText(hint)).toBeInTheDocument()
    cleanup()
    setup('plain', { catalog: connected(storeApp({ source_reviewed: true }), storeApp({ id: 'plain', name: 'Plain QE' })) })
    expect(within(await summary()).getByTestId('extension-tier-verified')).toBeInTheDocument()
    expect(within(await summary()).queryByTestId('integration-source-reviewed')).toBeNull()
  })

  it('shows Verified and Source reviewed on what OpenLoc comes with, and Built in only on an Assistant integration', async () => {
    setup('claude-assistant')
    expect(within(await summary()).getByTestId('extension-tier-verified')).toBeInTheDocument()
    expect(within(await summary()).getByTestId('integration-source-reviewed')).toBeInTheDocument()
    expect(within(await summary()).getByTestId('integration-built-in')).toHaveTextContent(/^Built in$/)
    cleanup()
    setup('deepl')
    expect(within(await summary()).getByTestId('extension-tier-verified')).toBeInTheDocument()
    expect(within(await summary()).getByTestId('integration-source-reviewed')).toBeInTheDocument()
    expect(within(await summary()).queryByTestId('integration-built-in')).toBeNull()
  })

  it("shows the Store's summary, not its full text, and opens the Store page for the rest", async () => {
    const description = 'Scores every translation before review.\n\nWhat you can set:\n- The threshold'
    setup('fresh', { catalog: connected(storeApp({ description, store_page_url: 'https://store.example.com/integrations/fresh' })) })
    const about = await screen.findByTestId('integration-about')
    expect(about).toHaveTextContent('Scores translations.')
    expect(about).not.toHaveTextContent('Scores every translation')
    expect(about).not.toHaveTextContent('What you can set')
    const link = within(about).getByTestId('integration-store-page')
    expect(link).toHaveTextContent('Open in the Store')
    expect(link).toHaveAttribute('href', 'https://store.example.com/integrations/fresh')
    expect(link).toHaveAttribute('target', '_blank')
  })

  it('has no Store link where the server names no Store page', async () => {
    setup('fresh', { catalog: connected(storeApp({})) })
    expect(await screen.findByTestId('integration-about')).toHaveTextContent('Scores translations.')
    expect(screen.queryByTestId('integration-store-page')).not.toBeInTheDocument()
  })

  it('lays a custom description out as its developer wrote it, and loads no image from it', async () => {
    const description = 'Scores translations.\n\nWhat you can set:\n- The threshold\n- Paths like locales/en/**/*.json\n\n![logo](https://example.com/pixel.png)'
    setup('github', { connectors: [{ ...GITHUB, description }] })
    const about = await screen.findByTestId('integration-about')
    expect(within(about).getAllByRole('listitem').map(li => li.textContent)).toEqual(['The threshold', 'Paths like locales/en/**/*.json'])
    expect(within(about).getByText('What you can set:').tagName).toBe('P')
    expect(about.querySelector('img')).toBeNull()
  })

  it('says it is added at the top right, beside Remove, and not in the summary', async () => {
    setup('github', { connectors: [GITHUB], connections: [CONNECTION] })
    const top = await summary()
    expect(screen.getAllByTestId('integration-added')).toHaveLength(1)
    expect(within(actions()).getByTestId('integration-added')).toHaveTextContent('Added')
    expect(within(top).queryByTestId('integration-added')).not.toBeInTheDocument()
    expect(within(actions()).getByTestId('integration-remove')).toBeInTheDocument()
    expect(within(actions()).queryByTestId('integration-add')).not.toBeInTheDocument()
  })

  it('types a language model provider MT, QE and APE, and its Assistant page Assistant', async () => {
    setup('claude', { vendors: [CLAUDE] })
    expect(within(await summary()).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['MT', 'QE', 'APE'])
    cleanup()
    setup('claude-assistant', { vendors: [CLAUDE] })
    expect(within(await summary()).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['Assistant'])
  })

  it('says Integration not found for an id nothing answers to', async () => {
    setup('nope', { connectors: [GITHUB] })
    expect(await screen.findByText('Integration not found.')).toBeInTheDocument()
    expect(screen.queryByTestId('integration-summary')).not.toBeInTheDocument()
  })

  it('says the load failed, not that the integration is missing, when a list does not load', async () => {
    setup('nope', { connectionsFail: true })
    expect(await screen.findByText("Couldn't load the integration: boom")).toBeInTheDocument()
    expect(screen.queryByText('Integration not found.')).not.toBeInTheDocument()
  })
})

describe('IntegrationPage — keys', () => {
  // One provider, two integrations: each page lists only the keys of its own purpose.
  it('lists a provider\'s engine keys on its page', async () => {
    setup('claude', { vendors: [CLAUDE] })
    const panel = within(await screen.findByTestId('integration-keys')).getByTestId('ai-connection-panel')
    expect(within(panel).getByTestId('ai-token-row-1')).toHaveTextContent('engine-key')
    expect(within(panel).queryByTestId('ai-token-row-2')).not.toBeInTheDocument()
    expect(within(await summary()).getByTestId('integration-status')).toHaveTextContent('1 key')
    // The panel stands on its own: no section title above it.
    expect(screen.queryByRole('heading', { name: 'Keys' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('instances-section')).not.toBeInTheDocument()
  })

  it('marks a key the provider rejected, with the reason, and turns the status red', async () => {
    const reason = 'The provider rejected this key (error 401). Check the key, or remove it and add a new one.'
    const rejected: AIVendorStatus = {
      ...CLAUDE, tokens: CLAUDE.tokens.map(t => t.id === 1 ? { ...t, rejected_at: '2026-11-25T10:00:00Z', rejected_reason: reason } : t),
    }
    setup('claude', { vendors: [rejected] })
    const row = within(await screen.findByTestId('integration-keys')).getByTestId('ai-token-row-1')
    expect(within(row).getByTestId('ai-token-rejected-1')).toHaveTextContent('Rejected')
    expect(row).toHaveTextContent(reason)
    expect(within(await summary()).getByTestId('integration-status')).toHaveTextContent('1 key rejected')
  })

  it('shows no rejection on a key that works', async () => {
    setup('claude', { vendors: [CLAUDE] })
    const row = within(await screen.findByTestId('integration-keys')).getByTestId('ai-token-row-1')
    expect(within(row).queryByTestId('ai-token-rejected-1')).not.toBeInTheDocument()
  })

  it('lists its assistant keys on the Assistant integration\'s page', async () => {
    setup('claude-assistant', { vendors: [CLAUDE] })
    const panel = within(await screen.findByTestId('integration-keys')).getByTestId('ai-connection-panel')
    expect(within(panel).getByTestId('ai-token-row-2')).toHaveTextContent('chat-key')
    expect(within(panel).queryByTestId('ai-token-row-1')).not.toBeInTheDocument()
  })

  it('offers the keys of a built-in provider that has none yet: it is added, with no keys', async () => {
    setup('deepl')
    expect(within(await screen.findByTestId('integration-keys')).getByTestId('ai-connection-panel')).toBeInTheDocument()
    expect(within(await summary()).getByTestId('integration-status')).toHaveTextContent('No keys')
    expect(within(actions()).getByTestId('integration-added')).toHaveTextContent('Added')
    expect(screen.queryByTestId('integration-add')).not.toBeInTheDocument()
  })

  it('keeps the trial AI credit on every Assistant page, with or without a key, and on no engine page', async () => {
    for (const id of ['claude-assistant', 'gemini-assistant']) {
      vi.mocked(getTrialAICredit).mockResolvedValueOnce({ offered: true, assistant: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 }, translation: { offered: true, limit_cents: 1000, on: false, spent_cents: 0 } })
      setup(id, { vendors: [CLAUDE] })
      expect(await screen.findByTestId('trial-ai-credit-left')).toHaveTextContent('US$10 of US$10 left')
      cleanup()
    }
    setup('claude', { vendors: [CLAUDE] })
    await screen.findByTestId('integration-keys')
    expect(getTrialAICredit).toHaveBeenCalledTimes(2)
  })

  it('holds the keys of an added QE/APE integration', async () => {
    setup('acme', { vendors: [ACME] })
    const top = await summary()
    expect(within(top).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['QE', 'APE'])
    expect(within(top).getByTestId('integration-status')).toHaveTextContent('No keys')
    expect(within(screen.getByTestId('integration-keys')).getByTestId('ai-connection-panel')).toBeInTheDocument()
  })

  it('says a server-supplied provider needs no setup, and holds no keys for it', async () => {
    setup('mock', { mtCatalog: ['mock'] })
    expect(await screen.findByTestId('integration-server-supplied'))
      .toHaveTextContent('This server supplies it. There is nothing to set up.')
    expect(within(await summary()).getByTestId('integration-status')).toHaveTextContent('Ready')
    expect(screen.queryByTestId('integration-keys')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-remove')).not.toBeInTheDocument()
  })
})

describe('IntegrationPage — repos and sources', () => {
  it('lists a connector\'s repos and links to a new one', async () => {
    setup('github', { connectors: [GITHUB], connections: [CONNECTION, { ...CONNECTION, id: 9, ext_id: 'gitea', name: 'Elsewhere' }] })
    const section = await screen.findByTestId('instances-section')
    expect(within(section).getByRole('heading', { name: 'Repos' })).toBeInTheDocument()
    const listed = within(section).getByTestId('connection-row-7')
    expect(within(listed).getByTestId('connection-link')).toHaveAttribute('href', '/integrations/connections/7')
    expect(within(listed).getByTestId('connection-link')).toHaveTextContent('Docs site')
    expect(within(listed).getByTestId('connection-status')).toHaveTextContent('Active')
    expect(listed).toHaveTextContent('Syncs every hour')
    // Another connector's repo is not this one's.
    expect(within(section).queryByTestId('connection-row-9')).not.toBeInTheDocument()

    const add = await writable('instance-add')
    expect(add).toHaveTextContent('Add repo')
    expect(add).toHaveAttribute('href', '/integrations/connections/new?ext=github')
    expect(screen.queryByTestId('integration-keys')).not.toBeInTheDocument()
  })

  it('says at the top why a connector from the Store stopped, and offers no new repo', async () => {
    const why = "This integration comes from the OpenLoc Integration Store, and this server's Store access has stopped, so it does not run."
    const user = setup('github', { connectors: [{ ...GITHUB, stopped: why }], connections: [CONNECTION] })
    expect(await screen.findByTestId('integration-stopped')).toHaveTextContent(why)
    expect(within(await summary()).getByTestId('integration-status')).toHaveTextContent('Stopped')
    await screen.findByTestId('connection-row-7')
    const add = screen.getByTestId('instance-add')
    await waitFor(() => expect(add).toHaveAttribute('aria-disabled', 'true'))
    expect(add).not.toHaveAttribute('href')
    await user.hover(add)
    expect(await screen.findAllByText(why)).toHaveLength(2)
  })

  it('says nothing stopped while it runs', async () => {
    setup('github', { connectors: [GITHUB] })
    await screen.findByTestId('instances-section')
    expect(screen.queryByTestId('integration-stopped')).not.toBeInTheDocument()
  })

  it('says so when an added connector has no repos yet', async () => {
    setup('github', { connectors: [GITHUB] })
    expect(within(await screen.findByTestId('instances-section')).getByText('No repos yet.')).toBeInTheDocument()
  })

  it('shows a project manager Add repo disabled, with the reason', async () => {
    const user = setup('github', { role: 'project_manager', connectors: [GITHUB], connections: [CONNECTION] })
    await screen.findByTestId('connection-row-7')
    const add = screen.getByTestId('instance-add')
    expect(add).toHaveTextContent('Add repo')
    expect(add).not.toHaveAttribute('href')
    expect(add).toHaveAttribute('aria-disabled', 'true')
    await user.hover(add)
    expect(await screen.findByText('Only an owner or admin can do this.')).toBeInTheDocument()
  })

  it('keeps the sources of a removed connector listed, with nothing to add', async () => {
    setup('gitea', { connections: [{ ...CONNECTION, id: 9, ext_id: 'gitea', name: 'Old wiki', available: false }] })
    const top = await summary()
    expect(within(top).getByTestId('integration-type')).toHaveTextContent('Content')
    expect(screen.queryByTestId('integration-status')).not.toBeInTheDocument()
    const section = screen.getByTestId('instances-section')
    expect(within(section).getByRole('heading', { name: 'Sources' })).toBeInTheDocument()
    expect(within(section).getByTestId('connection-row-9')).toHaveTextContent('Old wiki')
    expect(screen.queryByTestId('instance-add')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-added')).not.toBeInTheDocument()
  })
})

describe('IntegrationPage — add and update', () => {
  it('offers Add integration on a store integration that is not added, and adds it', async () => {
    vi.mocked(installStoreApp).mockResolvedValue({ ...GITHUB, id: 'fresh' })
    const user = setup('fresh', { catalog: connected(storeApp({ homepage: 'https://example.com/fresh', pricing_note: 'Free' })) })
    const about = await screen.findByTestId('integration-about')
    expect(about).toHaveTextContent('Scores translations.')
    expect(about).toHaveTextContent('By Example Ltd · Free')
    expect(within(about).getByRole('link', { name: /^Website/ })).toHaveAttribute('href', 'https://example.com/fresh')
    expect(within(await summary()).getByTestId('integration-type')).toHaveTextContent('QE')
    expect(screen.queryByTestId('integration-added')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-status')).not.toBeInTheDocument()
    // Nothing to hold before it is added.
    expect(screen.queryByTestId('integration-keys')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-remove')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-update')).not.toBeInTheDocument()

    const add = await writable('integration-add')
    expect(add).toHaveTextContent('Add integration')
    expect(actions()).toContainElement(add)
    await user.click(add)
    await waitFor(() => expect(installStoreApp).toHaveBeenCalledWith('fresh'))
  })

  it('offers no Add on a version this OpenLoc cannot run, and says which version needs a newer one', async () => {
    setup('fresh', { catalog: connected(storeApp({ version: '2.0.0', sdk_level: 2, needs_newer_openloc: true })) })
    expect(await screen.findByTestId('integration-needs-newer')).toBeInTheDocument()
    expect(screen.queryByTestId('integration-add')).not.toBeInTheDocument()
    expect(screen.getByTestId('integration-version-needs-newer')).toHaveTextContent('Version 2.0.0 needs a newer OpenLoc. Needs SDK level 2; this OpenLoc has 1.')
  })

  it('shows no repos section on a store connector before it is added', async () => {
    setup('gitea', { catalog: connected(storeApp({ id: 'gitea', name: 'Gitea', capabilities: ['cms_connector'] })) })
    expect(await screen.findByTestId('integration-add')).toBeInTheDocument()
    expect(screen.queryByTestId('instances-section')).not.toBeInTheDocument()
  })

  it('shows a project manager Add integration disabled, and it adds nothing', async () => {
    const user = setup('fresh', { role: 'project_manager', catalog: connected(storeApp({})) })
    const add = await screen.findByTestId('integration-add')
    expect(add).toHaveAttribute('aria-disabled', 'true')
    await user.click(add)
    await user.hover(add)
    expect(await screen.findByText('Only an owner or admin can do this.')).toBeInTheDocument()
    expect(installStoreApp).not.toHaveBeenCalled()
  })

  it('offers Update on an added integration the store has a newer version of', async () => {
    vi.mocked(installStoreApp).mockResolvedValue(GITHUB)
    const user = setup('github', {
      connectors: [GITHUB], connections: [CONNECTION],
      catalog: connected(storeApp({
        id: 'github', name: 'GitHub', capabilities: ['cms_connector'], installed_version: '1.2.0', update_available: true,
        store_page_url: 'https://store.example.com/integrations/github',
      })),
    })
    expect(await screen.findByTestId('integration-store-page')).toHaveAttribute('href', 'https://store.example.com/integrations/github')
    const top = await summary()
    expect(within(top).getByTestId('integration-status')).toHaveTextContent('Update available')
    // The installed version comes right before Update available.
    expect(within(top).getByTestId('integration-status').previousElementSibling).toBe(within(top).getByTestId('integration-version'))
    expect(within(top).getByTestId('integration-version')).toHaveTextContent('Version 1.2.0')
    expect(screen.queryByTestId('integration-add')).not.toBeInTheDocument()
    const update = await writable('integration-update')
    expect(update).toHaveTextContent('Update')
    await user.click(update)
    await waitFor(() => expect(installStoreApp).toHaveBeenCalledWith('github'))
  })

  it('names a failed Update as an update, and a failed Add as an add', async () => {
    vi.mocked(installStoreApp).mockRejectedValue(new Error('the store is down'))
    const user = setup('github', {
      connectors: [GITHUB],
      catalog: connected(storeApp({ id: 'github', name: 'GitHub', capabilities: ['cms_connector'], installed_version: '1.2.0', update_available: true })),
    })
    await user.click(await writable('integration-update'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Update failed: the store is down'))
    cleanup()
    vi.mocked(toast.error).mockClear()
    const again = setup('fresh', { catalog: connected(storeApp({})) })
    await again.click(await writable('integration-add'))
    await waitFor(() => expect(toast.error).toHaveBeenCalledWith('Add failed: the store is down'))
  })

  it('offers no Update while the added integration is current', async () => {
    setup('github', {
      connectors: [GITHUB],
      catalog: connected(storeApp({ id: 'github', name: 'GitHub', capabilities: ['cms_connector'], installed_version: '1.2.0' })),
    })
    await summary()
    await writable('instance-add')
    expect(screen.queryByTestId('integration-update')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-add')).not.toBeInTheDocument()
  })

  it('has no page for a content system not built yet: it is in the Store', async () => {
    setup('wordpress')
    expect(await screen.findByText('Integration not found.')).toBeInTheDocument()
    expect(screen.queryByTestId('integration-on-request')).not.toBeInTheDocument()
  })
})

describe('IntegrationPage — remove', () => {
  it('confirms with what happens to the repos, removes the integration and goes back to the list', async () => {
    vi.mocked(deleteExtension).mockResolvedValue(undefined)
    const user = setup('github', { connectors: [GITHUB], connections: [CONNECTION] })
    await user.click(await screen.findByRole('button', { name: 'Remove GitHub' }))
    expect(await screen.findByText('Remove GitHub?')).toBeInTheDocument()
    expect(screen.getByText('Its repo stops syncing and sending translations until you add it again. Settings and history are kept.'))
      .toBeInTheDocument()
    expect(deleteExtension).not.toHaveBeenCalled()

    await user.click(screen.getByTestId('integration-remove-confirm'))
    await waitFor(() => expect(deleteExtension).toHaveBeenCalledWith('github'))
    expect(await screen.findByText('The list')).toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent(/^\/integrations$/)
  })

  it('confirms removing a QE/APE integration with what happens to its keys', async () => {
    const user = setup('acme', { vendors: [ACME] })
    await user.click(await screen.findByTestId('integration-remove'))
    expect(await screen.findByText('Remove Acme QE?')).toBeInTheDocument()
    expect(screen.getByText(/^Its API keys are deleted\./)).toBeInTheDocument()
  })

  it('stays on the page when the removal fails', async () => {
    vi.mocked(deleteExtension).mockRejectedValue(new Error('boom'))
    const user = setup('github', { connectors: [GITHUB] })
    await user.click(await screen.findByTestId('integration-remove'))
    await user.click(await screen.findByTestId('integration-remove-confirm'))
    await waitFor(() => expect(deleteExtension).toHaveBeenCalledWith('github'))
    expect(await summary()).toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent('/integrations/github')
  })

  it('shows a project manager no Remove', async () => {
    setup('github', { role: 'project_manager', connectors: [GITHUB], connections: [CONNECTION] })
    await screen.findByTestId('connection-row-7')
    // The disabled Add repo proves the role is in.
    expect(screen.getByTestId('instance-add')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.queryByTestId('integration-remove')).not.toBeInTheDocument()
  })

  it('never offers Remove on a built-in provider, keyed or not', async () => {
    setup('claude', { vendors: [CLAUDE] })
    await screen.findByTestId('ai-token-row-1')
    // The owner's key controls prove the role is in.
    await waitFor(() => expect(screen.getByTestId('ai-token-add')).toBeEnabled())
    expect(screen.queryByTestId('integration-remove')).not.toBeInTheDocument()
  })
})

describe('IntegrationPage — without an answer from the Store', () => {
  it("shows a built-in provider's keys while the Store has not answered", async () => {
    setup('claude', { vendors: [CLAUDE], catalog: new Promise(() => {}) as unknown as AppStoreCatalog })
    expect(await screen.findByTestId('integration-keys')).toBeInTheDocument()
  })

  it('waits for a row that is still on its way instead of saying it is not found', async () => {
    let answer!: (catalog: AppStoreCatalog) => void
    const pending = new Promise<AppStoreCatalog>(resolve => { answer = resolve })
    setup('fresh', { catalog: pending as unknown as AppStoreCatalog })
    // Everything but the Store has answered, and none of it knows the id.
    await waitFor(() => expect(listAIVendors).toHaveBeenCalled())
    await new Promise(resolve => setTimeout(resolve, 50))
    expect(screen.queryByText('Integration not found.')).not.toBeInTheDocument()
    expect(screen.queryByTestId('integration-summary')).not.toBeInTheDocument()
    answer(connected(storeApp({})))
    expect(await screen.findByTestId('integration-summary')).toHaveAttribute('data-integration', 'fresh')
  })

  it('keeps loading an id only the Store could know, then says the Store failed', async () => {
    setup('fresh', { catalog: Promise.reject(new Error('store down')) as unknown as AppStoreCatalog })
    expect(await screen.findByText(/Couldn't load the Store: store down/)).toBeInTheDocument()
    expect(screen.queryByText('Integration not found.')).not.toBeInTheDocument()
  })
})


// A vendor org opens its four Assistant integrations on this same page, with
// the keys it may hold; the server refuses it everything else, so the page
// never asks for it.
describe('IntegrationPage — in a vendor org', () => {
  it('shows a vendor admin its assistant keys, which it can add to', async () => {
    setup('claude-assistant', { role: 'admin', tenantKind: 'vendor', vendors: [CLAUDE] })
    const keys = await screen.findByTestId('integration-keys')
    expect(within(keys).getByTestId('ai-token-row-2')).toHaveTextContent('chat-key')
    expect(within(keys).queryByTestId('ai-token-row-1')).not.toBeInTheDocument()
    await waitFor(() => expect(within(keys).getByTestId('ai-token-add')).not.toHaveAttribute('aria-disabled'))
  })

  it('shows a vendor project manager the keys read-only', async () => {
    setup('claude-assistant', { role: 'project_manager', tenantKind: 'vendor', vendors: [CLAUDE] })
    const keys = await screen.findByTestId('integration-keys')
    expect(within(keys).getByTestId('ai-token-row-2')).toBeInTheDocument()
    expect(within(keys).queryByTestId('ai-token-add')).not.toBeInTheDocument()
  })

  // The server refuses a vendor org these: the page shows the keys, not an
  // error, because it never asks for them.
  it('asks only for the AI providers', async () => {
    setup('claude-assistant', { role: 'admin', tenantKind: 'vendor', vendors: [CLAUDE] })
    const refused = () => Promise.reject(Object.assign(new Error('Forbidden'), { status: 403 }))
    for (const fn of [listConnectors, listConnections, listMTEngineCatalog, getAppStoreCatalog, listPreinstalledIntegrations]) vi.mocked(fn).mockImplementation(refused)
    await screen.findByTestId('integration-keys')
    expect(screen.queryByText(/Couldn't load/)).not.toBeInTheDocument()
    expect(listConnectors).not.toHaveBeenCalled()
    expect(listConnections).not.toHaveBeenCalled()
    expect(listMTEngineCatalog).not.toHaveBeenCalled()
    expect(getAppStoreCatalog).not.toHaveBeenCalled()
  })

  // Only the Assistant integrations exist for a vendor org.
  it.each(['claude', 'deepl'])('finds no %s integration', async id => {
    setup(id, { role: 'admin', tenantKind: 'vendor', vendors: [CLAUDE] })
    expect(await screen.findByText('Integration not found.')).toBeInTheDocument()
  })
})

describe('IntegrationPage — edit details', () => {
  const HAND: AIVendorStatus = { ...ACME, extension: { ...ACME.extension!, tier: 'sideloaded', description: 'Our own scorer.', editable: true, updated_at: 'T1' } }
  const logoSrc = () => screen.getByTestId('integration-icon-acme').querySelector('img')?.getAttribute('src')

  it('edits the name, description and logo of an integration uploaded by hand', async () => {
    vi.mocked(updateExtensionDetails).mockResolvedValue({ ...GITHUB, id: 'acme', name: 'Acme Review' })
    const user = setup('acme', { vendors: [HAND] })
    await summary()
    await user.click(await writable('integration-edit-details'))
    const dialog = await screen.findByTestId('integration-details-dialog')
    const name = within(dialog).getByTestId('integration-details-name')
    expect(name).toHaveValue('Acme QE')
    expect(within(dialog).getByTestId('integration-details-description')).toHaveValue('Our own scorer.')
    // Nothing to save until something changed.
    expect(within(dialog).getByTestId('integration-details-submit')).toHaveAttribute('aria-disabled', 'true')
    await user.clear(name)
    await user.type(name, 'Acme Review')
    expect(logoSrc()).toBe('/api/ai/extensions/acme/icon?v=T1')
    // The saved integration comes back changed: its logo loads from a new address.
    vi.mocked(listAIVendors).mockResolvedValue([{ ...HAND, display_name: 'Acme Review', extension: { ...HAND.extension!, updated_at: 'T2' } }])
    await user.click(within(dialog).getByTestId('integration-details-submit'))

    await waitFor(() => expect(screen.queryByTestId('integration-details-dialog')).not.toBeInTheDocument())
    expect(updateExtensionDetails).toHaveBeenCalledWith('acme', { name: 'Acme Review', description: 'Our own scorer.', icon: null })
    await waitFor(() => expect(logoSrc()).toBe('/api/ai/extensions/acme/icon?v=T2'))
  })

  it('offers no edit for one from the Store, nor to a project manager', async () => {
    setup('acme', { vendors: [ACME] })
    // Remove shows once the owner is known: the edit would sit beside it.
    await screen.findByTestId('integration-remove')
    expect(screen.queryByTestId('integration-edit-details')).toBeNull()
    cleanup()
    setup('github', { role: 'project_manager', connectors: [{ ...GITHUB, editable: true }], connections: [CONNECTION] })
    await screen.findByTestId('connection-row-7')
    // The disabled Add repo proves the role is in.
    expect(screen.getByTestId('instance-add')).toHaveAttribute('aria-disabled', 'true')
    expect(screen.queryByTestId('integration-edit-details')).toBeNull()
  })
})
