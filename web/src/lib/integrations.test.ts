import { describe, it, expect } from 'vitest'
import {
  assistantRowId, byTier, filterIntegrations, INTEGRATION_FILTER_PARAMS, INTEGRATION_SHOW_FILTERS,
  INTEGRATION_TYPE_FILTERS, INTEGRATION_TYPE_LABELS, integrationRows, parseIntegrationFilters, typesOf, type IntegrationFilters,
} from './integrations'
import type { AIKeyPurpose, AIVendorToken, ExtensionCapability, ExtensionTier, StoreApp } from '@/api'

type Input = Parameters<typeof integrationRows>[0]
type Vendor = Input['vendors'][number]

const BUILT_IN_IDS = ['openai', 'openai-assistant', 'claude', 'claude-assistant', 'azure', 'azure-assistant', 'gemini', 'gemini-assistant', 'langdock', 'langdock-assistant', 'deepl', 'google']

const connector = (id: string, tier: ExtensionTier = 'sideloaded') =>
  ({ id, name: id.toUpperCase(), capabilities: ['cms_connector'] as ExtensionCapability[], tier, version: '1.0.0' })
const key = (id: number, purpose: AIKeyPurpose): AIVendorToken =>
  ({ id, name: `key-${id}`, key_last4: '', connection_id: 1, purpose, has_license_key: false, created_at: '' })
const provider = (id: string, purposes: AIKeyPurpose[] = []) =>
  ({ provider: id, display_name: id, tokens: purposes.map((p, i) => key(i + 1, p)) } as Vendor)
const qeExtension = (id: string, tier: ExtensionTier, purposes: AIKeyPurpose[] = []) => ({
  provider: `ext:${id}`, display_name: id.toUpperCase(), tokens: purposes.map((p, i) => key(i + 1, p)),
  extension: { id, version: '1.0.0', capabilities: ['qe', 'ape'] as ExtensionCapability[], settings: [], allowed_hosts: [], tier },
}) as Vendor
const storeApp = (over: Partial<StoreApp>): StoreApp => ({
  id: 'x', name: 'X', summary: 'Does X.', description: '', developer: 'Example Ltd', tier: 'verified',
  capabilities: ['qe'], version: '1.0.0', updated_at: '', update_available: false, needs_newer_openloc: false, ...over,
})
const connection = (ext_id: string, last_error = '') => ({ ext_id, last_error })

const rows = (over: Partial<Input> = {}) =>
  integrationRows({ connectors: [], vendors: [], connections: [], builtInTypes: new Set(), ...over })
const find = (list: ReturnType<typeof rows>, id: string) => list.find(x => x.id === id)

describe('integrationRows — built-in providers', () => {
  it('lists only the built-in providers, in catalogue order, when nothing is added and the Store lists nothing', () => {
    const r = rows()
    expect(r.map(x => x.id)).toEqual(BUILT_IN_IDS)
    const builtIn = r.slice(0, BUILT_IN_IDS.length)
    expect(builtIn.every(x => x.builtIn && x.tier === 'verified' && x.sourceReviewed && x.extId === undefined && !x.connector)).toBe(true)
    // Nothing to add first: a provider that ships with OpenLoc is added, with or without a key.
    expect(builtIn.every(x => x.added && x.status?.label === 'No keys' && x.status.color === 'grey')).toBe(true)
    expect(find(r, 'deepl')?.types).toEqual(['mt'])
  })

  // A language model translates, scores and post-edits; its Assistant row only chats.
  it('types a language model provider MT, QE and APE', () => {
    const r = rows()
    for (const id of ['openai', 'claude', 'azure']) {
      expect(find(r, id)?.types).toEqual(['mt', 'qe', 'ape'])
      expect(find(r, assistantRowId(id))?.types).toEqual(['assistant'])
    }
    expect(find(r, 'google')?.types).toEqual(['mt'])
  })

  // The assistant spends its own keys, so each chat provider gets a second
  // row for them, right after its engine row.
  it('gives each chat provider an Assistant row holding its assistant keys', () => {
    const r = rows()
    expect(assistantRowId('claude')).toBe('claude-assistant')
    expect(find(r, 'claude-assistant')).toEqual({
      id: 'claude-assistant', name: 'Claude · Assistant', types: ['assistant'], builtIn: true, tier: 'verified', sourceReviewed: true,
      added: true, status: { label: 'No keys', color: 'grey' }, connector: false, provider: 'claude', purpose: 'assistant',
    })
    expect(find(r, 'azure-assistant')?.name).toBe('Microsoft Azure · Assistant')
    expect(find(r, 'openai')).toMatchObject({ provider: 'openai', purpose: 'engine' })
    // An MT provider has no assistant.
    expect(r.some(x => x.id === 'deepl-assistant')).toBe(false)
  })

  it('counts only the keys of the row\'s own purpose, and reads No keys without one', () => {
    const r = rows({ vendors: [provider('claude', ['engine', 'engine']), provider('openai', ['assistant']), provider('deepl')] })
    const none = { added: true, status: { label: 'No keys', color: 'grey' } }
    expect(find(r, 'claude')).toMatchObject({ added: true, status: { label: '2 keys', color: 'green' } })
    expect(find(r, 'claude-assistant')).toMatchObject(none)
    expect(find(r, 'openai')).toMatchObject(none)
    expect(find(r, 'openai-assistant')).toMatchObject({ added: true, status: { label: '1 key', color: 'green' } })
    expect(find(r, 'deepl')).toMatchObject(none)
    // A provider the server did not list at all reads the same.
    expect(find(r, 'google')).toMatchObject(none)
  })

  it('reads red when the provider rejected one of the row\'s keys, and counts only those', () => {
    const claude = provider('claude', ['engine', 'engine', 'assistant'])
    claude.tokens[1] = { ...claude.tokens[1], rejected_at: '2026-11-25T10:00:00Z', rejected_reason: 'The provider rejected this key (error 401).' }
    const r = rows({ vendors: [claude] })
    expect(find(r, 'claude')?.status).toEqual({ label: '1 key rejected', color: 'red' })
    // The assistant's key works: its own row stays green.
    expect(find(r, 'claude-assistant')?.status).toEqual({ label: '1 key', color: 'green' })
  })

  it('keeps an extension with a rejected key red even when the store has an update', () => {
    const acme = qeExtension('acme', 'verified', ['engine'])
    acme.tokens[0] = { ...acme.tokens[0], rejected_at: '2026-11-25T10:00:00Z' }
    const r = rows({ vendors: [acme], storeApps: [storeApp({ id: 'acme', update_available: true })] })
    expect(find(r, 'acme')?.status).toEqual({ label: '1 key rejected', color: 'red' })
  })

  it('gives an added extension its installed version and, when the Store lists it, its Store page', () => {
    const page = 'https://store.example.com/integrations/acme'
    const listed = rows({ vendors: [qeExtension('acme', 'verified')], storeApps: [storeApp({ id: 'acme', store_page_url: page })] })
    expect(find(listed, 'acme')).toMatchObject({ added: true, version: '1.0.0', storePage: page })
    expect(find(rows({ vendors: [qeExtension('acme', 'verified')] }), 'acme')?.storePage).toBeUndefined()
  })

  it('lists a server-supplied provider only where the deployment offers it, ready and without keys', () => {
    expect(rows().some(x => x.id === 'mock')).toBe(false)
    const mock = find(rows({ builtInTypes: new Set(['mock']) }), 'mock')
    expect(mock).toMatchObject({ builtIn: true, added: true, serverSupplied: true, status: { label: 'Ready', color: 'green' } })
    // Nothing to manage, so no provider or purpose to hold keys for.
    expect(mock).not.toHaveProperty('provider')
    expect(mock).not.toHaveProperty('purpose')
  })
})

describe('integrationRows — extensions', () => {
  it('puts extensions after the built-in providers, added or from the store, verified first', () => {
    const r = rows({
      connectors: [connector('gitea', 'sideloaded'), connector('github', 'verified')],
      vendors: [qeExtension('acme', 'verified')],
      storeApps: [storeApp({ id: 'beta', name: 'Beta', tier: 'sideloaded' }), storeApp({ id: 'alpha', name: 'Alpha' })],
    })
    const ids = r.map(x => x.id)
    // By trust level, then by name: "ACME" sorts before "Alpha".
    expect(ids.slice(BUILT_IN_IDS.length, BUILT_IN_IDS.length + 5)).toEqual(['acme', 'alpha', 'github', 'beta', 'gitea'])
    expect(ids.slice(0, BUILT_IN_IDS.length)).toEqual(BUILT_IN_IDS)
  })

  it('reads an added connector by its repos or sources', () => {
    const none = find(rows({ connectors: [connector('github', 'verified')] }), 'github')
    expect(none).toMatchObject({
      added: true, builtIn: false, connector: true, extId: 'github', tier: 'verified', types: ['cms_connector'],
      status: { label: 'No repos', color: 'grey' },
    })
    const three = rows({
      connectors: [connector('github'), connector('gitea')],
      connections: [connection('github'), connection('github'), connection('github'), connection('gitea')],
    })
    expect(find(three, 'github')?.status).toEqual({ label: '3 repos', color: 'green' })
    expect(find(three, 'gitea')?.status).toEqual({ label: '1 source', color: 'green' })
    expect(find(rows({ connectors: [connector('gitea')] }), 'gitea')?.status).toEqual({ label: 'No sources', color: 'grey' })
  })

  it('reads Sync failed when any of a connector\'s repos has an error', () => {
    const r = rows({
      connectors: [connector('github')],
      connections: [connection('github'), connection('github', 'bad credentials')],
    })
    expect(find(r, 'github')?.status).toEqual({ label: 'Sync failed', color: 'red' })
  })

  it('gives an added QE/APE extension its keys', () => {
    const r = rows({ vendors: [qeExtension('acme', 'verified', ['engine']), qeExtension('bare', 'sideloaded')] })
    expect(find(r, 'acme')).toMatchObject({
      added: true, builtIn: false, connector: false, extId: 'acme', tier: 'verified', types: ['qe', 'ape'],
      provider: 'ext:acme', purpose: 'engine', status: { label: '1 key', color: 'green' },
    })
    expect(find(r, 'bare')?.status).toEqual({ label: 'No keys', color: 'grey' })
  })

  it('lists a store app that is not added without a status, carrying its listing', () => {
    const app = storeApp({ id: 'wordpress', name: 'WordPress', capabilities: ['cms_connector'] })
    const r = rows({ storeApps: [app, storeApp({ id: 'fresh', name: 'Fresh QE' })] })
    expect(find(r, 'wordpress')).toEqual({
      id: 'wordpress', name: 'WordPress', types: ['cms_connector'], added: false, builtIn: false, tier: 'verified',
      connector: true, storeApp: app, description: 'Does X.',
    })
    expect(find(r, 'wordpress')).not.toHaveProperty('status')
    expect(find(r, 'fresh')).toMatchObject({ added: false, connector: false, types: ['qe'] })
    expect(find(r, 'fresh')).not.toHaveProperty('status')
    expect(find(r, 'fresh')).not.toHaveProperty('extId')
  })

  it('lists an added store app once, as added, with its listing', () => {
    const app = storeApp({ id: 'acme', name: 'Acme from the store' })
    const r = rows({ vendors: [qeExtension('acme', 'verified', ['engine'])], storeApps: [app] })
    expect(r.filter(x => x.id === 'acme')).toHaveLength(1)
    expect(find(r, 'acme')).toMatchObject({ added: true, name: 'ACME', storeApp: app, status: { label: '1 key', color: 'green' } })
  })

  it('keeps the source review on an added store app only while its installed version is the one the Store lists', () => {
    const reviewed = (installed_version: string) => {
      const listed = storeApp({ id: 'github', capabilities: ['cms_connector'], version: '1.2.0', source_reviewed: true, installed_version })
      return find(rows({ connectors: [connector('github', 'verified')], storeApps: [listed] }), 'github')
    }
    expect(reviewed('1.2.0')).toMatchObject({ added: true, tier: 'verified', sourceReviewed: true })
    // The mark is of the listed version: an older installed one was not the version reviewed.
    expect(reviewed('1.1.0')).toMatchObject({ added: true, tier: 'verified', sourceReviewed: false })
  })

  it('reads Update available on an added store app, unless its sync failed', () => {
    const update = (id: string) => storeApp({ id, capabilities: ['cms_connector'], update_available: true })
    const r = rows({
      connectors: [connector('github'), connector('gitea')],
      connections: [connection('github'), connection('gitea', 'timeout')],
      storeApps: [update('github'), update('gitea'), storeApp({ id: 'fresh', update_available: true })],
    })
    expect(find(r, 'github')?.status).toEqual({ label: 'Update available', color: 'yellow' })
    expect(find(r, 'gitea')?.status).toEqual({ label: 'Sync failed', color: 'red' })
    // Nothing is added, so there is nothing to update.
    expect(find(r, 'fresh')).toMatchObject({ added: false })
    expect(find(r, 'fresh')).not.toHaveProperty('status')
  })

  it('reads Stopped first, with the reason on hover, on an added Store integration whose Store access stopped', () => {
    const why = "This server's Store access has stopped."
    const acme = qeExtension('acme', 'verified', ['engine'])
    const r = rows({
      connectors: [{ ...connector('github', 'verified'), stopped: why }],
      connections: [connection('github', 'timeout')],
      vendors: [{ ...acme, extension: { ...acme.extension!, stopped: why } }],
      storeApps: [storeApp({ id: 'github', capabilities: ['cms_connector'], update_available: true })],
    })
    for (const id of ['github', 'acme']) {
      expect(find(r, id)).toMatchObject({ added: true, stopped: why, status: { label: 'Stopped', color: 'red', hint: why } })
    }
  })

  it('holds back a store version this OpenLoc cannot run, with its level and ours', () => {
    const held = storeApp({ id: 'fresh', version: '2.0.0', sdk_level: 3, needs_newer_openloc: true })
    const r = rows({ sdkLevel: 2, vendors: [qeExtension('acme', 'verified', ['engine'])], storeApps: [held, storeApp({ id: 'acme', sdk_level: 3, needs_newer_openloc: true })] })
    expect(find(r, 'fresh')?.heldBack).toEqual({ version: '2.0.0', hint: 'Needs SDK level 3; this OpenLoc has 2.' })
    expect(find(r, 'acme')).toMatchObject({ added: true, heldBack: { version: '1.0.0' } })
    expect(find(rows({ storeApps: [storeApp({ id: 'fresh' })] }), 'fresh')?.heldBack).toBeUndefined()
  })

  it('never lets a store app duplicate or replace a built-in provider', () => {
    const r = rows({ storeApps: [storeApp({ id: 'deepl', name: 'DeepL from the store' }), storeApp({ id: 'claude-assistant' })] })
    expect(r.filter(x => x.id === 'deepl')).toHaveLength(1)
    expect(find(r, 'deepl')).toMatchObject({ builtIn: true, name: 'DeepL' })
    expect(find(r, 'deepl')).not.toHaveProperty('storeApp')
    expect(r.filter(x => x.id === 'claude-assistant')).toHaveLength(1)
    expect(new Set(r.map(x => x.id)).size).toBe(r.length)
  })
})

describe('integrationRows — pre-installed', () => {
  const pre = (id: string, capabilities: ExtensionCapability[], name = id.toUpperCase()) =>
    ({ id, name, capabilities, description: `${name} from its manifest.`, developer_name: 'Example Ltd', tier: 'verified' as ExtensionTier, version: '1.0.3' })

  it('shows who vouches for a pre-installed integration: the Store that signed it, and its source review while the Store lists that version', () => {
    const deepl = pre('deepl', ['mt_engine'])
    const listed = storeApp({ id: 'deepl', capabilities: ['mt_engine'], version: '1.0.3', source_reviewed: true })
    expect(find(rows({ preinstalled: [deepl] }), 'deepl')).toMatchObject({ tier: 'verified', sourceReviewed: false })
    expect(find(rows({ preinstalled: [deepl], storeApps: [listed] }), 'deepl')).toMatchObject({ tier: 'verified', sourceReviewed: true })
    // The mark is of the listed version: another installed one was not the version reviewed.
    expect(find(rows({ preinstalled: [{ ...deepl, version: '1.0.2' }], storeApps: [listed] }), 'deepl')).toMatchObject({ sourceReviewed: false })
    // A zip the Store did not sign has nobody who vouches for it.
    for (const storeApps of [[listed], []]) {
      const row = find(rows({ preinstalled: [{ ...deepl, tier: 'sideloaded' }], storeApps }), 'deepl')
      expect(row).toMatchObject({ preinstalled: true, sourceReviewed: false })
      expect(row?.tier).toBeUndefined()
    }
  })

  it('carries the installed version, and the Store page only while the Store lists it', () => {
    const deepl = pre('deepl', ['mt_engine'])
    const listed = storeApp({ id: 'deepl', capabilities: ['mt_engine'], store_page_url: 'https://store.example.com/integrations/deepl' })
    expect(find(rows({ preinstalled: [deepl], storeApps: [listed] }), 'deepl'))
      .toMatchObject({ version: '1.0.3', storePage: 'https://store.example.com/integrations/deepl' })
    expect(find(rows({ preinstalled: [deepl] }), 'deepl')?.storePage).toBeUndefined()
  })

  it('describes the built-in provider with the same id from its manifest, keeps its name, and marks it', () => {
    const r = rows({ preinstalled: [pre('deepl', ['mt_engine'], 'DeepL Translator')] })
    expect(find(r, 'deepl')).toMatchObject({
      name: 'DeepL', description: 'DeepL Translator from its manifest.', developer: 'Example Ltd',
      preinstalled: true, builtIn: true, types: ['mt'], provider: 'deepl', purpose: 'engine',
    })
    expect(r.map(x => x.id)).toEqual(BUILT_IN_IDS)
    expect(r.filter(x => x.preinstalled).map(x => x.id)).toEqual(['deepl'])
  })

  it('leaves a provider this deployment does not offer unlisted', () => {
    const r = rows({ preinstalled: [pre('mock', ['mt_engine'])] })
    expect(find(r, 'mock')).toBeUndefined()
    expect(find(rows({ preinstalled: [pre('mock', ['mt_engine'])], builtInTypes: new Set(['mock']) }), 'mock'))
      .toMatchObject({ preinstalled: true, serverSupplied: true })
  })

  it('lists one no provider matches among the built-in ones, ready and not removable', () => {
    const r = rows({ preinstalled: [pre('acme-llm', ['ai_engine'])] })
    expect(find(r, 'acme-llm')).toMatchObject({
      name: 'ACME-LLM', types: ['mt', 'qe', 'ape'], added: true, builtIn: true, preinstalled: true,
      status: { label: 'Ready', color: 'green' },
    })
    expect(find(r, 'acme-llm')?.extId).toBeUndefined()
    expect(r.findIndex(x => x.id === 'acme-llm')).toBe(BUILT_IN_IDS.length)
  })

  it('keeps a Store listing with a pre-installed id off the list', () => {
    const r = rows({ preinstalled: [pre('acme-mt', ['mt_engine'])], storeApps: [storeApp({ id: 'acme-mt', capabilities: ['mt_engine'] })] })
    expect(r.filter(x => x.id === 'acme-mt')).toHaveLength(1)
    expect(find(r, 'acme-mt')).toMatchObject({ preinstalled: true, added: true })
  })
})

describe('integrationRows — removed connectors', () => {
  it('keeps a removed connector that still has sources, last, without a status', () => {
    const r = rows({ connections: [connection('gitea'), connection('gitea')] })
    expect(r.at(-1)).toEqual({
      id: 'gitea', name: 'gitea', types: ['cms_connector'], added: false, builtIn: false, connector: true,
    })
    expect(r.at(-1)).not.toHaveProperty('status')
    expect(r.filter(x => x.id === 'gitea')).toHaveLength(1)
  })

  it('names a removed connector the Store does not list now by its known name', () => {
    const r = rows({ connections: [connection('github')] })
    expect(find(r, 'github')).toEqual({
      id: 'github', name: 'GitHub', types: ['cms_connector'], added: false, builtIn: false, connector: true,
    })
  })

  it('does not list a removed connector twice when the Store lists it', () => {
    const r = rows({
      connections: [connection('fresh')],
      storeApps: [storeApp({ id: 'fresh', capabilities: ['cms_connector'] })],
    })
    expect(r.filter(x => x.id === 'fresh')).toHaveLength(1)
    expect(find(r, 'fresh')).toMatchObject({ added: false, storeApp: { id: 'fresh' } })
    expect(r.at(-1)?.id).toBe('fresh')
  })

  it('lists no content system that is neither added, in the Store nor holding sources', () => {
    // The ones not built yet are on the Store's own list, not here.
    const r = rows({ connectors: [connector('github', 'verified')] })
    expect(r.filter(x => x.connector).map(x => x.id)).toEqual(['github'])
    expect(find(r, 'wordpress')).toBeUndefined()
  })

  it('gives a status to every added row and to no other', () => {
    const r = rows({
      builtInTypes: new Set(['mock']),
      connectors: [connector('github', 'verified')],
      vendors: [qeExtension('acme', 'verified')],
      connections: [connection('gitea')],
      storeApps: [storeApp({ id: 'fresh', update_available: true })],
    })
    expect(r.filter(x => x.added).every(x => x.status !== undefined)).toBe(true)
    expect(r.filter(x => !x.added).map(x => x.id)).toEqual(['fresh', 'gitea'])
    expect(r.filter(x => !x.added).every(x => !('status' in x))).toBe(true)
  })
})

describe('filterIntegrations', () => {
  const all = rows({
    builtInTypes: new Set(['mock']),
    connectors: [connector('github', 'verified'), connector('gitea', 'sideloaded')],
    vendors: [provider('claude', ['engine']), qeExtension('acme', 'sideloaded'), qeExtension('vetted', 'verified')],
    storeApps: [storeApp({ id: 'fresh', name: 'Fresh QE' }), storeApp({ id: 'zendesk', name: 'Zendesk', capabilities: ['cms_connector'] })],
  })
  const BUILT_IN = [...BUILT_IN_IDS, 'mock']
  const ids = (filters: IntegrationFilters) => filterIntegrations(all, filters).map(r => r.id)

  it('keeps every row, in order, without a filter', () => {
    expect(filterIntegrations(all, {})).toEqual(all)
    expect(ids({ q: '' })).toEqual(all.map(r => r.id))
  })

  it('Type: Content keeps the content connectors, added or in the Store', () => {
    expect(ids({ type: 'content' })).toEqual(['github', 'zendesk', 'gitea'])
  })

  it('Type: MT keeps the language models and the MT providers', () => {
    expect(ids({ type: 'mt' })).toEqual(['openai', 'claude', 'azure', 'gemini', 'langdock', 'deepl', 'google', 'mock'])
  })

  it('Type: QE keeps the language models and the QE extensions, added or not', () => {
    expect(ids({ type: 'qe' })).toEqual(['openai', 'claude', 'azure', 'gemini', 'langdock', 'fresh', 'vetted', 'acme'])
  })

  it('Type: APE keeps the language models and the APE extensions', () => {
    // The store's "fresh" only scores, so it is left out.
    expect(ids({ type: 'ape' })).toEqual(['openai', 'claude', 'azure', 'gemini', 'langdock', 'vetted', 'acme'])
  })

  it('Type: Assistant keeps only the Assistant rows', () => {
    expect(ids({ type: 'assistant' })).toEqual(['openai-assistant', 'claude-assistant', 'azure-assistant', 'gemini-assistant', 'langdock-assistant'])
  })

  it('Show: Added keeps every built-in provider, with a key or not, and the added extensions', () => {
    expect(ids({ show: 'added' })).toEqual([...BUILT_IN, 'github', 'vetted', 'acme', 'gitea'])
  })

  it('Show: Not added keeps what could be added: the Store\'s integrations', () => {
    expect(ids({ show: 'not_added' })).toEqual(['fresh', 'zendesk'])
    // The two Show values split the list: no row is in both or in neither.
    expect(ids({ show: 'added' }).length + ids({ show: 'not_added' }).length).toBe(all.length)
  })

  it('q keeps the rows whose name holds the text, whatever the case', () => {
    expect(ids({ q: 'ASSISTANT' })).toEqual(['openai-assistant', 'claude-assistant', 'azure-assistant', 'gemini-assistant', 'langdock-assistant'])
    expect(ids({ q: 'fresh q' })).toEqual(['fresh'])
    expect(ids({ q: 'no such thing' })).toEqual([])
  })

  it('keeps only the rows that pass every filter', () => {
    expect(ids({ type: 'qe', show: 'added' })).toEqual(['openai', 'claude', 'azure', 'gemini', 'langdock', 'vetted', 'acme'])
    expect(ids({ type: 'qe', show: 'not_added' })).toEqual(['fresh'])
    expect(ids({ type: 'qe', show: 'added', q: 'acme' })).toEqual(['acme'])
    expect(ids({ type: 'content', show: 'added' })).toEqual(['github', 'gitea'])
    expect(ids({ type: 'content', show: 'added', q: 'tea' })).toEqual(['gitea'])
    expect(ids({ type: 'mt', show: 'not_added' })).toEqual([])
  })
})

describe('parseIntegrationFilters', () => {
  const parse = (query: string) => parseIntegrationFilters(new URLSearchParams(query))

  it('reads no filter from an address without one', () => {
    expect(parse('')).toEqual({})
    expect(parse('tour=welcome')).toEqual({})
  })

  it('reads each filter from its own key', () => {
    expect(parse('type=qe&show=not_added&q=acme')).toEqual({ type: 'qe', show: 'not_added', q: 'acme' })
    expect(parse('show=added')).toEqual({ show: 'added' })
  })

  it('accepts every value the bar offers', () => {
    for (const t of INTEGRATION_TYPE_FILTERS) expect(parse(`type=${t.value}`)).toEqual({ type: t.value })
    for (const s of INTEGRATION_SHOW_FILTERS) expect(parse(`show=${s.value}`)).toEqual({ show: s.value })
  })

  it('ignores a value the bar does not offer, and keeps the valid ones', () => {
    expect(parse('type=store&show=custom')).toEqual({})
    expect(parse('type=MT&show=all&q=x')).toEqual({ q: 'x' })
    // The capability's own name is not the address value.
    expect(parse('type=cms_connector')).toEqual({})
  })

  it('ignores the keys and values the bar no longer has', () => {
    expect(parse('trust=verified')).toEqual({})
    expect(parse('type=ai')).toEqual({})
    expect(parse('type=translation')).toEqual({})
    expect(parse('type=llm')).toEqual({})
    expect(parse('trust=official&type=ai&show=added')).toEqual({ show: 'added' })
  })

  it('trims the search text and drops a blank one', () => {
    expect(parse('q=%20git%20')).toEqual({ q: 'git' })
    expect(parse('q=%20%20')).toEqual({})
  })
})

describe('the filter bar\'s options', () => {
  it('offers one type per kind of work, and added or not', () => {
    expect(INTEGRATION_TYPE_FILTERS).toEqual([
      { value: 'mt', label: 'MT' }, { value: 'qe', label: 'QE' }, { value: 'ape', label: 'APE' },
      { value: 'assistant', label: 'Assistant' }, { value: 'content', label: 'Content' },
    ])
    expect(INTEGRATION_SHOW_FILTERS).toEqual([{ value: 'added', label: 'Added' }, { value: 'not_added', label: 'Not added' }])
  })

  it('names every key a filter is read from, so Clear filters removes them all', () => {
    expect([...INTEGRATION_FILTER_PARAMS]).toEqual(['q', 'show', 'type'])
  })

  it('labels every type, and has no label for a language model as such', () => {
    expect(INTEGRATION_TYPE_LABELS).toEqual({ cms_connector: 'Content', assistant: 'Assistant', mt: 'MT', qe: 'QE', ape: 'APE' })
  })
})

describe('byTier and typesOf', () => {
  it('orders verified, then uploaded, then by name', () => {
    const apps = [
      { name: 'C', tier: 'sideloaded' as const }, { name: 'Z', tier: 'verified' as const },
      { name: 'A', tier: 'verified' as const }, { name: 'B', tier: 'sideloaded' as const },
    ]
    expect([...apps].sort(byTier).map(a => a.name)).toEqual(['A', 'Z', 'B', 'C'])
  })

  it('keeps known capabilities in display order and drops unknown ones', () => {
    expect(typesOf(['ape', 'feedback', 'qe'])).toEqual(['qe', 'ape'])
  })

  it('reads an MT engine as MT and an AI engine as MT, QE and APE', () => {
    expect(typesOf(['mt_engine'])).toEqual(['mt'])
    expect(typesOf(['ai_engine'])).toEqual(['mt', 'qe', 'ape'])
  })
})
