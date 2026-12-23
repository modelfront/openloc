import { describe, it, expect, afterEach, beforeEach, vi } from 'vitest'
import { screen, cleanup, within, waitFor, fireEvent } from '@testing-library/react'
import type { AppStoreCatalog } from '@/api'

vi.mock('sonner', () => ({ toast: { success: vi.fn(), error: vi.fn(), info: vi.fn() } }))
vi.mock('@/api', async () => {
  const actual = await vi.importActual<typeof import('@/api')>('@/api')
  return {
    ...actual, getMe: vi.fn(), listConnectors: vi.fn(), listConnections: vi.fn(),
    listAIVendors: vi.fn(), listMTEngineCatalog: vi.fn(), listPreinstalledIntegrations: vi.fn(async () => []), getAppStoreCatalog: vi.fn(), installStoreApp: vi.fn(),
  }
})

import type { Extension } from '@/api'
import { getAppStoreCatalog, installStoreApp, listAIVendors, listPreinstalledIntegrations } from '@/api'
import {
  ACME, BUILT_IN_IDS, CONNECTION, DEEPL, FRESH, GITEA, GITHUB, NOT_CONNECTED, connected, location, newIntegrationButton, row, rowIds, userKnown,
  setupIntegrationsPage as setup,
} from '@/test/integrations-page'

beforeEach(() => vi.clearAllMocks())
afterEach(cleanup)

describe('IntegrationsPage — the list', () => {
  it('lists everything in one flat list: built-in providers, then extensions by trust', async () => {
    setup({ connectors: [GITEA, GITHUB], vendors: [ACME], catalog: connected(FRESH) })
    expect(await rowIds()).toEqual([...BUILT_IN_IDS, 'acme', 'fresh', 'github', 'gitea'])
    expect(screen.getAllByTestId('integrations-list')).toHaveLength(1)
  })

  it('links each row to the integration\'s own page', async () => {
    setup({ connectors: [GITHUB] })
    expect(within(await row('github')).getByTestId('integration-row-link')).toHaveAttribute('href', '/integrations/github')
    expect(within(await row('claude-assistant')).getByRole('link', { name: 'Claude · Assistant' }))
      .toHaveAttribute('href', '/integrations/claude-assistant')
  })

  it('opens the integration\'s page on a click anywhere on the row', async () => {
    const user = setup({ connectors: [GITHUB] })
    await user.click(within(await row('github')).getByTestId('integration-type'))
    expect(await screen.findByText('Integration page')).toBeInTheDocument()
    expect(screen.getByTestId('location')).toHaveTextContent('/integrations/github')
  })

  it('labels each added row with its types and its status', async () => {
    setup({ connectors: [GITHUB], connections: [CONNECTION], vendors: [ACME, DEEPL], catalog: connected(FRESH) })
    expect(within(await row('deepl')).getByTestId('integration-type')).toHaveTextContent('MT')
    expect(within(await row('deepl')).getByTestId('integration-status')).toHaveTextContent('1 key')
    expect(within(await row('claude-assistant')).getByTestId('integration-type')).toHaveTextContent('Assistant')
    expect(within(await row('acme')).getAllByTestId('integration-type').map(c => c.textContent)).toEqual(['QE', 'APE'])
    expect(within(await row('acme')).getByTestId('integration-status')).toHaveTextContent('No keys')
    expect(within(await row('github')).getByTestId('integration-type')).toHaveTextContent(/^Content$/)
    expect(within(await row('github')).getByTestId('integration-status')).toHaveTextContent('1 repo')
  })

  it('labels a language model provider MT, QE and APE, and its Assistant row Assistant only', async () => {
    setup()
    const types = async (id: string) => within(await row(id)).getAllByTestId('integration-type').map(c => c.textContent)
    for (const id of ['openai', 'claude', 'azure', 'gemini']) {
      expect(await types(id)).toEqual(['MT', 'QE', 'APE'])
      expect(await types(`${id}-assistant`)).toEqual(['Assistant'])
    }
    expect(await types('google')).toEqual(['MT'])
    expect(screen.queryByText('LLM')).not.toBeInTheDocument()
  })

  it('shows no status on a store integration the organization has not added', async () => {
    setup({ connectors: [GITHUB], catalog: connected(FRESH) })
    // The added row beside it has one, so the list has rendered its statuses.
    expect(within(await row('github')).getByTestId('integration-status')).toHaveTextContent('No repos')
    expect(within(await row('fresh')).queryByTestId('integration-status')).not.toBeInTheDocument()
    expect(within(await row('fresh')).getByTestId('integration-type')).toHaveTextContent('QE')
    expect(screen.queryByText('In store')).not.toBeInTheDocument()
    expect(screen.queryByText('On request')).not.toBeInTheDocument()
  })

  it('shows a built-in provider without a key as Added, reading No keys, with no Add', async () => {
    setup({ vendors: [DEEPL] })
    for (const id of ['google', 'claude', 'claude-assistant']) {
      const r = within(await row(id))
      expect(r.getByTestId('integration-added')).toHaveTextContent('Added')
      expect(r.getByTestId('integration-status')).toHaveTextContent('No keys')
      expect(r.queryByTestId('integration-add')).not.toBeInTheDocument()
    }
  })

  it('shows Custom or Pre-installed, then the status, under the name, and no Verified, Source reviewed or Built in on any row', async () => {
    vi.mocked(listPreinstalledIntegrations).mockResolvedValueOnce([{
      id: 'claude', name: 'Claude', description: '', developer_name: 'Example Ltd',
      capabilities: ['ai_engine'], preinstalled: true, tier: 'verified', version: '1.0.2',
    } as Extension])
    setup({
      connectors: [GITHUB, GITEA], vendors: [ACME, DEEPL],
      // "retired" is a removed connector that still has a source.
      connections: [{ ...CONNECTION, ext_id: 'retired' }],
      catalog: connected(
        { ...FRESH, source_reviewed: true },
        { ...FRESH, id: 'github', name: 'GitHub', capabilities: ['cms_connector'], installed_version: FRESH.version, source_reviewed: true },
      ),
    })
    // Every source of rows has loaded: the Store's row, the added ones, the removed one and the pre-installed mark.
    await waitFor(async () => expect(await rowIds()).toEqual(expect.arrayContaining(['fresh', 'github', 'gitea', 'acme', 'retired'])))
    await waitFor(async () => expect(within(await row('claude')).getByTestId('integration-preinstalled')).toBeInTheDocument())

    const under = async (id: string) => (await row(id)).querySelector('[data-slot="sub-chips"]')
    const chips = async (id: string) => [...(await under(id))!.children].map(c => c.textContent)
    expect(await chips('gitea')).toEqual(['Custom', 'No sources'])
    expect(await chips('claude')).toEqual(['Pre-installed', 'No keys'])
    expect(await chips('deepl')).toEqual(['1 key'])
    expect(await chips('claude-assistant')).toEqual(['No keys'])
    expect(await under('fresh')).toBeEmptyDOMElement()
    const list = within(screen.getByTestId('integrations-list'))
    for (const chip of ['extension-tier-verified', 'integration-source-reviewed', 'integration-built-in']) {
      expect(list.queryAllByTestId(chip)).toHaveLength(0)
    }
    // The type chips stay beside the name.
    expect(within(await row('gitea')).getByTestId('integration-type').closest('[data-slot="sub-chips"]')).toBeNull()
  })

  it('reads Sync failed on a connector whose repo has an error', async () => {
    setup({ connectors: [GITHUB], connections: [{ ...CONNECTION, last_error: 'bad credentials' }] })
    expect(within(await row('github')).getByTestId('integration-status')).toHaveTextContent('Sync failed')
  })

  it('shows Added on what the organization has and Add on a store integration', async () => {
    setup({ connectors: [GITHUB], vendors: [ACME, DEEPL], catalog: connected(FRESH) })
    for (const id of ['github', 'deepl', 'acme']) {
      expect(within(await row(id)).getByTestId('integration-added')).toHaveTextContent('Added')
      expect(within(await row(id)).queryByTestId('integration-add')).not.toBeInTheDocument()
    }
    const fresh = await row('fresh')
    expect(within(fresh).getByTestId('integration-add')).toHaveAccessibleName('Add Fresh QE')
    expect(within(fresh).queryByTestId('integration-added')).not.toBeInTheDocument()
  })

  it('lists no content system that is not built yet: those are in the Store', async () => {
    setup({ connectors: [GITHUB] })
    const ids = await rowIds()
    for (const id of ['wordpress', 'sitecore', 'aem', 'drupal', 'contentstack']) expect(ids).not.toContain(id)
    expect(screen.queryByRole('button', { name: /^Request/ })).not.toBeInTheDocument()
  })

  it('ends with a button to the Store, which opens in a new tab', async () => {
    setup({ catalog: { ...connected(FRESH), store_url: 'https://store.example.com' } })
    const link = await screen.findByTestId('integrations-store-link')
    expect(link).toHaveAccessibleName('See more integrations in the Store')
    expect(link).toHaveAttribute('href', 'https://store.example.com')
    expect(link).toHaveAttribute('target', '_blank')
    expect(screen.getByTestId('integrations-list').compareDocumentPosition(link) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('shows the Store button without a Store connection, and none when the server names no Store', async () => {
    setup({ catalog: { ...NOT_CONNECTED, store_url: 'https://store.example.com' } })
    expect(await screen.findByTestId('integrations-store-link')).toHaveAttribute('href', 'https://store.example.com')
    cleanup()
    setup({ catalog: NOT_CONNECTED })
    await rowIds()
    expect(screen.queryByTestId('integrations-store-link')).not.toBeInTheDocument()
  })

  it('greys a store integration this OpenLoc cannot run, offers no Add, and says so above the list', async () => {
    setup({ catalog: { ...connected({ ...FRESH, sdk_level: 2, needs_newer_openloc: true }), sdk_level: 1 } })
    const fresh = await row('fresh')
    expect(within(fresh).getByTestId('integration-needs-newer')).toBeInTheDocument()
    expect(within(fresh).queryByTestId('integration-add')).not.toBeInTheDocument()
    expect(screen.getByTestId('integrations-need-newer')).toHaveTextContent('Some integrations need a newer OpenLoc.')
  })

  it('has no upgrade line while every integration runs here', async () => {
    setup({ catalog: connected(FRESH) })
    await row('fresh')
    expect(screen.queryByTestId('integrations-need-newer')).not.toBeInTheDocument()
  })

  it('Add adds a store integration in place: the list stays and the row turns Added', async () => {
    const user = setup({ catalog: connected(FRESH) })
    // The server lists it as an added provider once it is installed.
    vi.mocked(installStoreApp).mockImplementation(async () => {
      vi.mocked(listAIVendors).mockResolvedValue([{
        provider: 'ext:fresh', display_name: 'Fresh QE', settings: [], connected: false, tokens: [], connections: [], models: [],
        extension: { id: 'fresh', version: '1.0.0', capabilities: ['qe'], settings: [], allowed_hosts: [], tier: 'verified' },
      }])
      vi.mocked(getAppStoreCatalog).mockResolvedValue(connected({ ...FRESH, installed_version: '1.0.0' }))
      return {} as Awaited<ReturnType<typeof installStoreApp>>
    })
    await newIntegrationButton()
    await user.click(within(await row('fresh')).getByTestId('integration-add'))
    expect(installStoreApp).toHaveBeenCalledWith('fresh')
    await waitFor(async () => expect(within(await row('fresh')).getByTestId('integration-added')).toBeInTheDocument())
    expect(within(await row('fresh')).getByTestId('integration-status')).toHaveTextContent('No keys')
    expect(location()).toBe('/integrations')
  })

  it('shows a project manager Add disabled with the reason, and it adds nothing', async () => {
    const user = setup({ role: 'project_manager', catalog: connected(FRESH) })
    const add = within(await row('fresh')).getByTestId('integration-add')
    await userKnown()
    expect(add).toHaveAttribute('aria-disabled', 'true')
    await user.click(add)
    expect(installStoreApp).not.toHaveBeenCalled()
  })

  // Every logo is the Store's: the icon in the integration's zip, served by
  // the server. A built-in row wears its provider's; the Assistant row wears
  // its provider's, not one for its own id. The app draws none of its own.
  const iconOf = async (id: string) => (await row(id)).querySelector('img')?.getAttribute('src')

  it("shows each built-in provider's icon from its integration", async () => {
    setup()
    expect(await iconOf('deepl')).toBe('/api/ai/extensions/deepl/icon')
    expect(await iconOf('claude')).toBe('/api/ai/extensions/claude/icon')
    expect(await iconOf('claude-assistant')).toBe('/api/ai/extensions/claude/icon')
    for (const id of ['google', 'gemini', 'azure', 'langdock']) {
      expect(await iconOf(id), id).toBe(`/api/ai/extensions/${id}/icon`)
    }
  })

  it("shows an added extension's icon, and the Store's newest for a row not added", async () => {
    setup({ connectors: [GITHUB], vendors: [ACME], catalog: connected(FRESH) })
    expect(within(await row('acme')).getByTestId('integration-icon-acme').querySelector('img'))
      .toHaveAttribute('src', '/api/ai/extensions/acme/icon')
    expect(await iconOf('github')).toBe('/api/ai/extensions/github/icon')
    const fresh = (await row('fresh')).querySelector('img')!
    expect(fresh).toHaveAttribute('src', '/api/ai/extensions/fresh/icon')
    expect(fresh).toHaveAttribute('referrerpolicy', 'no-referrer')
  })

  it('shows the initial until the icon loads, and keeps it when there is none', async () => {
    setup({ catalog: connected(FRESH) })
    const fresh = within(await row('fresh')).getByTestId('integration-icon-fresh')
    fireEvent.error(fresh.querySelector('img')!)
    expect(fresh.querySelector('img')).toBeNull()
    expect(fresh).toHaveTextContent('F')
    expect(fresh).not.toHaveAttribute('data-loaded')
    const deepl = within(await row('deepl')).getByTestId('integration-icon-deepl')
    expect(deepl).toHaveTextContent('D')
    fireEvent.load(deepl.querySelector('img')!)
    expect(deepl).toHaveTextContent('')
    expect(deepl).toHaveAttribute('data-loaded', 'true')
  })

  // A Store connector not added shows the Store's icon, also with no
  // Store connection.
  it("shows the Store's icon of a content connector that is not added", async () => {
    setup({ catalog: connected({ ...FRESH, id: 'zendesk', name: 'Zendesk', capabilities: ['cms_connector'] }) })
    expect(await iconOf('zendesk')).toBe('/api/ai/extensions/zendesk/icon')
    const tile = within(await row('zendesk')).getByTestId('integration-icon-zendesk')
    fireEvent.error(tile.querySelector('img')!)
    expect(tile).toHaveTextContent('Z')
  })
})

describe('IntegrationsPage — the Store notice', () => {
  const UNAVAILABLE: AppStoreCatalog = { state: 'unavailable', message: 'The Store is not reachable right now.', sdk_level: 1, apps: [] }

  it('says why the list holds no store integrations, above the filters and the list', async () => {
    setup()
    const notice = await screen.findByTestId('store-not-connected')
    expect(notice).toHaveTextContent('Ask your platform admin to connect the Store.')
    expect(notice).toHaveAttribute('data-state', 'not_connected')
    expect(notice).toHaveAttribute('data-tone', 'warning')
    const bar = screen.getByTestId('integration-filter-bar')
    expect(notice.compareDocumentPosition(bar) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
    expect(bar.compareDocumentPosition(await screen.findByTestId('integrations-list')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()
  })

  it('offers an organization owner neither Try again nor the Store settings', async () => {
    setup()
    await newIntegrationButton()
    const notice = await screen.findByTestId('store-not-connected')
    expect(within(notice).queryByRole('button', { name: 'Try again' })).not.toBeInTheDocument()
    expect(screen.queryByTestId('store-connect-link')).not.toBeInTheDocument()
  })

  it('links an instance admin to the Store settings', async () => {
    const user = setup({ instanceAdmin: true })
    const link = await screen.findByTestId('store-connect-link')
    expect(within(screen.getByTestId('store-not-connected')).getByRole('link', { name: 'Open the Store settings' })).toBe(link)
    expect(link).toHaveAttribute('href', '/integrations-store')
    await user.click(link)
    expect(await screen.findByText('OpenLoc Integration Store settings')).toBeInTheDocument()
  })

  it('has no notice while the store is connected', async () => {
    setup({ catalog: connected(FRESH), instanceAdmin: true })
    await row('fresh')
    expect(screen.queryByTestId('store-not-connected')).not.toBeInTheDocument()
    expect(screen.queryByTestId('store-connect-link')).not.toBeInTheDocument()
  })

  it('keeps the notice whatever the filters are', async () => {
    setup({ at: '/integrations?show=not_added&type=mt', vendors: [DEEPL] })
    expect(await screen.findByText('No integrations match these filters.')).toBeInTheDocument()
    expect(screen.getByTestId('store-not-connected')).toBeInTheDocument()
  })

  it('offers Try again when the store does not answer, and asks the store again', async () => {
    const user = setup({ catalog: UNAVAILABLE, instanceAdmin: true })
    const notice = await screen.findByTestId('store-not-connected')
    expect(notice).toHaveTextContent('The Store is not reachable right now.')
    expect(notice).toHaveAttribute('data-state', 'unavailable')
    // Connecting is not what is wrong, so the settings link stays away.
    await newIntegrationButton()
    expect(screen.queryByTestId('store-connect-link')).not.toBeInTheDocument()

    vi.mocked(getAppStoreCatalog).mockResolvedValue(connected(FRESH))
    await user.click(within(notice).getByRole('button', { name: 'Try again' }))
    expect(await row('fresh')).toBeTruthy()
    expect(getAppStoreCatalog).toHaveBeenCalledTimes(2)
    expect(screen.queryByTestId('store-not-connected')).not.toBeInTheDocument()
  })

  it('says the Store did not load, above the list that still works, with a Retry', async () => {
    const user = setup({ catalogError: new Error('boom') })
    const failed = await screen.findByText("Couldn't load the Store: boom")
    expect(await rowIds()).toEqual(BUILT_IN_IDS)
    expect(failed.compareDocumentPosition(screen.getByTestId('integration-filter-bar')) & Node.DOCUMENT_POSITION_FOLLOWING).toBeTruthy()

    vi.mocked(getAppStoreCatalog).mockResolvedValue(connected(FRESH))
    await user.click(screen.getByRole('button', { name: 'Retry' }))
    expect(await row('fresh')).toBeTruthy()
    expect(screen.queryByText("Couldn't load the Store: boom")).not.toBeInTheDocument()
  })
})

describe('IntegrationsPage — without an answer from the Store', () => {
  const PENDING = new Promise(() => {}) as unknown as AppStoreCatalog

  it('lists what works here while the Store has not answered', async () => {
    setup({ catalog: PENDING })
    const ids = (await screen.findAllByTestId('integration-row')).map(r => r.dataset.integration)
    expect(ids).toContain('openai')
    expect(screen.queryByTestId('store-not-connected')).not.toBeInTheDocument()
  })

  it('lists a removed connector that left sources behind, with no status and no Add', async () => {
    setup({ connections: [{ ...CONNECTION, ext_id: 'oldcms', available: false }] })
    const row = (await screen.findAllByTestId('integration-row')).find(r => r.dataset.integration === 'oldcms')!
    expect(within(row).getByTestId('integration-type')).toHaveTextContent('Content')
    expect(within(row).queryByTestId('integration-status')).not.toBeInTheDocument()
    expect(screen.queryByText('Removed')).not.toBeInTheDocument()
    expect(within(row).queryByTestId('integration-add')).not.toBeInTheDocument()
    expect(within(row).queryByTestId('integration-added')).not.toBeInTheDocument()
  })
})

